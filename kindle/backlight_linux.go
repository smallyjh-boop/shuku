//go:build linux
// +build linux

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

const (
	brightnessMin = 0
	brightnessMax = 24
)

// KPW1 frontlight sysfs paths (fallback if powerd/lipc is unavailable)
var frontlightSysfs = []string{
	"/sys/devices/system/fl_tps6116x/fl_tps6116x0/fl_intensity",
	"/sys/class/backlight/max77696-bl/brightness",
	"/sys/class/backlight/lm3630a_led/brightness",
}

func GetBrightness() int {
	if out, err := exec.Command("lipc-get-prop", "com.lab126.powerd", "flIntensity").Output(); err == nil {
		if v, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil {
			if v < brightnessMin {
				v = brightnessMin
			}
			if v > brightnessMax {
				v = brightnessMax
			}
			return v
		}
	}
	for _, p := range frontlightSysfs {
		if b, err := os.ReadFile(p); err == nil {
			if raw, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				if raw > brightnessMax {
					return raw * brightnessMax / 254
				}
				return raw
			}
		}
	}
	return 10
}

func SetBrightness(level int) int {
	if level < brightnessMin {
		level = brightnessMin
	}
	if level > brightnessMax {
		level = brightnessMax
	}
	// Primary: Kindle powerd LIPC property (0..24 on KPW1)
	_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flIntensity", fmt.Sprintf("%d", level)).Run()
	// Also write sysfs directly when turning off (level == 0) to ensure LED turns completely dark
	if level == 0 {
		for _, p := range frontlightSysfs {
			if _, err := os.Stat(p); err == nil {
				_ = os.WriteFile(p, []byte("0\n"), 0o644)
			}
		}
	}
	return level
}
