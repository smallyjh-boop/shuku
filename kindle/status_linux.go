//go:build linux
// +build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	battMu      sync.Mutex
	battCached  int
	battChg     bool
	battFetched time.Time
)

// GetBattery queries Kindle powerd (cached for 60s so page turns stay instant).
func GetBattery() (percent int, charging bool) {
	battMu.Lock()
	defer battMu.Unlock()
	if !battFetched.IsZero() && time.Since(battFetched) < 60*time.Second {
		return battCached, battChg
	}
	pct := battCached
	if out, err := exec.Command("lipc-get-prop", "com.lab126.powerd", "battLevel").Output(); err == nil {
		if v, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil {
			if v < 0 {
				v = 0
			}
			if v > 100 {
				v = 100
			}
			pct = v
		}
	}
	chg := false
	if out, err := exec.Command("lipc-get-prop", "com.lab126.powerd", "isCharging").Output(); err == nil {
		chg = strings.TrimSpace(string(out)) == "1"
	}
	battCached = pct
	battChg = chg
	battFetched = time.Now()
	return pct, chg
}

func RefreshBatteryNow() (int, bool) {
	battMu.Lock()
	battFetched = time.Time{}
	battMu.Unlock()
	return GetBattery()
}

func GetWifiEnabled() bool {
	if out, err := exec.Command("lipc-get-prop", "com.lab126.cmd", "wirelessEnable").Output(); err == nil {
		return strings.TrimSpace(string(out)) == "1"
	}
	return true
}

func SetWifiEnabled(on bool) {
	v := "0"
	if on {
		v = "1"
	}
	_ = exec.Command("lipc-set-prop", "com.lab126.cmd", "wirelessEnable", v).Run()
}

func GetFreeStorageMB(path string) int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize) / (1024 * 1024)
}

type FontChoice struct {
	Name string
	Path string
}

func ListAvailableFonts() []FontChoice {
	out := []FontChoice{{Name: "系统默认", Path: ""}}
	dirs := []string{"/mnt/us/fonts", "/mnt/us/shuku", "/usr/java/lib/fonts"}
	seen := map[string]bool{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".ttf" && ext != ".otf" && ext != ".ttc" {
				continue
			}
			full := filepath.Join(dir, e.Name())
			if seen[full] {
				continue
			}
			seen[full] = true
			name := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			// Skip non-CJK tiny symbol fonts in /usr/java/lib/fonts
			if dir == "/usr/java/lib/fonts" && !strings.Contains(name, "Song") && !strings.Contains(name, "Hei") && !strings.Contains(name, "Code2000") {
				continue
			}
			out = append(out, FontChoice{Name: name, Path: full})
		}
	}
	return out
}
