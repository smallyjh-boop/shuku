package main

import (
	"fmt"
	"os/exec"
	"time"
)

// Power menu & sleep screensaver handling for KPW1 physical power button.

func (a *App) enterSleep() {
	if a.sleeping {
		return
	}
	a.powerMenu = false
	a.sleeping = true
	a.savedBright = a.brightness
	// Sync current reading progress before sleeping
	if rv, ok := a.view.(*TextReaderView); ok {
		rv.syncProgress(false)
	} else if iv, ok := a.view.(*ImageReaderView); ok {
		iv.syncProgress(false)
	}
	// Turn off frontlight completely
	SetBrightness(0)

	// Draw clean, calm e-ink screensaver
	c := a.canvas
	c.Clear(255)
	c.StrokeRect(Rect{44, 44, c.W - 88, c.H - 88}, 2, 180)
	c.DrawTextCenter(Rect{0, c.H/2 - 120, c.W, 70}, "书库 Shuku", 46, 20)
	c.HLine(c.W/2-80, c.H/2-36, 160, 2, 150)

	sub := "休眠中"
	if rv, ok := a.view.(*TextReaderView); ok {
		sub = "正在阅读《" + rv.book.Title + "》"
	} else if iv, ok := a.view.(*ImageReaderView); ok {
		sub = "正在阅读《" + iv.book.Title + "》"
	}
	c.DrawTextCenter(Rect{60, c.H/2 - 10, c.W - 120, 46}, sub, 24, 70)
	importNow := time.Now()
	battPct, battChg := RefreshBatteryNow()
	battLabel := fmt.Sprintf("电量 %d%%", battPct)
	if battChg {
		battLabel = fmt.Sprintf("充电中 %d%%", battPct)
	}
	c.DrawTextCenter(Rect{0, c.H/2 + 46, c.W, 74}, importNow.Format("15:04"), 56, 15)
	c.DrawTextCenter(Rect{0, c.H/2 + 122, c.W, 38}, formatFullDate(importNow)+"  ·  "+battLabel, 21, 90)
	c.DrawTextCenter(Rect{0, c.H - 130, c.W, 40}, "短按电源键或左右滑动唤醒", 20, 110)
	a.screen.Blit(c.Img, true)
}

func (a *App) wakeUp() {
	if !a.sleeping {
		return
	}
	a.sleeping = false
	a.powerMenu = false
	// Wait briefly for Kindle's native screensaver teardown before redrawing Shuku
	time.Sleep(600 * time.Millisecond)
	SetBrightness(a.savedBright)
	if a.view != nil {
		a.view.Render(true)
	}
}

func (a *App) showPowerMenu() {
	if a.sleeping {
		a.sleeping = false
		SetBrightness(a.savedBright)
	}
	a.powerMenu = true
	a.renderPowerMenu()
}

func (a *App) renderPowerMenu() {
	c := a.canvas
	box := Rect{90, 220, c.W - 180, 560}
	c.FillRect(box, 252)
	c.StrokeRect(box, 3, 20)
	c.FillRect(Rect{box.X, box.Y, box.W, 74}, 240)
	c.HLine(box.X, box.Y+74, box.W, 2, 40)
	c.DrawTextCenter(Rect{box.X, box.Y, box.W, 74}, "电源选项", 28, 0)

	btnX := box.X + 36
	btnW := box.W - 72
	btnH := 70
	gap := 18
	y0 := box.Y + 98

	c.DrawButton(Rect{btnX, y0, btnW, btnH}, "关闭屏幕（休眠）", 24, false)
	c.DrawButton(Rect{btnX, y0 + (btnH + gap), btnW, btnH}, "重启 Kindle", 24, false)
	c.DrawButton(Rect{btnX, y0 + 2*(btnH+gap), btnW, btnH}, "彻底关机", 24, false)
	c.DrawButton(Rect{btnX, y0 + 3*(btnH+gap), btnW, btnH}, "退出到原生 Kindle", 24, false)
	c.DrawButton(Rect{btnX, y0 + 4*(btnH+gap), btnW, btnH}, "取消", 24, true)

	a.screen.Blit(c.Img, false)
}

func (a *App) handlePowerMenu(ev TouchEvent) {
	if ev.Kind != TouchTap {
		return
	}
	c := a.canvas
	box := Rect{90, 220, c.W - 180, 560}
	btnX := box.X + 36
	btnW := box.W - 72
	btnH := 70
	gap := 18
	y0 := box.Y + 98

	// 1. Sleep (real hardware suspend via powerd)
	if (Rect{btnX, y0, btnW, btnH}).Contains(ev.X, ev.Y) {
		a.enterSleep()
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "-i", "powerButton", "1").Run()
		return
	}
	// 2. Reboot
	if (Rect{btnX, y0 + (btnH + gap), btnW, btnH}).Contains(ev.X, ev.Y) {
		a.syncBeforePowerAction()
		c.Clear(255)
		c.DrawTextCenter(Rect{0, c.H/2 - 30, c.W, 60}, "正在重启 Kindle...", 30, 20)
		a.screen.Blit(c.Img, true)
		_ = exec.Command("reboot").Run()
		a.quit = true
		return
	}
	// 3. Power off
	if (Rect{btnX, y0 + 2*(btnH+gap), btnW, btnH}).Contains(ev.X, ev.Y) {
		a.syncBeforePowerAction()
		SetBrightness(0)
		c.Clear(255)
		c.DrawTextCenter(Rect{0, c.H/2 - 30, c.W, 60}, "已关机", 34, 40)
		c.DrawTextCenter(Rect{0, c.H/2 + 30, c.W, 40}, "按电源键重新开机", 20, 100)
		a.screen.Blit(c.Img, true)
		_ = exec.Command("poweroff").Run()
		a.quit = true
		return
	}
	// 4. Exit to native Kindle
	if (Rect{btnX, y0 + 3*(btnH+gap), btnW, btnH}).Contains(ev.X, ev.Y) {
		a.syncBeforePowerAction()
		a.powerMenu = false
		a.quit = true
		return
	}
	// 5. Cancel or tap outside
	if (Rect{btnX, y0 + 4*(btnH+gap), btnW, btnH}).Contains(ev.X, ev.Y) || !box.Contains(ev.X, ev.Y) {
		a.powerMenu = false
		if a.view != nil {
			a.view.Render(true)
		}
		return
	}
}

func (a *App) syncBeforePowerAction() {
	if rv, ok := a.view.(*TextReaderView); ok {
		rv.syncProgress(false)
	} else if iv, ok := a.view.(*ImageReaderView); ok {
		iv.syncProgress(false)
	}
}
