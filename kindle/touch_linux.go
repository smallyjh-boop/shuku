//go:build linux
// +build linux

package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

type TouchKind int

const (
	TouchTap TouchKind = iota
	TouchSwipeLeft
	TouchSwipeRight
	TouchSwipeUp
	TouchSwipeDown
)

type TouchEvent struct {
	Kind TouchKind
	X, Y int
}

const (
	evSyn       = 0x00
	evKey       = 0x01
	evAbs       = 0x03
	btnTouch    = 0x14a
	absX        = 0x00
	absY        = 0x01
	absMtPosX   = 0x35
	absMtPosY   = 0x36
	absMtTrack  = 0x39
	evBitMax    = 0x1f
	absBitMax   = 0x3f
)

type inputEvent struct {
	Sec   int32
	Usec  int32
	Type  uint16
	Code  uint16
	Value int32
}

type inputAbsInfo struct {
	Value      int32
	Minimum    int32
	Maximum    int32
	Fuzz       int32
	Flat       int32
	Resolution int32
}

func eviocgbit(ev, length uintptr) uintptr {
	return (2 << 30) | (length << 16) | ('E' << 8) | (0x20 + ev)
}

func eviocgabs(abs uintptr) uintptr {
	return (2 << 30) | (24 << 16) | ('E' << 8) | (0x40 + abs)
}

type TouchReader struct {
	file             *os.File
	screenW, screenH int
	minX, maxX       int
	minY, maxY       int
	useMT            bool
}

func OpenTouch(screenW, screenH int) (*TouchReader, error) {
	matches, _ := filepath.Glob("/dev/input/event*")
	for _, dev := range matches {
		f, err := os.Open(dev)
		if err != nil {
			continue
		}
		var evBits [4]byte
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), eviocgbit(0, uintptr(len(evBits))), uintptr(unsafe.Pointer(&evBits[0])))
		if errno != 0 || (evBits[0]&(1<<evAbs)) == 0 {
			f.Close()
			continue
		}
		var absBits [8]byte
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), eviocgbit(evAbs, uintptr(len(absBits))), uintptr(unsafe.Pointer(&absBits[0])))
		if errno != 0 {
			f.Close()
			continue
		}
		hasMT := (absBits[absMtPosX/8] & (1 << (absMtPosX % 8))) != 0
		hasSingle := (absBits[absX/8] & (1 << (absX % 8))) != 0
		if !hasMT && !hasSingle {
			f.Close()
			continue
		}
		tr := &TouchReader{
			file:    f,
			screenW: screenW,
			screenH: screenH,
			maxX:    screenW,
			maxY:    screenH,
			useMT:   hasMT,
		}
		var infoX, infoY inputAbsInfo
		codeX, codeY := uintptr(absX), uintptr(absY)
		if hasMT {
			codeX, codeY = absMtPosX, absMtPosY
		}
		if _, _, e1 := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), eviocgabs(codeX), uintptr(unsafe.Pointer(&infoX))); e1 == 0 && infoX.Maximum > infoX.Minimum {
			tr.minX = int(infoX.Minimum)
			tr.maxX = int(infoX.Maximum)
		}
		if _, _, e2 := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), eviocgabs(codeY), uintptr(unsafe.Pointer(&infoY))); e2 == 0 && infoY.Maximum > infoY.Minimum {
			tr.minY = int(infoY.Minimum)
			tr.maxY = int(infoY.Maximum)
		}
		return tr, nil
	}
	return nil, fmt.Errorf("未找到触摸屏输入设备 /dev/input/event*")
}

func (t *TouchReader) Close() {
	if t != nil && t.file != nil {
		t.file.Close()
	}
}

func (t *TouchReader) scale(raw, min, max, size int) int {
	if max <= min {
		return raw
	}
	v := (raw - min) * size / (max - min)
	if v < 0 {
		return 0
	}
	if v >= size {
		return size - 1
	}
	return v
}

// Next blocks until a complete touch gesture (tap or swipe) is released.
func (t *TouchReader) Next() (TouchEvent, error) {
	var (
		down       bool
		haveStart  bool
		startX     int
		startY     int
		curX       int
		curY       int
		gotX, gotY bool
	)
	var ev inputEvent
	for {
		if err := binary.Read(t.file, binary.LittleEndian, &ev); err != nil {
			if err == io.EOF {
				continue
			}
			return TouchEvent{}, err
		}
		switch ev.Type {
		case evAbs:
			switch ev.Code {
			case absMtPosX, absX:
				curX = t.scale(int(ev.Value), t.minX, t.maxX, t.screenW)
				gotX = true
			case absMtPosY, absY:
				curY = t.scale(int(ev.Value), t.minY, t.maxY, t.screenH)
				gotY = true
			case absMtTrack:
				if ev.Value == -1 {
					if down && haveStart {
						return classifyGesture(startX, startY, curX, curY), nil
					}
					down = false
					haveStart = false
				} else {
					down = true
				}
			}
		case evKey:
			if ev.Code == btnTouch {
				if ev.Value == 1 {
					down = true
					haveStart = false
					gotX, gotY = false, false
				} else if ev.Value == 0 {
					if down && haveStart {
						return classifyGesture(startX, startY, curX, curY), nil
					}
					down = false
					haveStart = false
				}
			}
		case evSyn:
			if down && !haveStart && gotX && gotY {
				startX, startY = curX, curY
				haveStart = true
			}
		}
	}
}

func classifyGesture(x0, y0, x1, y1 int) TouchEvent {
	dx := x1 - x0
	dy := y1 - y0
	absX := dx
	if absX < 0 {
		absX = -absX
	}
	absY := dy
	if absY < 0 {
		absY = -absY
	}
	const swipeThresh = 70
	if absX > swipeThresh && absX > absY*3/2 {
		if dx < 0 {
			return TouchEvent{Kind: TouchSwipeLeft, X: x1, Y: y1}
		}
		return TouchEvent{Kind: TouchSwipeRight, X: x1, Y: y1}
	}
	if absY > swipeThresh && absY > absX*3/2 {
		if dy < 0 {
			return TouchEvent{Kind: TouchSwipeUp, X: x1, Y: y1}
		}
		return TouchEvent{Kind: TouchSwipeDown, X: x1, Y: y1}
	}
	return TouchEvent{Kind: TouchTap, X: x1, Y: y1}
}
