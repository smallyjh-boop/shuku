//go:build !linux
// +build !linux

package main

func GetBattery() (int, bool) {
	return 88, false
}

func RefreshBatteryNow() (int, bool) {
	return 88, false
}

var stubWifi = true

func GetWifiEnabled() bool {
	return stubWifi
}

func SetWifiEnabled(on bool) {
	stubWifi = on
}

func GetFreeStorageMB(path string) int64 {
	return 1024
}

type FontChoice struct {
	Name string
	Path string
}

func ListAvailableFonts() []FontChoice {
	return []FontChoice{{Name: "系统默认", Path: ""}}
}
