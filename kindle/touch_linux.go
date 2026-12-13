//go:build linux
// +build linux

package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

type TouchKind int

const (
	TouchTap TouchKind = iota
	TouchSwipeLeft
	TouchSwipeRight
	TouchSwipeUp
	TouchSwipeDown
	TouchPowerShort
	TouchPowerLong
	TouchSleepNow
	TouchWakeNow
)

type TouchEvent struct {
	Kind TouchKind
	X, Y int
}

const (
	evSyn      = 0x00
	evKey      = 0x01
	evAbs      = 0x03
	keyPower   = 116 // KEY_POWER
	keySleep   = 142 // KEY_SLEEP
	btnTouch   = 0x14a
	absX       = 0x00
	absY       = 0x01
	absMtPosX  = 0x35
	absMtPosY  = 0x36
	absMtTrack = 0x39
	eviocgrab  = 0x40044590 // _IOW('E', 0x90, int)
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
	touchFile        *os.File
	keyFiles         []*os.File
	screenW, screenH int
	minX, maxX       int
	minY, maxY       int
	useMT            bool
	evCh             chan TouchEvent
	done             chan struct{}
	closeOnce        sync.Once
}

func OpenTouch(screenW, screenH int) (*TouchReader, error) {
	tr := &TouchReader{
		screenW: screenW,
		screenH: screenH,
		maxX:    screenW,
		maxY:    screenH,
		evCh:    make(chan TouchEvent, 16),
		done:    make(chan struct{}),
	}

	matches, _ := filepath.Glob("/dev/input/event*")
	for _, dev := range matches {
		f, err := os.Open(dev)
		if err != nil {
			continue
		}
		var evBits [4]byte
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), eviocgbit(0, uintptr(len(evBits))), uintptr(unsafe.Pointer(&evBits[0])))
		if errno != 0 {
			f.Close()
			continue
		}

		used := false
		// Check touchscreen (EV_ABS)
		if tr.touchFile == nil && (evBits[0]&(1<<evAbs)) != 0 {
			var absBits [8]byte
			_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), eviocgbit(evAbs, uintptr(len(absBits))), uintptr(unsafe.Pointer(&absBits[0])))
			if errno == 0 {
				hasMT := (absBits[absMtPosX/8] & (1 << (absMtPosX % 8))) != 0
				hasSingle := (absBits[absX/8] & (1 << (absX % 8))) != 0
				if hasMT || hasSingle {
					tr.touchFile = f
					tr.useMT = hasMT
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
					// Exclusively grab touchscreen so Xorg/cvm never receives clicks behind Shuku
					_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), eviocgrab, 1)
					log.Printf("touch device: %s (mt=%v x=%d..%d y=%d..%d, grabbed)", dev, hasMT, tr.minX, tr.maxX, tr.minY, tr.maxY)
					used = true
				}
			}
		}

		// On KPW1, the power button is the ONLY physical button on the device.
		// Open every non-touch /dev/input/event* device without strict key-bit filtering
		// so we never miss vendor-specific power key codes.
		if !used {
			tr.keyFiles = append(tr.keyFiles, f)
			log.Printf("button/event device: %s (evBits=%x)", dev, evBits[0])
			used = true
		}

		if !used {
			f.Close()
		}
	}

	if tr.touchFile == nil {
		tr.Close()
		return nil, fmt.Errorf("未找到触摸屏输入设备 /dev/input/event*")
	}

	go tr.readTouchLoop()
	for _, kf := range tr.keyFiles {
		go tr.readPowerKeyLoop(kf)
	}
	go tr.watchPowerdAll()
	return tr, nil
}

// watchPowerdAll subscribes to ALL com.lab126.powerd events.
// NOTE: KPW1 5.6.1.1 lipc-wait-event forbids "-s 0" (must be >0); omitting -s waits indefinitely.
func (t *TouchReader) watchPowerdAll() {
	for {
		select {
		case <-t.done:
			return
		default:
		}
		cmd := exec.Command("lipc-wait-event", "-m", "com.lab126.powerd", "*")
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			time.Sleep(3 * time.Second)
			continue
		}
		if err := cmd.Start(); err != nil {
			time.Sleep(3 * time.Second)
			continue
		}
		go func(c *exec.Cmd) {
			<-t.done
			if c.Process != nil {
				_ = c.Process.Kill()
			}
		}(cmd)
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			log.Printf("powerd: %s", line)
			switch {
			case strings.Contains(line, "goingToScreenSaver") || strings.Contains(line, "suspending"):
				t.emit(TouchEvent{Kind: TouchSleepNow})
			case strings.Contains(line, "outOfScreenSaver") || strings.Contains(line, "resuming"):
				t.emit(TouchEvent{Kind: TouchWakeNow})
			case strings.Contains(line, "shutdownAlert") || strings.Contains(line, "powerButtonHeld") || strings.Contains(line, "userShutdown"):
				t.emit(TouchEvent{Kind: TouchPowerLong})
			}
		}
		_ = cmd.Wait()
		time.Sleep(1 * time.Second)
	}
}

func (t *TouchReader) Close() {
	t.closeOnce.Do(func() {
		close(t.done)
		if t.touchFile != nil {
			_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, t.touchFile.Fd(), eviocgrab, 0)
			t.touchFile.Close()
		}
		for _, kf := range t.keyFiles {
			kf.Close()
		}
	})
}

func (t *TouchReader) emit(ev TouchEvent) {
	select {
	case t.evCh <- ev:
	case <-t.done:
	}
}

func (t *TouchReader) Next() (TouchEvent, error) {
	select {
	case ev := <-t.evCh:
		return ev, nil
	case <-t.done:
		return TouchEvent{}, io.EOF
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

func (t *TouchReader) readTouchLoop() {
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
		if err := binary.Read(t.touchFile, binary.LittleEndian, &ev); err != nil {
			select {
			case <-t.done:
				return
			default:
				if err == io.EOF {
					continue
				}
				return
			}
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
						t.emit(classifyGesture(startX, startY, curX, curY))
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
						t.emit(classifyGesture(startX, startY, curX, curY))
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

func (t *TouchReader) readPowerKeyLoop(f *os.File) {
	var (
		ev        inputEvent
		mu        sync.Mutex
		pressing  bool
		longFired bool
		timer     *time.Timer
	)
	for {
		if err := binary.Read(f, binary.LittleEndian, &ev); err != nil {
			select {
			case <-t.done:
				return
			default:
				if err == io.EOF {
					continue
				}
				return
			}
		}
		if ev.Type != evKey || ev.Code == 0 || ev.Code == btnTouch {
			continue
		}
		log.Printf("power key event: code=%d val=%d", ev.Code, ev.Value)
		mu.Lock()
		if ev.Value == 1 {
			// Pressed down: trigger long-press menu after 1.2s while held
			pressing = true
			longFired = false
			if timer != nil {
				timer.Stop()
			}
			timer = time.AfterFunc(1200*time.Millisecond, func() {
				mu.Lock()
				if pressing && !longFired {
					longFired = true
					mu.Unlock()
					t.emit(TouchEvent{Kind: TouchPowerLong})
					return
				}
				mu.Unlock()
			})
		} else if ev.Value == 0 {
			// Released
			if timer != nil {
				timer.Stop()
				timer = nil
			}
			wasShort := pressing && !longFired
			pressing = false
			longFired = false
			if wasShort {
				mu.Unlock()
				t.emit(TouchEvent{Kind: TouchPowerShort})
				continue
			}
		}
		mu.Unlock()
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
