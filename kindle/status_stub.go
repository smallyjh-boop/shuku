//go:build !linux
// +build !linux

package main

func GetBattery() (int, bool) {
	return 88, false
}

func RefreshBatteryNow() (int, bool) {
	return 88, false
}
