//go:build linux
// +build linux

package main

import (
	"fmt"
	"image"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

const (
	fbioGetVScreenInfo = 0x4600
	fbioGetFScreenInfo = 0x4602

	mxcfbSendUpdate       = 0x4048462E // _IOW('F', 0x2E, struct mxcfb_update_data) (72 bytes on KPW1 i.MX508)
	mxcfbWaitUpdatePearl  = 0x4004462F // _IOW('F', 0x2F, uint32_t)
	waveformModeAuto      = 257
	updateModePartial     = 0
	updateModeFull        = 1
	tempUsePapyrus        = 0x1001
	grayscale8BitInverted = 2
)

type fbBitfield struct {
	Offset   uint32
	Length   uint32
	MsbRight uint32
}

type fbVarScreeninfo struct {
	Xres           uint32
	Yres           uint32
	XresVirtual    uint32
	YresVirtual    uint32
	Xoffset        uint32
	Yoffset        uint32
	BitsPerPixel   uint32
	Grayscale      uint32
	Red            fbBitfield
	Green          fbBitfield
	Blue           fbBitfield
	Transp         fbBitfield
	Nonstd         uint32
	Activate       uint32
	Height         uint32
	Width          uint32
	AccelFlags     uint32
	Pixclock       uint32
	LeftMargin     uint32
	RightMargin    uint32
	UpperMargin    uint32
	LowerMargin    uint32
	HsyncLen       uint32
	VsyncLen       uint32
	Sync           uint32
	Vmode          uint32
	Rotate         uint32
	Colorspace     uint32
	Reserved       [4]uint32
}

type fbFixScreeninfo struct {
	ID          [16]byte
	SmemStart   uint32
	SmemLen     uint32
	Type        uint32
	TypeAux     uint32
	Visual      uint32
	Xpanstep    uint16
	Ypanstep    uint16
	Ywrapstep   uint16
	_           uint16
	LineLength  uint32
	MmioStart   uint32
	MmioLen     uint32
	Accel       uint32
	Capabilities uint16
	Reserved    [2]uint16
}

type mxcfbRect struct {
	Top    uint32
	Left   uint32
	Width  uint32
	Height uint32
}

type mxcfbAltBufferData struct {
	PhysAddr        uint32
	Width           uint32
	Height          uint32
	AltUpdateRegion mxcfbRect
}

type mxcfbUpdateData struct {
	UpdateRegion         mxcfbRect
	WaveformMode         uint32
	UpdateMode           uint32
	UpdateMarker         uint32
	HistBWWaveformMode   uint32
	HistGrayWaveformMode uint32
	Temp                 int32
	Flags                uint32
	AltBufferData        mxcfbAltBufferData
}

type Screen struct {
	file       *os.File
	mem        []byte
	Width      int
	Height     int
	Stride     int
	BPP        int
	InvertGray bool
	marker     uint32
	partials   int
	fullEvery  int
}

func OpenScreen(fullEvery int) (*Screen, error) {
	f, err := os.OpenFile("/dev/fb0", os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/fb0: %w", err)
	}
	var vinfo fbVarScreeninfo
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), fbioGetVScreenInfo, uintptr(unsafe.Pointer(&vinfo))); errno != 0 {
		f.Close()
		return nil, fmt.Errorf("FBIOGET_VSCREENINFO: %v", errno)
	}
	var finfo fbFixScreeninfo
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), fbioGetFScreenInfo, uintptr(unsafe.Pointer(&finfo))); errno != 0 {
		f.Close()
		return nil, fmt.Errorf("FBIOGET_FSCREENINFO: %v", errno)
	}
	w := int(vinfo.Xres)
	h := int(vinfo.Yres)
	if w <= 0 {
		w = 758
	}
	if h <= 0 {
		h = 1024
	}
	stride := int(finfo.LineLength)
	if stride <= 0 {
		stride = w * int(vinfo.BitsPerPixel/8)
	}
	mapLen := int(finfo.SmemLen)
	if mapLen < stride*h {
		mapLen = stride * h
	}
	mem, err := syscall.Mmap(int(f.Fd()), 0, mapLen, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("mmap /dev/fb0: %w", err)
	}
	if fullEvery <= 0 {
		fullEvery = 6
	}
	return &Screen{
		file:       f,
		mem:        mem,
		Width:      w,
		Height:     h,
		Stride:     stride,
		BPP:        int(vinfo.BitsPerPixel),
		InvertGray: vinfo.Grayscale == grayscale8BitInverted,
		fullEvery:  fullEvery,
	}, nil
}

func (s *Screen) Close() {
	if s.mem != nil {
		_ = syscall.Munmap(s.mem)
		s.mem = nil
	}
	if s.file != nil {
		s.file.Close()
		s.file = nil
	}
}

// Blit copies an 8-bit grayscale image onto /dev/fb0 and triggers an EPDC refresh.
func (s *Screen) Blit(img *image.Gray, full bool) {
	if s == nil || s.mem == nil {
		return
	}
	if !full {
		s.partials++
		if s.partials >= s.fullEvery {
			full = true
			s.partials = 0
		}
	} else {
		s.partials = 0
	}

	b := img.Bounds()
	maxW := s.Width
	if b.Dx() < maxW {
		maxW = b.Dx()
	}
	maxH := s.Height
	if b.Dy() < maxH {
		maxH = b.Dy()
	}

	switch s.BPP {
	case 8:
		for y := 0; y < maxH; y++ {
			srcRow := img.Pix[y*img.Stride : y*img.Stride+maxW]
			dstRow := s.mem[y*s.Stride : y*s.Stride+maxW]
			if s.InvertGray {
				for x := 0; x < maxW; x++ {
					dstRow[x] = 255 - srcRow[x]
				}
			} else {
				copy(dstRow, srcRow)
			}
		}
	case 16:
		for y := 0; y < maxH; y++ {
			srcRow := img.Pix[y*img.Stride : y*img.Stride+maxW]
			dstOff := y * s.Stride
			for x := 0; x < maxW; x++ {
				g := srcRow[x]
				if s.InvertGray {
					g = 255 - g
				}
				rgb565 := uint16(g>>3)<<11 | uint16(g>>2)<<5 | uint16(g>>3)
				s.mem[dstOff+x*2] = byte(rgb565)
				s.mem[dstOff+x*2+1] = byte(rgb565 >> 8)
			}
		}
	case 32:
		for y := 0; y < maxH; y++ {
			srcRow := img.Pix[y*img.Stride : y*img.Stride+maxW]
			dstOff := y * s.Stride
			for x := 0; x < maxW; x++ {
				g := srcRow[x]
				if s.InvertGray {
					g = 255 - g
				}
				o := dstOff + x*4
				s.mem[o] = g
				s.mem[o+1] = g
				s.mem[o+2] = g
				s.mem[o+3] = 255
			}
		}
	}

	s.refresh(0, 0, s.Width, s.Height, full)
}

func (s *Screen) refresh(left, top, width, height int, full bool) {
	s.marker++
	mode := uint32(updateModePartial)
	if full {
		mode = updateModeFull
	}
	u := mxcfbUpdateData{
		UpdateRegion: mxcfbRect{
			Top:    uint32(top),
			Left:   uint32(left),
			Width:  uint32(width),
			Height: uint32(height),
		},
		WaveformMode: waveformModeAuto,
		UpdateMode:   mode,
		UpdateMarker: s.marker,
		Temp:         tempUsePapyrus,
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, s.file.Fd(), mxcfbSendUpdate, uintptr(unsafe.Pointer(&u)))
	if errno != 0 {
		// Fallback to Kindle's built-in eips refresh command
		if full {
			_ = exec.Command("eips", "-f", "").Run()
		} else {
			_ = exec.Command("eips", "").Run()
		}
		return
	}
	marker := s.marker
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, s.file.Fd(), mxcfbWaitUpdatePearl, uintptr(unsafe.Pointer(&marker)))
}
