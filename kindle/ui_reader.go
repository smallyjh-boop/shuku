package main

import (
	"fmt"
	"strings"
	"time"
)

type TextReaderView struct {
	app        *App
	book       BookItem
	meta       *ChaptersResp
	chIdx      int
	ch         *ChapterTextResp
	pages      [][]string
	pageIdx    int
	menuOpen   bool
	tocOpen    bool
	tocPage    int
	baseTS     int64
	lastSyncAt time.Time
	statusMsg  string
}

func NewTextReaderView(app *App, book BookItem) *TextReaderView {
	return &TextReaderView{
		app:        app,
		book:       book,
		lastSyncAt: time.Now(),
	}
}

func (v *TextReaderView) Open() error {
	v.showLoading("正在打开《" + v.book.Title + "》...")
	meta, err := v.app.api.GetChapters(v.book.ID)
	if err != nil {
		// Fall back to offline cache if available
		var cached ChaptersResp
		if v.app.cache.GetJSON(v.app.cache.ChaptersMetaKey(v.book.ID), &cached) {
			meta = &cached
		} else {
			return err
		}
	} else {
		v.app.cache.PutJSON(v.app.cache.ChaptersMetaKey(v.book.ID), meta)
	}
	v.meta = meta
	v.baseTS = meta.Resume.UpdatedAt
	v.chIdx = meta.Resume.Index
	if v.chIdx < 0 || v.chIdx >= len(meta.Chapters) {
		v.chIdx = 0
	}
	if err := v.loadChapter(v.chIdx, meta.Resume.Frac); err != nil {
		return err
	}
	v.Render(true)
	return nil
}

func (v *TextReaderView) showLoading(msg string) {
	c := v.app.canvas
	c.Clear(255)
	c.DrawTextCenter(Rect{0, c.H/2 - 30, c.W, 60}, msg, 24, 60)
	v.app.screen.Blit(c.Img, false)
}

func (v *TextReaderView) loadChapter(idx int, frac float64) error {
	key := v.app.cache.ChapterKey(v.book.ID, idx)
	var ch ChapterTextResp
	if !v.app.cache.GetJSON(key, &ch) {
		fetched, err := v.app.api.GetChapterText(v.book.ID, idx)
		if err != nil {
			return err
		}
		ch = *fetched
		v.app.cache.PutJSON(key, ch)
	}
	v.chIdx = idx
	v.ch = &ch
	v.paginate()
	if frac < 0 {
		// Go to last page of chapter (when turning backward from next chapter)
		v.pageIdx = len(v.pages) - 1
	} else {
		v.pageIdx = int(frac * float64(len(v.pages)))
	}
	if v.pageIdx < 0 {
		v.pageIdx = 0
	}
	if v.pageIdx >= len(v.pages) {
		v.pageIdx = len(v.pages) - 1
	}
	// Prefetch next chapter in background
	if idx+1 < len(v.meta.Chapters) {
		nextIdx := idx + 1
		go func() {
			nk := v.app.cache.ChapterKey(v.book.ID, nextIdx)
			var tmp ChapterTextResp
			if !v.app.cache.GetJSON(nk, &tmp) {
				if f, err := v.app.api.GetChapterText(v.book.ID, nextIdx); err == nil {
					v.app.cache.PutJSON(nk, f)
				}
			}
		}()
	}
	return nil
}

func (v *TextReaderView) paginate() {
	c := v.app.canvas
	size := int(v.app.cfg.FontSize)
	lineStep := int(v.app.cfg.FontSize * v.app.cfg.LineHeight)
	padX := 38
	topY := 44
	bottomY := c.H - 58
	maxW := c.W - padX*2
	linesPerPage := (bottomY - topY) / lineStep
	if linesPerPage < 4 {
		linesPerPage = 4
	}

	var allLines []string
	if v.ch.Title != "" {
		allLines = append(allLines, v.ch.Title, "")
	}
	for _, raw := range strings.Split(strings.ReplaceAll(v.ch.Text, "\r\n", "\n"), "\n") {
		wrapped := c.WrapParagraph(raw, size, maxW, true)
		if len(wrapped) > 0 {
			allLines = append(allLines, wrapped...)
		}
	}
	if len(allLines) == 0 {
		allLines = []string{"（本章无文字内容）"}
	}

	var pages [][]string
	for i := 0; i < len(allLines); i += linesPerPage {
		end := i + linesPerPage
		if end > len(allLines) {
			end = len(allLines)
		}
		pages = append(pages, allLines[i:end])
	}
	v.pages = pages
}

func (v *TextReaderView) currentPercent() float64 {
	if v.meta == nil || v.meta.Total <= 0 || v.ch == nil {
		return 0
	}
	frac := 0.0
	if len(v.pages) > 0 {
		frac = float64(v.pageIdx) / float64(len(v.pages))
	}
	pos := float64(v.ch.Start) + frac*float64(v.ch.Chars)
	p := pos / float64(v.meta.Total)
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	return p
}

func (v *TextReaderView) syncProgress(async bool) {
	if v.meta == nil || v.ch == nil {
		return
	}
	secs := int(time.Since(v.lastSyncAt).Seconds())
	if secs > 600 {
		secs = 60
	}
	v.lastSyncAt = time.Now()
	pct := v.currentPercent()
	loc := v.ch.Loc
	if loc == "" {
		loc = fmt.Sprintf("ch:%d:%.4f", v.chIdx, float64(v.pageIdx)/float64(maxInt(1, len(v.pages))))
	}
	run := func() {
		if resp, err := v.app.api.PutProgress(v.book.ID, v.meta.FileID, loc, pct, secs, v.baseTS); err == nil && resp.UpdatedAt > 0 {
			v.baseTS = resp.UpdatedAt
		}
	}
	if async {
		go run()
	} else {
		run()
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (v *TextReaderView) Render(full bool) {
	if v.tocOpen {
		v.renderTOC(full)
		return
	}
	c := v.app.canvas
	c.Clear(255)

	size := int(v.app.cfg.FontSize)
	lineStep := int(v.app.cfg.FontSize * v.app.cfg.LineHeight)
	padX := 38
	topY := 44

	if v.pageIdx >= 0 && v.pageIdx < len(v.pages) {
		for i, line := range v.pages[v.pageIdx] {
			c.DrawText(padX, topY+i*lineStep, line, size, 10)
		}
	}

	// Footer status bar: chapter title on left; page + % + date/time + battery icon & % on right
	footY := c.H - 42
	c.HLine(padX, footY-8, c.W-padX*2, 1, 210)
	now := time.Now()
	battPct, battChg := GetBattery()
	battStr := fmt.Sprintf("%d%%", battPct)
	if battChg {
		battStr = fmt.Sprintf("+%d%%", battPct)
	}
	battW := c.Measure(battStr, 17)
	c.DrawText(c.W-padX-battW, footY, battStr, 17, 70)
	iconX := c.W - padX - battW - 34
	c.DrawBatteryIcon(iconX, footY+3, battPct, battChg)

	rightInfo := fmt.Sprintf("%d/%d · %.1f%% · %s", v.pageIdx+1, len(v.pages), v.currentPercent()*100, formatShortDateTime(now))
	rw := c.Measure(rightInfo, 17)
	infoX := iconX - rw - 12
	c.DrawText(infoX, footY, rightInfo, 17, 80)

	title := v.book.Title
	if v.ch != nil && v.ch.Title != "" {
		title = v.ch.Title
	}
	titleMaxW := infoX - padX - 16
	if titleMaxW > 60 {
		c.DrawTextEllipsis(padX, footY, titleMaxW, title, 17, 95)
	}

	if v.menuOpen {
		v.drawMenuOverlay()
	}
	v.app.screen.Blit(c.Img, full)
}

func (v *TextReaderView) drawMenuOverlay() {
	c := v.app.canvas
	// Top bar
	c.FillRect(Rect{0, 0, c.W, 74}, 245)
	c.HLine(0, 74, c.W, 2, 20)
	c.DrawButton(Rect{16, 12, 132, 50}, "< 书架", 22, false)
	c.DrawTextEllipsis(164, 24, c.W-180, v.book.Title, 24, 0)

	// Bottom panel
	py := c.H - 266
	c.FillRect(Rect{0, py, c.W, 266}, 245)
	c.HLine(0, py, c.W, 2, 20)
	if v.statusMsg != "" {
		c.DrawText(24, py+12, v.statusMsg, 18, 60)
	} else {
		c.DrawText(24, py+12, fmt.Sprintf("字号 %.0f · 背光 %d/24 · 第 %d/%d 章", v.app.cfg.FontSize, v.app.brightness, v.chIdx+1, len(v.meta.Chapters)), 18, 60)
	}

	bw := (c.W - 48 - 30) / 4
	y1 := py + 48
	c.DrawButton(Rect{24, y1, bw, 58}, "目录", 22, false)
	c.DrawButton(Rect{24 + (bw + 10), y1, bw, 58}, "字号 -", 22, false)
	c.DrawButton(Rect{24 + 2*(bw+10), y1, bw, 58}, "字号 +", 22, false)
	c.DrawButton(Rect{24 + 3*(bw+10), y1, bw, 58}, "全刷", 22, false)

	y2 := py + 120
	c.DrawButton(Rect{24, y2, bw, 58}, "背光 关", 20, v.app.brightness == 0)
	c.DrawButton(Rect{24 + (bw + 10), y2, bw, 58}, "亮度 -", 22, false)
	c.DrawButton(Rect{24 + 2*(bw+10), y2, bw, 58}, "亮度 +", 22, false)
	c.DrawButton(Rect{24 + 3*(bw+10), y2, bw, 58}, "同步进度", 20, false)

	y3 := py + 192
	tw := (c.W - 48 - 20) / 3
	c.DrawButton(Rect{24, y3, tw, 56}, "上一章", 20, false)
	c.DrawButton(Rect{24 + tw + 10, y3, tw, 56}, "切换行距", 20, false)
	c.DrawButton(Rect{24 + 2*(tw+10), y3, tw, 56}, "下一章", 20, false)
}

func (v *TextReaderView) renderTOC(full bool) {
	c := v.app.canvas
	c.Clear(255)
	c.FillRect(Rect{0, 0, c.W, 70}, 242)
	c.HLine(0, 70, c.W, 2, 30)
	c.DrawText(24, 18, "目录", 28, 0)
	c.DrawButton(Rect{c.W - 130, 12, 108, 46}, "关闭", 22, false)

	const perPage = 12
	start := v.tocPage * perPage
	rowH := 70
	for i := 0; i < perPage && start+i < len(v.meta.Chapters); i++ {
		ch := v.meta.Chapters[start+i]
		y := 80 + i*rowH
		if ch.Index == v.chIdx {
			c.FillRect(Rect{16, y, c.W - 32, rowH - 2}, 230)
		}
		c.DrawTextEllipsis(32, y+22, c.W-64, ch.Title, 22, 10)
		c.HLine(24, y+rowH-1, c.W-48, 1, 210)
	}
	footY := c.H - 76
	c.HLine(0, footY-8, c.W, 2, 50)
	totalPages := (len(v.meta.Chapters) + perPage - 1) / perPage
	c.DrawButton(Rect{24, footY, 160, 56}, "上一页", 22, false)
	c.DrawTextCenter(Rect{200, footY, c.W - 400, 56}, fmt.Sprintf("%d / %d", v.tocPage+1, maxInt(1, totalPages)), 20, 50)
	c.DrawButton(Rect{c.W - 184, footY, 160, 56}, "下一页", 22, false)
	v.app.screen.Blit(c.Img, full)
}

func (v *TextReaderView) nextPage() {
	if v.pageIdx+1 < len(v.pages) {
		v.pageIdx++
		v.syncProgress(true)
		v.Render(false)
		return
	}
	if v.chIdx+1 < len(v.meta.Chapters) {
		v.showLoading("加载下一章...")
		if err := v.loadChapter(v.chIdx+1, 0); err == nil {
			v.syncProgress(true)
			v.Render(false)
		}
	}
}

func (v *TextReaderView) prevPage() {
	if v.pageIdx > 0 {
		v.pageIdx--
		v.syncProgress(true)
		v.Render(false)
		return
	}
	if v.chIdx > 0 {
		v.showLoading("加载上一章...")
		if err := v.loadChapter(v.chIdx-1, -1); err == nil {
			v.syncProgress(true)
			v.Render(false)
		}
	}
}

func (v *TextReaderView) Handle(ev TouchEvent) {
	c := v.app.canvas
	if v.tocOpen {
		v.handleTOC(ev)
		return
	}
	if v.menuOpen && ev.Kind == TouchTap {
		if (Rect{16, 12, 132, 50}).Contains(ev.X, ev.Y) {
			v.syncProgress(false)
			v.app.openShelf()
			return
		}
		py := c.H - 266
		bw := (c.W - 48 - 30) / 4
		y1 := py + 48
		if (Rect{24, y1, bw, 58}).Contains(ev.X, ev.Y) {
			v.menuOpen = false
			v.tocOpen = true
			v.tocPage = v.chIdx / 12
			v.Render(true)
			return
		}
		if (Rect{24 + (bw + 10), y1, bw, 58}).Contains(ev.X, ev.Y) {
			if v.app.cfg.FontSize > 18 {
				frac := float64(v.pageIdx) / float64(maxInt(1, len(v.pages)))
				v.app.cfg.FontSize -= 2
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				v.paginate()
				v.pageIdx = int(frac * float64(len(v.pages)))
				v.Render(true)
			}
			return
		}
		if (Rect{24 + 2*(bw+10), y1, bw, 58}).Contains(ev.X, ev.Y) {
			if v.app.cfg.FontSize < 48 {
				frac := float64(v.pageIdx) / float64(maxInt(1, len(v.pages)))
				v.app.cfg.FontSize += 2
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				v.paginate()
				v.pageIdx = int(frac * float64(len(v.pages)))
				v.Render(true)
			}
			return
		}
		if (Rect{24 + 3*(bw+10), y1, bw, 58}).Contains(ev.X, ev.Y) {
			v.menuOpen = false
			v.Render(true)
			return
		}
		y2 := py + 120
		if (Rect{24, y2, bw, 58}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(-v.app.brightness)
			v.statusMsg = "背光已关闭"
			v.Render(false)
			return
		}
		if (Rect{24 + (bw + 10), y2, bw, 58}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(-2)
			v.statusMsg = fmt.Sprintf("当前背光: %d/24", v.app.brightness)
			v.Render(false)
			return
		}
		if (Rect{24 + 2*(bw+10), y2, bw, 58}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(2)
			v.statusMsg = fmt.Sprintf("当前背光: %d/24", v.app.brightness)
			v.Render(false)
			return
		}
		if (Rect{24 + 3*(bw+10), y2, bw, 58}).Contains(ev.X, ev.Y) {
			v.syncProgress(false)
			v.statusMsg = "已同步进度到书库"
			v.Render(false)
			return
		}
		y3 := py + 192
		tw := (c.W - 48 - 20) / 3
		if (Rect{24, y3, tw, 56}).Contains(ev.X, ev.Y) {
			if v.chIdx > 0 {
				v.menuOpen = false
				v.showLoading("加载上一章...")
				if v.loadChapter(v.chIdx-1, 0) == nil {
					v.syncProgress(true)
					v.Render(true)
				}
			}
			return
		}
		if (Rect{24 + tw + 10, y3, tw, 56}).Contains(ev.X, ev.Y) {
			frac := float64(v.pageIdx) / float64(maxInt(1, len(v.pages)))
			switch {
			case v.app.cfg.LineHeight < 1.45:
				v.app.cfg.LineHeight = 1.55
			case v.app.cfg.LineHeight < 1.70:
				v.app.cfg.LineHeight = 1.80
			default:
				v.app.cfg.LineHeight = 1.35
			}
			_ = saveConfig(v.app.cfgPath, v.app.cfg)
			v.paginate()
			v.pageIdx = int(frac * float64(len(v.pages)))
			v.statusMsg = fmt.Sprintf("行距已调至 %.2f", v.app.cfg.LineHeight)
			v.Render(true)
			return
		}
		if (Rect{24 + 2*(tw+10), y3, tw, 56}).Contains(ev.X, ev.Y) {
			if v.chIdx+1 < len(v.meta.Chapters) {
				v.menuOpen = false
				v.showLoading("加载下一章...")
				if v.loadChapter(v.chIdx+1, 0) == nil {
					v.syncProgress(true)
					v.Render(true)
				}
			}
			return
		}
		// Tap outside menu closes it
		if ev.Y > 74 && ev.Y < py {
			v.menuOpen = false
			v.statusMsg = ""
			v.Render(false)
		}
		return
	}

	switch ev.Kind {
	case TouchSwipeLeft:
		v.nextPage()
	case TouchSwipeRight:
		v.prevPage()
	case TouchTap:
		if ev.X < c.W/3 {
			v.prevPage()
		} else if ev.X > c.W*2/3 {
			v.nextPage()
		} else {
			v.menuOpen = true
			v.statusMsg = ""
			v.Render(false)
		}
	}
}

func (v *TextReaderView) handleTOC(ev TouchEvent) {
	if ev.Kind != TouchTap {
		return
	}
	c := v.app.canvas
	const perPage = 12
	totalPages := (len(v.meta.Chapters) + perPage - 1) / perPage
	if (Rect{c.W - 130, 12, 108, 46}).Contains(ev.X, ev.Y) {
		v.tocOpen = false
		v.Render(true)
		return
	}
	footY := c.H - 76
	if (Rect{24, footY, 160, 56}).Contains(ev.X, ev.Y) && v.tocPage > 0 {
		v.tocPage--
		v.renderTOC(false)
		return
	}
	if (Rect{c.W - 184, footY, 160, 56}).Contains(ev.X, ev.Y) && v.tocPage+1 < totalPages {
		v.tocPage++
		v.renderTOC(false)
		return
	}
	start := v.tocPage * perPage
	rowH := 70
	for i := 0; i < perPage && start+i < len(v.meta.Chapters); i++ {
		if (Rect{0, 80 + i*rowH, c.W, rowH}).Contains(ev.X, ev.Y) {
			v.tocOpen = false
			v.showLoading("加载章节...")
			if v.loadChapter(start+i, 0) == nil {
				v.syncProgress(true)
				v.Render(true)
			}
			return
		}
	}
}
