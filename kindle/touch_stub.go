//go:build !linux
// +build !linux

package main

import "errors"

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

type TouchReader struct{}

func OpenTouch(screenW, screenH int) (*TouchReader, error) {
	return &TouchReader{}, nil
}

func (t *TouchReader) Close() {}

func (t *TouchReader) Next() (TouchEvent, error) {
	return TouchEvent{}, errors.New("desktop stub")
}
