package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type SettingsView struct {
	app    *App
	status string
}

func (v *SettingsView) autostartPath() string {
	return filepath.Join(filepath.Dir(v.app.cfgPath), "autostart")
}

func (v *SettingsView) isAutostartEnabled() bool {
	_, err := os.Stat(v.autostartPath())
	return err == nil
}

func (v *SettingsView) toggleAutostart() {
	p := v.autostartPath()
	if v.isAutostartEnabled() {
		_ = os.Remove(p)
		_ = exec.Command("/bin/sh", "-c", "mntroot rw 2>/dev/null; rm -f /etc/upstart/shuku-kiosk.conf; mntroot ro 2>/dev/null").Run()
		v.status = "已关闭开机自动进书库"
	} else {
		_ = os.WriteFile(p, []byte("1\n"), 0o644)
		_ = exec.Command("/bin/sh", "-c", `mntroot rw 2>/dev/null; cat > /etc/upstart/shuku-kiosk.conf << 'EOF'
start on started framework
script
    sleep 12
    if [ -f /mnt/us/shuku/autostart ] && [ -f /mnt/us/extensions/shuku/bin/start.sh ]; then
        /bin/sh /mnt/us/extensions/shuku/bin/start.sh kiosk
    fi
end script
EOF
mntroot ro 2>/dev/null`).Run()
		v.status = "已开启开机自动进书库"
	}
}

func (v *SettingsView) Render(full bool) {
	c := v.app.canvas
	c.Clear(255)

	// Header
	c.FillRect(Rect{0, 0, c.W, 74}, 244)
	c.HLine(0, 74, c.W, 2, 30)
	c.DrawButton(Rect{20, 14, 118, 46}, "< 书架", 22, false)
	c.DrawText(156, 20, "设置", 30, 0)

	y := 96
	// 1. Server status card
	c.DrawText(28, y, "服务器连接", 22, 20)
	netType := "远程 / Tailscale"
	if strings.Contains(v.app.api.ActiveURL(), "192.168.") || strings.Contains(v.app.api.ActiveURL(), "10.") {
		netType = "局域网直连"
	}
	c.DrawTextEllipsis(28, y+34, c.W-200, netType+" · "+v.app.api.ActiveURL(), 18, 90)
	c.DrawButton(Rect{c.W - 156, y + 6, 128, 48}, "重测线路", 20, false)
	c.HLine(24, y+74, c.W-48, 1, 200)

	// 2. Backlight
	y = 190
	c.DrawText(28, y, fmt.Sprintf("屏幕背光（当前 %d / 24）", v.app.brightness), 22, 20)
	bw := (c.W - 56 - 30) / 4
	c.DrawButton(Rect{28, y + 40, bw, 54}, "关闭", 21, v.app.brightness == 0)
	c.DrawButton(Rect{28 + bw + 10, y + 40, bw, 54}, "暗一点", 21, false)
	c.DrawButton(Rect{28 + 2*(bw+10), y + 40, bw, 54}, "亮一点", 21, false)
	c.DrawButton(Rect{28 + 3*(bw+10), y + 40, bw, 54}, "最亮", 21, v.app.brightness == 24)
	c.HLine(24, y+112, c.W-48, 1, 200)

	// 3. Default font size
	y = 320
	c.DrawText(28, y, fmt.Sprintf("默认阅读字号（当前 %.0f）", v.app.cfg.FontSize), 22, 20)
	sizes := []struct {
		label string
		val   float64
	}{
		{"小字", 24},
		{"标准", 28},
		{"大字", 34},
		{"特大", 40},
	}
	for i, s := range sizes {
		c.DrawButton(Rect{28 + i*(bw+10), y + 40, bw, 54}, s.label, 21, int(v.app.cfg.FontSize) == int(s.val))
	}
	c.HLine(24, y+112, c.W-48, 1, 200)

	// 4. Default line spacing
	y = 450
	c.DrawText(28, y, fmt.Sprintf("默认行距（当前 %.2f）", v.app.cfg.LineHeight), 22, 20)
	tw := (c.W - 56 - 20) / 3
	spacings := []struct {
		label string
		val   float64
	}{
		{"紧凑", 1.35},
		{"标准", 1.55},
		{"宽松", 1.80},
	}
	for i, sp := range spacings {
		active := v.app.cfg.LineHeight >= sp.val-0.08 && v.app.cfg.LineHeight <= sp.val+0.08
		c.DrawButton(Rect{28 + i*(tw+10), y + 40, tw, 54}, sp.label, 21, active)
	}
	c.HLine(24, y+112, c.W-48, 1, 200)

	// 5. Boot autostart & Cache & Pairing
	y = 582
	autoLabel := "开机自启：已关闭"
	autoActive := v.isAutostartEnabled()
	if autoActive {
		autoLabel = "开机自启：已开启"
	}
	hw := (c.W - 56 - 16) / 2
	c.DrawButton(Rect{28, y, hw, 62}, autoLabel, 22, autoActive)
	c.DrawButton(Rect{28 + hw + 16, y, hw, 62}, "清理阅读缓存", 22, false)

	y = 664
	c.DrawButton(Rect{28, y, hw, 62}, "重新配对设备", 22, false)
	c.DrawButton(Rect{28 + hw + 16, y, hw, 62}, "全刷屏幕", 22, false)

	if v.status != "" {
		c.DrawTextCenter(Rect{28, 754, c.W - 56, 44}, v.status, 20, 40)
	}

	// Bottom: Power Menu & Return to native Kindle
	c.HLine(0, c.H-120, c.W, 1, 180)
	c.DrawButton(Rect{28, c.H - 96, hw, 68}, "电源选项（休眠/关机）", 21, false)
	c.DrawButton(Rect{28 + hw + 16, c.H - 96, hw, 68}, "退回原生 Kindle", 22, false)

	v.app.screen.Blit(c.Img, full)
}

func (v *SettingsView) Handle(ev TouchEvent) {
	if ev.Kind != TouchTap {
		return
	}
	c := v.app.canvas
	// Back to shelf
	if (Rect{20, 14, 118, 46}).Contains(ev.X, ev.Y) {
		v.app.openShelf()
		return
	}
	// Re-probe network
	if (Rect{c.W - 156, 102, 128, 48}).Contains(ev.X, ev.Y) {
		u := v.app.api.Probe()
		v.status = "已连接：" + u
		v.Render(false)
		return
	}
	bw := (c.W - 56 - 30) / 4
	// Backlight row (y=230..284)
	if (Rect{28, 230, bw, 54}).Contains(ev.X, ev.Y) {
		v.app.adjustBrightness(-v.app.brightness)
		v.status = "背光已关闭"
		v.Render(false)
		return
	}
	if (Rect{28 + bw + 10, 230, bw, 54}).Contains(ev.X, ev.Y) {
		v.app.adjustBrightness(-2)
		v.status = fmt.Sprintf("背光已调至 %d/24", v.app.brightness)
		v.Render(false)
		return
	}
	if (Rect{28 + 2*(bw+10), 230, bw, 54}).Contains(ev.X, ev.Y) {
		v.app.adjustBrightness(2)
		v.status = fmt.Sprintf("背光已调至 %d/24", v.app.brightness)
		v.Render(false)
		return
	}
	if (Rect{28 + 3*(bw+10), 230, bw, 54}).Contains(ev.X, ev.Y) {
		v.app.adjustBrightness(24 - v.app.brightness)
		v.status = "背光已调至最亮"
		v.Render(false)
		return
	}
	// Font sizes (y=360..414)
	sizes := []float64{24, 28, 34, 40}
	for i, val := range sizes {
		if (Rect{28 + i*(bw+10), 360, bw, 54}).Contains(ev.X, ev.Y) {
			v.app.cfg.FontSize = val
			_ = saveConfig(v.app.cfgPath, v.app.cfg)
			v.status = fmt.Sprintf("默认字号已设为 %.0f", val)
			v.Render(false)
			return
		}
	}
	// Line spacings (y=490..544)
	tw := (c.W - 56 - 20) / 3
	spacings := []float64{1.35, 1.55, 1.80}
	for i, val := range spacings {
		if (Rect{28 + i*(tw+10), 490, tw, 54}).Contains(ev.X, ev.Y) {
			v.app.cfg.LineHeight = val
			_ = saveConfig(v.app.cfgPath, v.app.cfg)
			v.status = fmt.Sprintf("默认行距已设为 %.2f", val)
			v.Render(false)
			return
		}
	}
	// Autostart & Clear cache (y=582..644)
	hw := (c.W - 56 - 16) / 2
	if (Rect{28, 582, hw, 62}).Contains(ev.X, ev.Y) {
		v.toggleAutostart()
		v.Render(false)
		return
	}
	if (Rect{28 + hw + 16, 582, hw, 62}).Contains(ev.X, ev.Y) {
		v.app.cache.ClearAll()
		v.status = "本地缓存已清理"
		v.Render(false)
		return
	}
	// Re-pair & Full refresh (y=664..726)
	if (Rect{28, 664, hw, 62}).Contains(ev.X, ev.Y) {
		v.app.openPair("")
		return
	}
	if (Rect{28 + hw + 16, 664, hw, 62}).Contains(ev.X, ev.Y) {
		v.status = "已全刷屏幕"
		v.Render(true)
		return
	}
	// Power Menu or Exit to native Kindle
	if (Rect{28, c.H - 96, hw, 68}).Contains(ev.X, ev.Y) {
		v.app.showPowerMenu()
		return
	}
	if (Rect{28 + hw + 16, c.H - 96, hw, 68}).Contains(ev.X, ev.Y) {
		v.app.quit = true
		return
	}
}
