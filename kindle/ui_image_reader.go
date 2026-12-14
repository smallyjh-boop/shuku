package main

import (
	"fmt"
	"time"
)

// ImageReaderView renders server-rendered PDF pages (?w=758&g=1) and Comic pages (?w=758).
type ImageReaderView struct {
	app        *App
	book       BookItem
	fileID     int64
	isPDF      bool
	totalPages int
	page       int // 0-based internally; PDF API is 1-based
	menuOpen   bool
	baseTS     int64
	lastSyncAt time.Time
}

func NewImageReaderView(app *App, book BookItem, fileID int64, isPDF bool) *ImageReaderView {
	return &ImageReaderView{
		app:        app,
		book:       book,
		fileID:     fileID,
		isPDF:      isPDF,
		lastSyncAt: time.Now(),
	}
}

func (v *ImageReaderView) Open() error {
	c := v.app.canvas
	c.Clear(255)
	c.DrawTextCenter(Rect{0, c.H/2 - 30, c.W, 60}, "正在打开《"+v.book.Title+"》...", 24, 60)
	v.app.screen.Blit(c.Img, false)

	if v.isPDF {
		info, err := v.app.api.GetPDFInfo(v.fileID)
		if err != nil {
			return err
		}
		v.totalPages = info.Pages
	} else {
		info, err := v.app.api.GetComicPages(v.fileID)
		if err != nil {
			return err
		}
		v.totalPages = info.Count
	}
	if v.totalPages <= 0 {
		return fmt.Errorf("未找到可显示的页面")
	}

	if prog, err := v.app.api.GetProgress(v.book.ID); err == nil {
		v.baseTS = prog.UpdatedAt
		var p int
		if n, _ := fmt.Sscanf(prog.Location, "p:%d", &p); n >= 1 && p > 0 {
			if v.isPDF {
				v.page = p - 1
			} else {
				v.page = p
			}
		} else if prog.Percent > 0 {
			v.page = int(prog.Percent * float64(v.totalPages-1))
		}
	}
	if v.page < 0 {
		v.page = 0
	}
	if v.page >= v.totalPages {
		v.page = v.totalPages - 1
	}
	v.Render(true)
	return nil
}

func (v *ImageReaderView) fetchPage(p int) ([]byte, error) {
	kind := "comic"
	if v.isPDF {
		kind = "pdf"
	}
	key := v.app.cache.ImagePageKey(kind, v.fileID, p)
	if b, ok := v.app.cache.GetBytes(key); ok {
		return b, nil
	}
	var (
		data []byte
		err  error
	)
	if v.isPDF {
		data, err = v.app.api.GetPDFPageImage(v.fileID, p+1, v.app.canvas.W)
	} else {
		data, err = v.app.api.GetComicPageImage(v.fileID, p, v.app.canvas.W)
	}
	if err == nil {
		v.app.cache.PutBytes(key, data)
	}
	return data, err
}

func (v *ImageReaderView) syncProgress(async bool) {
	secs := int(time.Since(v.lastSyncAt).Seconds())
	if secs > 600 {
		secs = 60
	}
	v.lastSyncAt = time.Now()
	pct := float64(v.page+1) / float64(maxInt(1, v.totalPages))
	loc := fmt.Sprintf("p:%d:0", v.page+1)
	if !v.isPDF {
		loc = fmt.Sprintf("p:%d:0", v.page)
	}
	run := func() {
		if resp, err := v.app.api.PutProgress(v.book.ID, v.fileID, loc, pct, secs, v.baseTS); err == nil && resp.UpdatedAt > 0 {
			v.baseTS = resp.UpdatedAt
		}
	}
	if async {
		go run()
	} else {
		run()
	}
}

func (v *ImageReaderView) Render(full bool) {
	c := v.app.canvas
	c.Clear(255)

	data, err := v.fetchPage(v.page)
	if err != nil {
		c.DrawTextCenter(Rect{20, c.H/2 - 30, c.W - 40, 60}, "加载第 "+fmt.Sprintf("%d", v.page+1)+" 页失败: "+err.Error(), 22, 40)
	} else {
		_ = c.DrawImageFit(data, Rect{0, 0, c.W, c.H - 36})
	}

	// Prefetch next page in background
	if v.page+1 < v.totalPages {
		np := v.page + 1
		go func() { _, _ = v.fetchPage(np) }()
	}

	// Footer: book title on left; page + date/time + battery icon & % on right
	footY := c.H - 34
	now := time.Now()
	battPct, battChg := GetBattery()
	battStr := fmt.Sprintf("%d%%", battPct)
	if battChg {
		battStr = fmt.Sprintf("+%d%%", battPct)
	}
	battW := c.Measure(battStr, 16)
	c.DrawText(c.W-24-battW, footY, battStr, 16, 65)
	iconX := c.W - 24 - battW - 34
	c.DrawBatteryIcon(iconX, footY+2, battPct, battChg)

	info := fmt.Sprintf("%d/%d · %s", v.page+1, v.totalPages, formatShortDateTime(now))
	iw := c.Measure(info, 16)
	infoX := iconX - iw - 12
	c.DrawText(infoX, footY, info, 16, 70)

	titleMaxW := infoX - 24 - 16
	if titleMaxW > 60 {
		c.DrawTextEllipsis(24, footY, titleMaxW, v.book.Title, 16, 90)
	}

	if v.menuOpen {
		c.FillRect(Rect{0, 0, c.W, 74}, 245)
		c.HLine(0, 74, c.W, 2, 20)
		c.DrawButton(Rect{16, 12, 132, 50}, "< 书架", 22, false)
		c.DrawTextEllipsis(164, 24, c.W-180, v.book.Title, 24, 0)

		py := c.H - 332
		c.FillRect(Rect{0, py, c.W, 332}, 245)
		c.HLine(0, py, c.W, 2, 20)
		bw := (c.W - 48 - 30) / 4
		y0 := py + 18
		// Draggable / tappable progress slider + numeric % jump button
		track := Rect{24, y0 + 18, c.W - 196, 16}
		c.FillRect(track, 224)
		c.StrokeRect(track, 2, 60)
		pct := float64(v.page+1) / float64(maxInt(1, v.totalPages))
		fillW := int(float64(track.W-4) * pct)
		if fillW > 0 {
			c.FillRect(Rect{track.X + 2, track.Y + 2, fillW, track.H - 4}, 25)
		}
		knobX := track.X + fillW - 10
		if knobX < track.X {
			knobX = track.X
		}
		if knobX > track.X+track.W-20 {
			knobX = track.X + track.W - 20
		}
		c.FillRect(Rect{knobX, y0 + 6, 20, 40}, 15)
		c.DrawButton(Rect{c.W - 158, y0, 134, 54}, fmt.Sprintf("%.1f%% ▸", pct*100), 19, false)

		y1 := py + 86
		c.DrawButton(Rect{24, y1, bw, 56}, "-10 页", 21, false)
		c.DrawButton(Rect{24 + bw + 10, y1, bw, 56}, "+10 页", 21, false)
		c.DrawButton(Rect{24 + 2*(bw+10), y1, bw, 56}, "全刷", 21, false)
		c.DrawButton(Rect{24 + 3*(bw+10), y1, bw, 56}, "同步", 21, false)

		y2 := py + 158
		c.DrawButton(Rect{24, y2, bw, 56}, "背光 关", 20, v.app.brightness == 0)
		c.DrawButton(Rect{24 + bw + 10, y2, bw, 56}, "亮度 -", 21, false)
		c.DrawTextCenter(Rect{24 + 2*(bw+10), y2, bw, 56}, fmt.Sprintf("背光 %d/24", v.app.brightness), 19, 40)
		c.DrawButton(Rect{24 + 3*(bw+10), y2, bw, 56}, "亮度 +", 21, false)

		y3 := py + 230
		dirLbl := "国漫(左→右)"
		if v.app.cfg.MangaRTL {
			dirLbl = "日漫(右→左)"
		}
		tw := (c.W - 48 - 20) / 3
		c.DrawButton(Rect{24, y3, tw, 56}, dirLbl, 19, v.app.cfg.MangaRTL)
		c.DrawButton(Rect{24 + tw + 10, y3, tw, 56}, "夜间反色", 20, v.app.cfg.NightMode)
		c.DrawButton(Rect{24 + 2*(tw+10), y3, tw, 56}, "电源选项", 20, false)
	}

	if v.app.cfg.NightMode {
		c.Invert()
	}
	v.app.screen.Blit(c.Img, full)
}

func (v *ImageReaderView) gotoPage(p int, full bool) {
	if p < 0 {
		p = 0
	}
	if p >= v.totalPages {
		p = v.totalPages - 1
	}
	if p != v.page {
		v.page = p
		v.syncProgress(true)
		v.Render(full)
	}
}

func (v *ImageReaderView) Handle(ev TouchEvent) {
	c := v.app.canvas
	if v.menuOpen {
		py := c.H - 332
		y0 := py + 18
		if ev.Kind == TouchTap || ev.Kind == TouchSwipeLeft || ev.Kind == TouchSwipeRight {
			if (Rect{16, y0 - 4, c.W - 180, 62}).Contains(ev.X, ev.Y) {
				pct := float64(ev.X-24) / float64(c.W-196)
				if pct < 0 {
					pct = 0
				}
				if pct > 1 {
					pct = 1
				}
				v.menuOpen = false
				v.gotoPage(int(pct*float64(v.totalPages-1)), true)
				return
			}
		}
		if ev.Kind != TouchTap {
			return
		}
		if (Rect{16, 12, 132, 50}).Contains(ev.X, ev.Y) {
			v.syncProgress(false)
			v.app.openShelf()
			return
		}
		if (Rect{c.W - 158, y0, 134, 54}).Contains(ev.X, ev.Y) {
			v.menuOpen = false
			jv := &PercentJumpView{
				app:        v.app,
				returnView: v,
				title:      v.book.Title,
				curPct:     float64(v.page+1) / float64(maxInt(1, v.totalPages)),
				onJump: func(pct float64) {
					v.gotoPage(int(pct*float64(v.totalPages-1)), true)
				},
			}
			v.app.view = jv
			jv.Render(true)
			return
		}
		bw := (c.W - 48 - 30) / 4
		y1 := py + 86
		if (Rect{24, y1, bw, 56}).Contains(ev.X, ev.Y) {
			v.menuOpen = false
			v.gotoPage(v.page-10, true)
			return
		}
		if (Rect{24 + bw + 10, y1, bw, 56}).Contains(ev.X, ev.Y) {
			v.menuOpen = false
			v.gotoPage(v.page+10, true)
			return
		}
		if (Rect{24 + 2*(bw+10), y1, bw, 56}).Contains(ev.X, ev.Y) {
			v.menuOpen = false
			v.Render(true)
			return
		}
		if (Rect{24 + 3*(bw+10), y1, bw, 56}).Contains(ev.X, ev.Y) {
			v.syncProgress(false)
			v.menuOpen = false
			v.Render(false)
			return
		}
		y2 := py + 158
		if (Rect{24, y2, bw, 56}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(-v.app.brightness)
			v.Render(false)
			return
		}
		if (Rect{24 + bw + 10, y2, bw, 56}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(-2)
			v.Render(false)
			return
		}
		if (Rect{24 + 3*(bw+10), y2, bw, 56}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(2)
			v.Render(false)
			return
		}
		y3 := py + 230
		tw := (c.W - 48 - 20) / 3
		if (Rect{24, y3, tw, 56}).Contains(ev.X, ev.Y) {
			v.app.cfg.MangaRTL = !v.app.cfg.MangaRTL
			_ = saveConfig(v.app.cfgPath, v.app.cfg)
			v.Render(false)
			return
		}
		if (Rect{24 + tw + 10, y3, tw, 56}).Contains(ev.X, ev.Y) {
			v.app.cfg.NightMode = !v.app.cfg.NightMode
			_ = saveConfig(v.app.cfgPath, v.app.cfg)
			v.Render(true)
			return
		}
		if (Rect{24 + 2*(tw+10), y3, tw, 56}).Contains(ev.X, ev.Y) {
			v.menuOpen = false
			v.app.showPowerMenu()
			return
		}
		if ev.Y > 74 && ev.Y < py {
			v.menuOpen = false
			v.Render(false)
		}
		return
	}

	next := func() { v.gotoPage(v.page+1, false) }
	prev := func() { v.gotoPage(v.page-1, false) }
	switch ev.Kind {
	case TouchSwipeLeft:
		if !v.isPDF && v.app.cfg.MangaRTL {
			prev()
		} else {
			next()
		}
	case TouchSwipeRight:
		if !v.isPDF && v.app.cfg.MangaRTL {
			next()
		} else {
			prev()
		}
	case TouchTap:
		if ev.X >= c.W/3 && ev.X <= c.W*2/3 {
			v.menuOpen = true
			v.Render(false)
		} else if ev.X < c.W/3 {
			if !v.isPDF && v.app.cfg.MangaRTL {
				next()
			} else {
				prev()
			}
		} else {
			if !v.isPDF && v.app.cfg.MangaRTL {
				prev()
			} else {
				next()
			}
		}
	}
}
