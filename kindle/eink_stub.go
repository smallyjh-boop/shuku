//go:build !linux
// +build !linux

package main

import (
	"image"
	"image/png"
	"os"
)

type Screen struct {
	Width   int
	Height  int
	OutPath string
}

func OpenScreen(fullEvery int) (*Screen, error) {
	return &Screen{Width: 758, Height: 1024, OutPath: "preview.png"}, nil
}

func (s *Screen) Close() {}

func (s *Screen) Blit(img *image.Gray, full bool) {
	if s.OutPath == "" {
		return
	}
	f, err := os.Create(s.OutPath)
	if err != nil {
		return
	}
	defer f.Close()
	_ = png.Encode(f, img)
}
