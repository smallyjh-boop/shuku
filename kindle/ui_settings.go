package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type SettingsView struct {
	app    *App
	tab    int // 0=系统与网络 1=阅读与统计
	stats  *StatsResp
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
    i=0
    while [ "$i" -lt 45 ]; do
        APP=$(lipc-get-prop com.lab126.appmgrd activeApp 2>/dev/null)
        if [ -n "$APP" ]; then
            break
        fi
        sleep 2
        i=$((i + 2))
    done
    sleep 3
    if [ ! -f /tmp/shuku_no_autostart ] && [ -f /mnt/us/shuku/autostart ] && [ -f /mnt/us/extensions/shuku/bin/start.sh ]; then
        /bin/sh /mnt/us/extensions/shuku/bin/start.sh kiosk
    fi
end script
EOF
mntroot ro 2>/dev/null`).Run()
		v.status = "已开启开机自动进书库"
	}
}

func fmtDurationMin(secs int) string {
	if secs < 60 {
		return fmt.Sprintf("%d秒", secs)
	}
	mins := secs / 60
	if mins < 60 {
		return fmt.Sprintf("%d分钟", mins)
	}
	return fmt.Sprintf("%d小时%d分", mins/60, mins%60)
}

func (v *SettingsView) Render(full bool) {
	c := v.app.canvas
	c.Clear(255)

	// Header
	c.FillRect(Rect{0, 0, c.W, 74}, 244)
	c.HLine(0, 74, c.W, 2, 30)
	c.DrawButton(Rect{20, 14, 118, 46}, "< 书架", 22, false)
	c.DrawText(156, 20, "系统设置", 30, 0)

	// Top Tabs
	hw := (c.W - 56 - 16) / 2
	c.DrawButton(Rect{28, 90, hw, 48}, "系统与网络", 22, v.tab == 0)
	c.DrawButton(Rect{28 + hw + 16, 90, hw, 48}, "阅读与统计", 22, v.tab == 1)
	c.HLine(0, 150, c.W, 1, 180)

	bw := (c.W - 56 - 30) / 4

	if v.tab == 0 {
		// Device Status Card
		now := time.Now()
		battPct, battChg := RefreshBatteryNow()
		freeMB := GetFreeStorageMB(filepath.Dir(v.app.cfgPath))
		cacheMB := float64(v.app.cache.SizeBytes()) / (1024 * 1024)
		battTxt := fmt.Sprintf("%d%%", battPct)
		if battChg {
			battTxt = fmt.Sprintf("充电 %d%%", battPct)
		}
		c.FillRect(Rect{28, 166, c.W - 56, 78}, 248)
		c.StrokeRect(Rect{28, 166, c.W - 56, 78}, 1, 170)
		c.DrawText(44, 178, fmt.Sprintf("%s  %s  ·  电量 %s", formatFullDate(now), now.Format("15:04"), battTxt), 19, 20)
		c.DrawText(44, 210, fmt.Sprintf("剩余存储: %d MB  ·  书库缓存: %.1f MB", freeMB, cacheMB), 18, 80)

		// Network & Wi-Fi
		y := 262
		wifiOn := GetWifiEnabled()
		wifiLbl := "Wi-Fi：已关闭"
		if wifiOn {
			wifiLbl = "Wi-Fi：已开启"
		}
		netType := "远程 / Tailscale"
		if strings.Contains(v.app.api.ActiveURL(), "192.168.") || strings.Contains(v.app.api.ActiveURL(), "10.") {
			netType = "局域网直连"
		}
		c.DrawTextEllipsis(28, y, c.W-56, "服务器："+netType+" ("+v.app.api.ActiveURL()+")", 18, 70)
		c.DrawButton(Rect{28, y + 32, hw, 54}, wifiLbl, 21, wifiOn)
		c.DrawButton(Rect{28 + hw + 16, y + 32, hw, 54}, "重测线路", 21, false)

		// Backlight
		y = 370
		c.DrawText(28, y, fmt.Sprintf("屏幕背光（当前 %d / 24）", v.app.brightness), 20, 25)
		c.DrawButton(Rect{28, y + 34, bw, 52}, "关闭", 20, v.app.brightness == 0)
		c.DrawButton(Rect{28 + bw + 10, y + 34, bw, 52}, "暗一点", 20, false)
		c.DrawButton(Rect{28 + 2*(bw+10), y + 34, bw, 52}, "亮一点", 20, false)
		c.DrawButton(Rect{28 + 3*(bw+10), y + 34, bw, 52}, "最亮", 20, v.app.brightness == 24)

		// Full refresh frequency
		y = 474
		c.DrawText(28, y, fmt.Sprintf("防残影全刷频率（当前每 %d 页）", v.app.cfg.FullRefreshEvery), 20, 25)
		freqs := []struct {
			label string
			val   int
		}{
			{"每 3 页", 3},
			{"每 6 页", 6},
			{"每 10 页", 10},
			{"每 20 页", 20},
		}
		for i, f := range freqs {
			c.DrawButton(Rect{28 + i*(bw+10), y + 34, bw, 52}, f.label, 19, v.app.cfg.FullRefreshEvery == f.val)
		}

		// Autostart, Cache, Pair, Full Refresh
		y = 584
		autoLbl := "开机自启：已关闭"
		autoOn := v.isAutostartEnabled()
		if autoOn {
			autoLbl = "开机自启：已开启"
		}
		c.DrawButton(Rect{28, y, hw, 58}, autoLbl, 21, autoOn)
		c.DrawButton(Rect{28 + hw + 16, y, hw, 58}, fmt.Sprintf("清理缓存 (%.1fMB)", cacheMB), 20, false)

		y = 660
		c.DrawButton(Rect{28, y, hw, 58}, "重新配对设备", 21, false)
		c.DrawButton(Rect{28 + hw + 16, y, hw, 58}, "全刷屏幕", 21, false)
	} else {
		// Tab 1: Reading Stats & Preferences
		if v.stats == nil {
			v.stats, _ = v.app.api.GetStats()
		}
		c.FillRect(Rect{28, 166, c.W - 56, 108}, 248)
		c.StrokeRect(Rect{28, 166, c.W - 56, 108}, 1, 160)
		c.DrawText(44, 178, "我的阅读统计（多设备合并）", 20, 15)
		if v.stats != nil {
			c.DrawText(44, 212, fmt.Sprintf("今日：%s    本周：%s    连续阅读：%d 天",
				fmtDurationMin(v.stats.Today), fmtDurationMin(v.stats.Week), v.stats.Streak), 19, 40)
			c.DrawText(44, 242, fmt.Sprintf("累计阅读：%s    读过：%d 本    今年读完：%d 本",
				fmtDurationMin(v.stats.Total), v.stats.BooksRead, v.stats.FinishedYear), 18, 80)
		} else {
			c.DrawText(44, 218, "离线中，连网后可查看阅读统计", 19, 100)
		}

		// Font size
		y := 294
		c.DrawText(28, y, fmt.Sprintf("默认字号（当前 %.0f）", v.app.cfg.FontSize), 20, 25)
		sizes := []struct {
			label string
			val   float64
		}{
			{"小字", 24}, {"标准", 28}, {"大字", 34}, {"特大", 40},
		}
		for i, s := range sizes {
			c.DrawButton(Rect{28 + i*(bw+10), y + 34, bw, 52}, s.label, 20, int(v.app.cfg.FontSize) == int(s.val))
		}

		// Line spacing
		y = 398
		c.DrawText(28, y, fmt.Sprintf("默认行距（当前 %.2f）", v.app.cfg.LineHeight), 20, 25)
		tw := (c.W - 56 - 20) / 3
		spacings := []struct {
			label string
			val   float64
		}{
			{"紧凑", 1.35}, {"标准", 1.55}, {"宽松", 1.80},
		}
		for i, sp := range spacings {
			active := v.app.cfg.LineHeight >= sp.val-0.08 && v.app.cfg.LineHeight <= sp.val+0.08
			c.DrawButton(Rect{28 + i*(tw+10), y + 34, tw, 52}, sp.label, 20, active)
		}

		// Margins
		y = 502
		c.DrawText(28, y, fmt.Sprintf("页边距（当前 %dpx）", v.app.cfg.MarginX), 20, 25)
		margins := []struct {
			label string
			val   int
		}{
			{"窄边距", 20}, {"标准", 38}, {"宽边距", 64},
		}
		for i, m := range margins {
			c.DrawButton(Rect{28 + i*(tw+10), y + 34, tw, 52}, m.label, 20, v.app.cfg.MarginX == m.val)
		}

		// Toggles: NightMode, T2S, OneHand, Font, TranslateLang
		y = 608
		c.DrawButton(Rect{28, y, bw, 58}, "夜间反色", 20, v.app.cfg.NightMode)
		c.DrawButton(Rect{28 + bw + 10, y, bw, 58}, "繁转简", 20, v.app.cfg.T2S)
		c.DrawButton(Rect{28 + 2*(bw+10), y, bw, 58}, "单手翻页", 20, v.app.cfg.OneHand)
		c.DrawButton(Rect{28 + 3*(bw+10), y, bw, 58}, "日漫方向", 20, v.app.cfg.MangaRTL)

		y = 682
		fontName := "系统默认"
		if v.app.cfg.FontPath != "" {
			fontName = strings.TrimSuffix(filepath.Base(v.app.cfg.FontPath), filepath.Ext(v.app.cfg.FontPath))
		}
		c.DrawButton(Rect{28, y, hw, 58}, "字体: "+fontName, 19, false)
		c.DrawButton(Rect{28 + hw + 16, y, hw, 58}, "翻译目标: "+translateLangName(v.app.cfg.TranslateTo), 19, false)
	}

	if v.status != "" {
		c.DrawTextCenter(Rect{28, 760, c.W - 56, 44}, v.status, 20, 40)
	}

	// Bottom: Power Menu & Return to native Kindle
	c.HLine(0, c.H-120, c.W, 1, 180)
	c.DrawButton(Rect{28, c.H - 96, hw, 68}, "电源选项（休眠/关机）", 21, false)
	c.DrawButton(Rect{28 + hw + 16, c.H - 96, hw, 68}, "退回原生 Kindle", 22, false)

	if v.app.cfg.NightMode {
		c.Invert()
	}
	v.app.screen.Blit(c.Img, full)
}

func (v *SettingsView) Handle(ev TouchEvent) {
	if ev.Kind != TouchTap {
		return
	}
	c := v.app.canvas
	hw := (c.W - 56 - 16) / 2
	bw := (c.W - 56 - 30) / 4
	tw := (c.W - 56 - 20) / 3

	// Back to shelf
	if (Rect{20, 14, 118, 46}).Contains(ev.X, ev.Y) {
		v.app.openShelf()
		return
	}
	// Top tabs
	if (Rect{28, 90, hw, 48}).Contains(ev.X, ev.Y) {
		v.tab = 0
		v.status = ""
		v.Render(false)
		return
	}
	if (Rect{28 + hw + 16, 90, hw, 48}).Contains(ev.X, ev.Y) {
		v.tab = 1
		v.status = ""
		v.Render(false)
		return
	}

	// Bottom buttons
	if (Rect{28, c.H - 96, hw, 68}).Contains(ev.X, ev.Y) {
		v.app.showPowerMenu()
		return
	}
	if (Rect{28 + hw + 16, c.H - 96, hw, 68}).Contains(ev.X, ev.Y) {
		v.app.quit = true
		return
	}

	if v.tab == 0 {
		// Wi-Fi toggle & Re-probe (y=294..348)
		if (Rect{28, 294, hw, 54}).Contains(ev.X, ev.Y) {
			next := !GetWifiEnabled()
			SetWifiEnabled(next)
			if next {
				v.status = "已打开 Wi-Fi（请稍候几秒自动重连）"
			} else {
				v.status = "已关闭 Wi-Fi（离线省电模式）"
			}
			v.Render(false)
			return
		}
		if (Rect{28 + hw + 16, 294, hw, 54}).Contains(ev.X, ev.Y) {
			u := v.app.api.Probe()
			v.status = "已连接：" + u
			v.Render(false)
			return
		}
		// Backlight (y=404..456)
		if (Rect{28, 404, bw, 52}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(-v.app.brightness)
			v.status = "背光已关闭"
			v.Render(false)
			return
		}
		if (Rect{28 + bw + 10, 404, bw, 52}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(-2)
			v.status = fmt.Sprintf("背光已调至 %d/24", v.app.brightness)
			v.Render(false)
			return
		}
		if (Rect{28 + 2*(bw+10), 404, bw, 52}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(2)
			v.status = fmt.Sprintf("背光已调至 %d/24", v.app.brightness)
			v.Render(false)
			return
		}
		if (Rect{28 + 3*(bw+10), 404, bw, 52}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(24 - v.app.brightness)
			v.status = "背光已调至最亮"
			v.Render(false)
			return
		}
		// Full refresh freq (y=508..560)
		freqs := []int{3, 6, 10, 20}
		for i, val := range freqs {
			if (Rect{28 + i*(bw+10), 508, bw, 52}).Contains(ev.X, ev.Y) {
				v.app.cfg.FullRefreshEvery = val
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				v.status = fmt.Sprintf("已设为每 %d 页全刷一次", val)
				v.Render(false)
				return
			}
		}
		// Autostart & Clear cache (y=584..642)
		if (Rect{28, 584, hw, 58}).Contains(ev.X, ev.Y) {
			v.toggleAutostart()
			v.Render(false)
			return
		}
		if (Rect{28 + hw + 16, 584, hw, 58}).Contains(ev.X, ev.Y) {
			v.app.cache.ClearAll()
			v.status = "本地缓存已清理"
			v.Render(false)
			return
		}
		// Re-pair & Full refresh (y=660..718)
		if (Rect{28, 660, hw, 58}).Contains(ev.X, ev.Y) {
			v.app.openPair("")
			return
		}
		if (Rect{28 + hw + 16, 660, hw, 58}).Contains(ev.X, ev.Y) {
			v.status = "已全刷屏幕"
			v.Render(true)
			return
		}
	} else {
		// Tab 1: Font sizes (y=328..380)
		sizes := []float64{24, 28, 34, 40}
		for i, val := range sizes {
			if (Rect{28 + i*(bw+10), 328, bw, 52}).Contains(ev.X, ev.Y) {
				v.app.cfg.FontSize = val
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				v.status = fmt.Sprintf("默认字号已设为 %.0f", val)
				v.Render(false)
				return
			}
		}
		// Line spacings (y=432..484)
		spacings := []float64{1.35, 1.55, 1.80}
		for i, val := range spacings {
			if (Rect{28 + i*(tw+10), 432, tw, 52}).Contains(ev.X, ev.Y) {
				v.app.cfg.LineHeight = val
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				v.status = fmt.Sprintf("默认行距已设为 %.2f", val)
				v.Render(false)
				return
			}
		}
		// Margins (y=536..588)
		margins := []int{20, 38, 64}
		for i, val := range margins {
			if (Rect{28 + i*(tw+10), 536, tw, 52}).Contains(ev.X, ev.Y) {
				v.app.cfg.MarginX = val
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				v.status = fmt.Sprintf("页边距已设为 %dpx", val)
				v.Render(false)
				return
			}
		}
		// Toggles (y=608..666)
		if (Rect{28, 608, bw, 58}).Contains(ev.X, ev.Y) {
			v.app.cfg.NightMode = !v.app.cfg.NightMode
			_ = saveConfig(v.app.cfgPath, v.app.cfg)
			v.Render(true)
			return
		}
		if (Rect{28 + bw + 10, 608, bw, 58}).Contains(ev.X, ev.Y) {
			v.app.cfg.T2S = !v.app.cfg.T2S
			_ = saveConfig(v.app.cfgPath, v.app.cfg)
			v.status = "已切换繁转简设置"
			v.Render(false)
			return
		}
		if (Rect{28 + 2*(bw+10), 608, bw, 58}).Contains(ev.X, ev.Y) {
			v.app.cfg.OneHand = !v.app.cfg.OneHand
			_ = saveConfig(v.app.cfgPath, v.app.cfg)
			v.status = "已切换单手翻页设置"
			v.Render(false)
			return
		}
		if (Rect{28 + 3*(bw+10), 608, bw, 58}).Contains(ev.X, ev.Y) {
			v.app.cfg.MangaRTL = !v.app.cfg.MangaRTL
			_ = saveConfig(v.app.cfgPath, v.app.cfg)
			v.status = "已切换漫画翻页方向"
			v.Render(false)
			return
		}
		// Font cycle & Translate target language cycle (y=682..740)
		if (Rect{28, 682, hw, 58}).Contains(ev.X, ev.Y) {
			name := v.app.cycleFont()
			v.status = "当前字体：" + name + "（自定义字体请放 /mnt/us/fonts/）"
			v.Render(true)
			return
		}
		if (Rect{28 + hw + 16, 682, hw, 58}).Contains(ev.X, ev.Y) {
			idx := 0
			for i, l := range translateLangList {
				if l.code == v.app.cfg.TranslateTo {
					idx = i
					break
				}
			}
			next := translateLangList[(idx+1)%len(translateLangList)]
			v.app.cfg.TranslateTo = next.code
			_ = saveConfig(v.app.cfgPath, v.app.cfg)
			v.status = "翻译目标语言已设为：" + next.name
			v.Render(false)
			return
		}
	}
}
