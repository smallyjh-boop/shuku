package main

import (
	"fmt"
	"strconv"
)

// PercentJumpView provides a clean numeric keypad to jump to any 0-100% position.
type PercentJumpView struct {
	app        *App
	returnView View
	title      string
	curPct     float64
	input      string
	status     string
	onJump     func(pct float64)
}

func (v *PercentJumpView) Render(full bool) {
	c := v.app.canvas
	c.Clear(255)

	c.FillRect(Rect{0, 0, c.W, 74}, 244)
	c.HLine(0, 74, c.W, 2, 30)
	c.DrawButton(Rect{20, 14, 118, 46}, "< 返回", 22, false)
	c.DrawText(156, 20, "输入百分比跳转", 28, 0)

	c.DrawTextEllipsis(28, 94, c.W-56, fmt.Sprintf("《%s》  当前：%.1f%%", v.title, v.curPct*100), 20, 70)

	// Quick preset pills
	presets := []struct {
		label string
		val   float64
	}{
		{"0%", 0}, {"25%", 0.25}, {"50%", 0.50}, {"75%", 0.75}, {"90%", 0.90},
	}
	pw := (c.W - 56 - 32) / 5
	for i, p := range presets {
		c.DrawButton(Rect{28 + i*(pw+8), 132, pw, 48}, p.label, 20, false)
	}

	// Input box
	box := Rect{28, 202, c.W - 56, 76}
	c.StrokeRect(box, 3, 20)
	if v.input == "" {
		c.DrawTextCenter(box, "输入 0 ~ 100 的数字（支持小数）", 23, 140)
	} else {
		c.DrawTextCenter(box, v.input+" %", 38, 0)
	}
	if v.status != "" {
		c.DrawTextCenter(Rect{28, 286, c.W - 56, 36}, v.status, 20, 40)
	}

	// 3x4 numeric keypad
	keys := [][]string{
		{"1", "2", "3"},
		{"4", "5", "6"},
		{"7", "8", "9"},
		{".", "0", "退格"},
	}
	startY := 336
	gap := 14
	keyW := (c.W - 96 - gap*2) / 3
	keyH := 92
	for r, row := range keys {
		for col, k := range row {
			rect := Rect{48 + col*(keyW+gap), startY + r*(keyH+gap), keyW, keyH}
			c.DrawButton(rect, k, 30, false)
		}
	}

	// Bottom actions
	actY := startY + 4*(keyH+gap) + 18
	c.DrawButton(Rect{48, actY, 180, 68}, "清空", 24, false)
	c.DrawButton(Rect{244, actY, c.W - 292, 68}, "确认跳转", 26, len(v.input) > 0)

	if v.app.cfg.NightMode {
		c.Invert()
	}
	v.app.screen.Blit(c.Img, full)
}

func (v *PercentJumpView) Handle(ev TouchEvent) {
	if ev.Kind != TouchTap {
		return
	}
	c := v.app.canvas
	if (Rect{20, 14, 118, 46}).Contains(ev.X, ev.Y) {
		v.app.view = v.returnView
		v.returnView.Render(true)
		return
	}
	// Quick presets
	presets := []float64{0, 0.25, 0.50, 0.75, 0.90}
	pw := (c.W - 56 - 32) / 5
	for i, val := range presets {
		if (Rect{28 + i*(pw+8), 132, pw, 48}).Contains(ev.X, ev.Y) {
			v.app.view = v.returnView
			v.onJump(val)
			return
		}
	}
	// Numeric keypad
	keys := [][]string{
		{"1", "2", "3"},
		{"4", "5", "6"},
		{"7", "8", "9"},
		{".", "0", "退格"},
	}
	startY := 336
	gap := 14
	keyW := (c.W - 96 - gap*2) / 3
	keyH := 92
	for r, row := range keys {
		for col, k := range row {
			rect := Rect{48 + col*(keyW+gap), startY + r*(keyH+gap), keyW, keyH}
			if rect.Contains(ev.X, ev.Y) {
				if k == "退格" {
					if len(v.input) > 0 {
						v.input = v.input[:len(v.input)-1]
						v.status = ""
						v.Render(false)
					}
					return
				}
				if k == "." {
					for _, ch := range v.input {
						if ch == '.' {
							return
						}
					}
					if v.input == "" {
						v.input = "0."
					} else {
						v.input += "."
					}
					v.Render(false)
					return
				}
				if len(v.input) < 5 {
					v.input += k
					v.status = ""
					v.Render(false)
				}
				return
			}
		}
	}
	actY := startY + 4*(keyH+gap) + 18
	if (Rect{48, actY, 180, 68}).Contains(ev.X, ev.Y) {
		v.input = ""
		v.status = ""
		v.Render(false)
		return
	}
	if (Rect{244, actY, c.W - 292, 68}).Contains(ev.X, ev.Y) {
		if v.input == "" {
			return
		}
		val, err := strconv.ParseFloat(v.input, 64)
		if err != nil || val < 0 || val > 100 {
			v.status = "请输入 0 到 100 之间的数字"
			v.Render(false)
			return
		}
		v.app.view = v.returnView
		v.onJump(val / 100.0)
		return
	}
}
