//go:build !linux
// +build !linux

package main

const (
	brightnessMin = 0
	brightnessMax = 24
)

var stubBrightness = 12

func GetBrightness() int {
	return stubBrightness
}

func SetBrightness(level int) int {
	if level < brightnessMin {
		level = brightnessMin
	}
	if level > brightnessMax {
		level = brightnessMax
	}
	stubBrightness = level
	return stubBrightness
}
