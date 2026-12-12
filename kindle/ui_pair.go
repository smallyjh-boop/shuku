package main

import (
	"fmt"
	"strings"
)

const pairChars = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

type PairView struct {
	app    *App
	code   string
	status string
}

func (v *PairView) Render(full bool) {
	c := v.app.canvas
	c.Clear(255)

	// Header
	c.FillRect(Rect{0, 0, c.W, 74}, 240)
	c.HLine(0, 74, c.W, 2, 40)
	c.DrawText(28, 20, "连接书库 Shuku", 32, 0)
	c.DrawButton(Rect{c.W - 130, 14, 108, 46}, "退出", 22, false)

	c.DrawText(32, 100, "服务器: "+v.app.api.ActiveURL(), 20, 60)
	c.DrawText(32, 132, "请在书库网页「设置 → 设备 → 添加设备」获取 8 位配对码：", 20, 40)

	// Code input box
	box := Rect{32, 174, c.W - 64, 72}
	c.StrokeRect(box, 3, 20)
	display := v.code
	if display == "" {
		display = "点击下方按键输入 8 位配对码"
		c.DrawTextCenter(box, display, 24, 130)
	} else {
		spaced := strings.Join(strings.Split(display, ""), "  ")
		c.DrawTextCenter(box, spaced, 36, 0)
	}

	if v.status != "" {
		c.DrawText(32, 260, v.status, 20, 40)
	}

	// 8x4 keypad for 32 pair alphabet characters
	cols, rows := 8, 4
	padX, padY := 24, 305
	gap := 10
	btnW := (c.W - padX*2 - gap*(cols-1)) / cols
	btnH := 82
	for i := 0; i < len(pairChars); i++ {
		col := i % cols
		row := i / cols
		r := Rect{
			X: padX + col*(btnW+gap),
			Y: padY + row*(btnH+gap),
			W: btnW,
			H: btnH,
		}
		c.DrawButton(r, string(pairChars[i]), 28, false)
	}

	// Action buttons
	actY := padY + rows*(btnH+gap) + 24
	c.DrawButton(Rect{24, actY, 160, 68}, "退格", 24, false)
	c.DrawButton(Rect{204, actY, 160, 68}, "清空", 24, false)
	c.DrawButton(Rect{384, actY, c.W - 408, 68}, "确认配对", 26, len(v.code) == 8)

	// Hint for config.json
	c.DrawText(32, c.H-90, "提示：也可直接编辑 Kindle 里的 /mnt/us/shuku/config.json", 18, 90)
	c.DrawText(32, c.H-60, "写入 lan_url / remote_url / token 后重启即可免配对登录。", 18, 90)

	v.app.screen.Blit(c.Img, full)
}

func (v *PairView) Handle(ev TouchEvent) {
	if ev.Kind != TouchTap {
		return
	}
	c := v.app.canvas
	// Exit button
	if (Rect{c.W - 130, 14, 108, 46}).Contains(ev.X, ev.Y) {
		v.app.quit = true
		return
	}
	cols, rows := 8, 4
	padX, padY := 24, 305
	gap := 10
	btnW := (c.W - padX*2 - gap*(cols-1)) / cols
	btnH := 82
	for i := 0; i < len(pairChars); i++ {
		col := i % cols
		row := i / cols
		r := Rect{
			X: padX + col*(btnW+gap),
			Y: padY + row*(btnH+gap),
			W: btnW,
			H: btnH,
		}
		if r.Contains(ev.X, ev.Y) {
			if len(v.code) < 8 {
				v.code += string(pairChars[i])
				v.status = ""
				v.Render(false)
			}
			return
		}
	}
	actY := padY + rows*(btnH+gap) + 24
	if (Rect{24, actY, 160, 68}).Contains(ev.X, ev.Y) {
		if len(v.code) > 0 {
			v.code = v.code[:len(v.code)-1]
			v.Render(false)
		}
		return
	}
	if (Rect{204, actY, 160, 68}).Contains(ev.X, ev.Y) {
		v.code = ""
		v.status = ""
		v.Render(false)
		return
	}
	if (Rect{384, actY, c.W - 408, 68}).Contains(ev.X, ev.Y) {
		if len(v.code) < 6 {
			v.status = "请输入完整的 8 位配对码"
			v.Render(false)
			return
		}
		v.status = "正在连接服务器配对..."
		v.Render(false)
		v.app.api.Probe()
		resp, err := v.app.api.ClaimPair(v.code)
		if err != nil {
			v.status = "配对失败: " + err.Error()
			v.Render(false)
			return
		}
		v.app.cfg.Token = resp.Token
		if resp.LanURL != "" {
			v.app.cfg.LanURL = resp.LanURL
		}
		if resp.RemoteURL != "" {
			v.app.cfg.RemoteURL = resp.RemoteURL
		}
		_ = saveConfig(v.app.cfgPath, v.app.cfg)
		v.app.api = NewAPI(v.app.cfg)
		v.app.api.Probe()
		v.app.openShelf()
		return
	}
	_ = fmt.Sprintf("")
}
