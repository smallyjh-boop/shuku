//go:build linux
// +build linux

package main

import (
	"os/exec"
	"strconv"
	"strings"
	"sync"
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
