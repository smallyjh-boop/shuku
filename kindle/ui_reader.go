package main

import (
	"fmt"
	"strings"
	"time"
)

var translateLangList = []struct {
	code, name string
}{
	{"zh-Hans", "简体中文"},
	{"zh-Hant", "繁體中文"},
	{"en", "English"},
	{"ja", "日本語"},
	{"ko", "한국어"},
	{"fr", "Français"},
	{"de", "Deutsch"},
	{"es", "Español"},
	{"th", "ภาษาไทย"},
}

func translateLangName(code string) string {
	for _, l := range translateLangList {
		if l.code == code {
			return l.name
		}
	}
	return "简体中文"
}

type TextReaderView struct {
	app           *App
	book          BookItem
	meta          *ChaptersResp
	chIdx         int
	ch            *ChapterTextResp
	pages         [][]string
	pageIdx       int
	menuOpen      bool
	menuTab       int // 0=导航 1=排版 2=工具
	tocOpen       bool
	tocPage       int
	bmOpen        bool
	bookmarks     []BookmarkItem
	langPicker    bool
	translateOn   bool
	translatedTxt []string // translated lines for current page
	translatedKey string
	conflictProg  *Progress
	finishPopup   bool
	nextBook      *BookItem
	baseTS        int64
	lastSyncAt    time.Time
	statusMsg     string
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
		var cached ChaptersResp
		if v.app.cache.GetJSON(v.app.cache.ChaptersMetaKey(v.book.ID), &cached) {
			meta = &cached
		} else {
			return err
		}
	} else {
		v.app.cache.PutJSON(v.app.cache.ChaptersMetaKey(v.book.ID), meta)
		v.app.cache.SaveOfflineBook(v.book)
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
	if v.app.cfg.NightMode {
		c.Invert()
	}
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
	v.translatedKey = ""
	v.translatedTxt = nil
	v.paginate()
	if frac < 0 {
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

func (v *TextReaderView) applyT2S(s string) string {
	if !v.app.cfg.T2S {
		return s
	}
	m := v.app.ensureT2S()
	if len(m) == 0 {
		return s
	}
	rs := []rune(s)
	changed := false
	for i, r := range rs {
		if x, ok := m[r]; ok {
			rs[i] = x
			changed = true
		}
	}
	if !changed {
		return s
	}
	return string(rs)
}

func (v *TextReaderView) paginate() {
	c := v.app.canvas
	size := int(v.app.cfg.FontSize)
	lineStep := int(v.app.cfg.FontSize * v.app.cfg.LineHeight)
	padX := v.app.cfg.MarginX
	topY := 40
	bottomY := c.H - 58
	maxW := c.W - padX*2
	linesPerPage := (bottomY - topY) / lineStep
	if linesPerPage < 4 {
		linesPerPage = 4
	}

	var allLines []string
	if v.ch.Title != "" {
		allLines = append(allLines, v.applyT2S(v.ch.Title), "")
	}
	text := v.applyT2S(v.ch.Text)
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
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

func (v *TextReaderView) currentPageText() string {
	if v.pageIdx < 0 || v.pageIdx >= len(v.pages) {
		return ""
	}
	return strings.Join(v.pages[v.pageIdx], "")
}

func (v *TextReaderView) ensureTranslation() {
	if !v.translateOn {
		return
	}
	key := fmt.Sprintf("%d:%d:%s", v.chIdx, v.pageIdx, v.app.cfg.TranslateTo)
	if v.translatedKey == key {
		return
	}
	raw := v.currentPageText()
	if strings.TrimSpace(raw) == "" {
		return
	}
	v.showLoading("正在翻译本页 → " + translateLangName(v.app.cfg.TranslateTo) + "...")
	resp, err := v.app.api.Translate([]string{raw}, v.app.cfg.TranslateTo)
	if err != nil || len(resp.Translations) == 0 {
		v.translatedTxt = []string{"（翻译失败，请检查网络）"}
		v.translatedKey = key
		return
	}
	c := v.app.canvas
	maxW := c.W - v.app.cfg.MarginX*2
	trSize := int(v.app.cfg.FontSize) - 4
	if trSize < 18 {
		trSize = 18
	}
	var lines []string
	for _, p := range strings.Split(strings.ReplaceAll(resp.Translations[0], "\r\n", "\n"), "\n") {
		lines = append(lines, c.WrapParagraph(p, trSize, maxW, false)...)
	}
	v.translatedTxt = lines
	v.translatedKey = key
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

func (v *TextReaderView) currentLocation() string {
	if v.ch != nil && v.ch.Loc != "" {
		return v.ch.Loc
	}
	return fmt.Sprintf("ch:%d:%.4f", v.chIdx, float64(v.pageIdx)/float64(maxInt(1, len(v.pages))))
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
	loc := v.currentLocation()
	run := func() {
		resp, err := v.app.api.PutProgress(v.book.ID, v.meta.FileID, loc, pct, secs, v.baseTS)
		if err != nil {
			return
		}
		if resp.UpdatedAt > 0 {
			v.baseTS = resp.UpdatedAt
		}
		if resp.Conflict && resp.Current != nil && resp.Current.Percent > pct+0.005 {
			v.conflictProg = resp.Current
		}
	}
	if async {
		go run()
	} else {
		run()
	}
}

func (v *TextReaderView) cacheNextChapters(count int) {
	if v.meta == nil {
		return
	}
	end := v.chIdx + count
	if end > len(v.meta.Chapters) {
		end = len(v.meta.Chapters)
	}
	v.app.cache.SaveOfflineBook(v.book)
	done := 0
	total := end - v.chIdx
	for i := v.chIdx; i < end; i++ {
		key := v.app.cache.ChapterKey(v.book.ID, i)
		var tmp ChapterTextResp
		if !v.app.cache.GetJSON(key, &tmp) {
			if f, err := v.app.api.GetChapterText(v.book.ID, i); err == nil {
				v.app.cache.PutJSON(key, f)
			}
		}
		done++
		if done%5 == 0 || done == total {
			v.statusMsg = fmt.Sprintf("正在离线缓存：%d / %d 章", done, total)
			v.Render(false)
		}
	}
	v.statusMsg = fmt.Sprintf("已离线缓存后续 %d 章（断网可读）", done)
	v.Render(false)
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
	if v.bmOpen {
		v.renderBookmarks(full)
		return
	}
	if v.langPicker {
		v.renderLangPicker(full)
		return
	}
	if v.translateOn {
		v.ensureTranslation()
	}

	c := v.app.canvas
	c.Clear(255)

	size := int(v.app.cfg.FontSize)
	lineStep := int(v.app.cfg.FontSize * v.app.cfg.LineHeight)
	padX := v.app.cfg.MarginX
	topY := 40

	if v.translateOn && len(v.translatedTxt) > 0 {
		// Split-screen top: original, bottom: translation
		midY := c.H/2 - 12
		if v.pageIdx >= 0 && v.pageIdx < len(v.pages) {
			y := topY
			for _, line := range v.pages[v.pageIdx] {
				if y+size > midY-8 {
					break
				}
				c.DrawText(padX, y, line, size-2, 10)
				y += lineStep - 3
			}
		}
		c.HLine(padX, midY, c.W-padX*2, 2, 140)
		c.DrawText(padX, midY+8, "译文（"+translateLangName(v.app.cfg.TranslateTo)+"）", 16, 100)
		trSize := size - 4
		if trSize < 18 {
			trSize = 18
		}
		y := midY + 34
		for _, line := range v.translatedTxt {
			if y+trSize > c.H-56 {
				break
			}
			c.DrawText(padX, y, line, trSize, 45)
			y += int(float64(trSize) * 1.45)
		}
	} else {
		if v.pageIdx >= 0 && v.pageIdx < len(v.pages) {
			for i, line := range v.pages[v.pageIdx] {
				c.DrawText(padX, topY+i*lineStep, line, size, 10)
			}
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
		title = v.applyT2S(v.ch.Title)
	}
	titleMaxW := infoX - padX - 16
	if titleMaxW > 60 {
		c.DrawTextEllipsis(padX, footY, titleMaxW, title, 17, 95)
	}

	if v.conflictProg != nil {
		v.drawConflictPopup()
	} else if v.finishPopup {
		v.drawFinishPopup()
	} else if v.menuOpen {
		v.drawMenuOverlay()
	}

	if v.app.cfg.NightMode {
		c.Invert()
	}
	v.app.screen.Blit(c.Img, full)
}

func (v *TextReaderView) drawConflictPopup() {
	c := v.app.canvas
	box := Rect{90, 340, c.W - 180, 260}
	c.FillRect(box, 252)
	c.StrokeRect(box, 3, 20)
	c.DrawTextCenter(Rect{box.X, box.Y + 24, box.W, 44}, "发现更新的阅读进度", 26, 0)
	dev := v.conflictProg.Device
	if dev == "" {
		dev = "其他设备"
	}
	c.DrawTextCenter(Rect{box.X + 20, box.Y + 86, box.W - 40, 40}, fmt.Sprintf("%s 已读到 %.1f%%，是否跳转？", dev, v.conflictProg.Percent*100), 21, 50)
	hw := (box.W - 60) / 2
	c.DrawButton(Rect{box.X + 24, box.Y + 168, hw, 62}, "留在当前", 22, false)
	c.DrawButton(Rect{box.X + 36 + hw, box.Y + 168, hw, 62}, "跳到最新", 22, true)
}

func (v *TextReaderView) drawFinishPopup() {
	c := v.app.canvas
	box := Rect{80, 290, c.W - 160, 380}
	c.FillRect(box, 252)
	c.StrokeRect(box, 3, 20)
	c.DrawTextCenter(Rect{box.X, box.Y + 26, box.W, 44}, "本书已读完", 30, 0)
	c.DrawTextCenter(Rect{box.X + 24, box.Y + 80, box.W - 48, 38}, "《"+v.book.Title+"》", 22, 60)
	btnX := box.X + 36
	btnW := box.W - 72
	c.DrawButton(Rect{btnX, box.Y + 140, btnW, 60}, "标记为「已读完」并返回书架", 22, true)
	if v.nextBook != nil {
		c.DrawButton(Rect{btnX, box.Y + 216, btnW, 60}, "续读下一卷："+v.nextBook.Title, 21, false)
	} else {
		c.DrawButton(Rect{btnX, box.Y + 216, btnW, 60}, "直接返回书架", 22, false)
	}
	c.DrawButton(Rect{btnX, box.Y + 292, btnW, 56}, "取消", 21, false)
}

func (v *TextReaderView) drawMenuOverlay() {
	c := v.app.canvas
	// Top bar
	c.FillRect(Rect{0, 0, c.W, 74}, 245)
	c.HLine(0, 74, c.W, 2, 20)
	c.DrawButton(Rect{16, 12, 124, 50}, "< 书架", 21, false)
	c.DrawTextEllipsis(152, 24, c.W-300, v.book.Title, 23, 0)
	c.DrawButton(Rect{c.W - 134, 12, 118, 50}, "+ 书签", 21, false)

	// Bottom tabbed panel (y = H-312 .. H)
	py := c.H - 312
	c.FillRect(Rect{0, py, c.W, 312}, 246)
	c.HLine(0, py, c.W, 2, 20)

	// Status line
	if v.statusMsg != "" {
		c.DrawText(24, py+10, v.statusMsg, 18, 50)
	} else {
		c.DrawText(24, py+10, fmt.Sprintf("第 %d/%d 章 · 字号 %.0f · 背光 %d/24 · %s",
			v.chIdx+1, len(v.meta.Chapters), v.app.cfg.FontSize, v.app.brightness, time.Now().Format("15:04")), 17, 65)
	}

	// 3 Menu Tabs: 导航 | 排版 | 工具
	tw := (c.W - 48 - 20) / 3
	tabY := py + 42
	c.DrawButton(Rect{24, tabY, tw, 46}, "导航与亮度", 20, v.menuTab == 0)
	c.DrawButton(Rect{24 + tw + 10, tabY, tw, 46}, "排版与显示", 20, v.menuTab == 1)
	c.DrawButton(Rect{24 + 2*(tw+10), tabY, tw, 46}, "翻译与工具", 20, v.menuTab == 2)

	bw := (c.W - 48 - 30) / 4
	y1 := py + 104
	y2 := py + 174
	y3 := py + 244

	switch v.menuTab {
	case 0: // 导航与亮度
		c.DrawButton(Rect{24, y1, bw, 56}, "目录", 21, false)
		c.DrawButton(Rect{24 + bw + 10, y1, bw, 56}, "书签列表", 20, false)
		c.DrawButton(Rect{24 + 2*(bw+10), y1, bw, 56}, "上一章", 21, false)
		c.DrawButton(Rect{24 + 3*(bw+10), y1, bw, 56}, "下一章", 21, false)

		c.DrawButton(Rect{24, y2, bw, 56}, "背光 关", 20, v.app.brightness == 0)
		c.DrawButton(Rect{24 + bw + 10, y2, bw, 56}, "亮度 -", 21, false)
		c.DrawButton(Rect{24 + 2*(bw+10), y2, bw, 56}, "亮度 +", 21, false)
		c.DrawButton(Rect{24 + 3*(bw+10), y2, bw, 56}, "同步", 21, false)

		// Draggable / tappable progress slider + numeric % jump button
		track := Rect{24, y3 + 18, c.W - 196, 16}
		c.FillRect(track, 224)
		c.StrokeRect(track, 2, 60)
		pct := v.currentPercent()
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
		c.FillRect(Rect{knobX, y3 + 6, 20, 40}, 15)
		c.DrawButton(Rect{c.W - 158, y3, 134, 54}, fmt.Sprintf("%.1f%% ▸", pct*100), 19, false)

	case 1: // 排版与显示
		c.DrawButton(Rect{24, y1, bw, 56}, "字号 -", 21, false)
		c.DrawButton(Rect{24 + bw + 10, y1, bw, 56}, "字号 +", 21, false)
		c.DrawButton(Rect{24 + 2*(bw+10), y1, bw, 56}, fmt.Sprintf("行距%.1f", v.app.cfg.LineHeight), 19, false)
		marginLbl := "边距:标"
		if v.app.cfg.MarginX <= 24 {
			marginLbl = "边距:窄"
		} else if v.app.cfg.MarginX >= 56 {
			marginLbl = "边距:宽"
		}
		c.DrawButton(Rect{24 + 3*(bw+10), y1, bw, 56}, marginLbl, 19, false)

		c.DrawButton(Rect{24, y2, bw, 56}, "夜间反色", 20, v.app.cfg.NightMode)
		c.DrawButton(Rect{24 + bw + 10, y2, bw, 56}, "繁转简", 20, v.app.cfg.T2S)
		c.DrawButton(Rect{24 + 2*(bw+10), y2, bw, 56}, "单手翻页", 20, v.app.cfg.OneHand)
		c.DrawButton(Rect{24 + 3*(bw+10), y2, bw, 56}, "切换字体", 20, false)

		c.DrawButton(Rect{24, y3, c.W - 48, 54}, "打开系统设置（更多选项）", 20, false)

	case 2: // 翻译与工具
		c.DrawButton(Rect{24, y1, tw, 56}, "翻译本页", 21, v.translateOn)
		c.DrawButton(Rect{24 + tw + 10, y1, tw, 56}, "目标:"+translateLangName(v.app.cfg.TranslateTo), 18, false)
		c.DrawButton(Rect{24 + 2*(tw+10), y1, tw, 56}, "查字典/AI", 21, false)

		c.DrawButton(Rect{24, y2, tw, 56}, "缓存后20章", 20, false)
		c.DrawButton(Rect{24 + tw + 10, y2, tw, 56}, "标为已读完", 20, false)
		c.DrawButton(Rect{24 + 2*(tw+10), y2, tw, 56}, "电源选项", 20, false)

		c.DrawButton(Rect{24, y3, c.W - 48, 54}, "返回书架", 21, false)
	}
}

func (v *TextReaderView) renderLangPicker(full bool) {
	c := v.app.canvas
	c.Clear(255)
	c.FillRect(Rect{0, 0, c.W, 70}, 242)
	c.HLine(0, 70, c.W, 2, 30)
	c.DrawText(24, 18, "选择翻译目标语言", 28, 0)
	c.DrawButton(Rect{c.W - 130, 12, 108, 46}, "关闭", 22, false)

	rowH := 84
	for i, l := range translateLangList {
		y := 92 + i*rowH
		active := v.app.cfg.TranslateTo == l.code
		c.DrawButton(Rect{36, y, c.W - 72, 68}, l.name+"  ("+l.code+")", 24, active)
	}
	if v.app.cfg.NightMode {
		c.Invert()
	}
	v.app.screen.Blit(c.Img, full)
}

func (v *TextReaderView) renderBookmarks(full bool) {
	c := v.app.canvas
	c.Clear(255)
	c.FillRect(Rect{0, 0, c.W, 70}, 242)
	c.HLine(0, 70, c.W, 2, 30)
	c.DrawText(24, 18, "本书书签", 28, 0)
	c.DrawButton(Rect{c.W - 130, 12, 108, 46}, "关闭", 22, false)

	if len(v.bookmarks) == 0 {
		c.DrawTextCenter(Rect{0, 380, c.W, 60}, "还没有书签（点菜单右上角「+ 书签」添加）", 22, 100)
	} else {
		rowH := 88
		for i := 0; i < len(v.bookmarks) && i < 10; i++ {
			bm := v.bookmarks[i]
			y := 86 + i*rowH
			lbl := bm.Label
			if lbl == "" {
				lbl = bm.Location
			}
			c.DrawTextEllipsis(28, y+12, c.W-150, lbl, 22, 0)
			if bm.Text != "" {
				c.DrawTextEllipsis(28, y+46, c.W-150, bm.Text, 18, 95)
			}
			c.DrawButton(Rect{c.W - 108, y + 18, 84, 48}, "删除", 19, false)
			c.HLine(24, y+rowH-1, c.W-48, 1, 210)
		}
	}
	if v.app.cfg.NightMode {
		c.Invert()
	}
	v.app.screen.Blit(c.Img, full)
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
		c.DrawTextEllipsis(32, y+22, c.W-64, v.applyT2S(ch.Title), 22, 10)
		c.HLine(24, y+rowH-1, c.W-48, 1, 210)
	}
	footY := c.H - 76
	c.HLine(0, footY-8, c.W, 2, 50)
	totalPages := (len(v.meta.Chapters) + perPage - 1) / perPage
	c.DrawButton(Rect{24, footY, 160, 56}, "上一页", 22, false)
	c.DrawTextCenter(Rect{200, footY, c.W - 400, 56}, fmt.Sprintf("%d / %d", v.tocPage+1, maxInt(1, totalPages)), 20, 50)
	c.DrawButton(Rect{c.W - 184, footY, 160, 56}, "下一页", 22, false)
	if v.app.cfg.NightMode {
		c.Invert()
	}
	v.app.screen.Blit(c.Img, full)
}

func (v *TextReaderView) jumpPercent(target float64) {
	if v.meta == nil || len(v.meta.Chapters) == 0 {
		return
	}
	if target < 0 {
		target = 0
	}
	if target > 0.99 {
		target = 0.99
	}
	charPos := int(target * float64(v.meta.Total))
	idx := 0
	for i, ch := range v.meta.Chapters {
		if ch.Start <= charPos {
			idx = i
		} else {
			break
		}
	}
	ch := v.meta.Chapters[idx]
	frac := 0.0
	if ch.Chars > 0 {
		frac = float64(charPos-ch.Start) / float64(ch.Chars)
	}
	if v.loadChapter(idx, frac) == nil {
		v.syncProgress(true)
		v.Render(true)
	}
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
		return
	}
	// Reached end of book: fetch next volume in series and show finish popup
	v.nextBook, _ = v.app.api.GetNextInSeries(v.book.ID)
	v.finishPopup = true
	v.Render(false)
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
	if v.bmOpen {
		v.handleBookmarks(ev)
		return
	}
	if v.langPicker {
		v.handleLangPicker(ev)
		return
	}
	if v.conflictProg != nil && ev.Kind == TouchTap {
		box := Rect{90, 340, c.W - 180, 260}
		hw := (box.W - 60) / 2
		if (Rect{box.X + 36 + hw, box.Y + 168, hw, 62}).Contains(ev.X, ev.Y) {
			pct := v.conflictProg.Percent
			v.conflictProg = nil
			v.jumpPercent(pct)
			return
		}
		v.conflictProg = nil
		v.Render(true)
		return
	}
	if v.finishPopup && ev.Kind == TouchTap {
		box := Rect{80, 290, c.W - 160, 380}
		btnX := box.X + 36
		btnW := box.W - 72
		if (Rect{btnX, box.Y + 140, btnW, 60}).Contains(ev.X, ev.Y) {
			_ = v.app.api.MarkReadState(v.book.ID, "done")
			v.finishPopup = false
			v.app.openShelf()
			return
		}
		if (Rect{btnX, box.Y + 216, btnW, 60}).Contains(ev.X, ev.Y) {
			nb := v.nextBook
			v.finishPopup = false
			if nb != nil {
				v.app.openBook(*nb)
			} else {
				v.app.openShelf()
			}
			return
		}
		v.finishPopup = false
		v.Render(true)
		return
	}

	if v.menuOpen {
		py := c.H - 312
		y3 := py + 244
		// Allow dragging OR tapping on the progress slider in Tab 0
		if v.menuTab == 0 && (ev.Kind == TouchTap || ev.Kind == TouchSwipeLeft || ev.Kind == TouchSwipeRight) {
			sliderHit := Rect{16, y3 - 4, c.W - 180, 62}
			if sliderHit.Contains(ev.X, ev.Y) {
				trackX := 24
				trackW := c.W - 196
				pct := float64(ev.X-trackX) / float64(trackW)
				if pct < 0 {
					pct = 0
				}
				if pct > 0.995 {
					pct = 0.995
				}
				v.menuOpen = false
				v.jumpPercent(pct)
				return
			}
		}
		if ev.Kind != TouchTap {
			return
		}
		if (Rect{16, 12, 124, 50}).Contains(ev.X, ev.Y) {
			v.syncProgress(false)
			v.app.openShelf()
			return
		}
		if (Rect{c.W - 134, 12, 118, 50}).Contains(ev.X, ev.Y) {
			lbl := fmt.Sprintf("%s (%.1f%%)", v.ch.Title, v.currentPercent()*100)
			snippet := v.currentPageText()
			if rs := []rune(snippet); len(rs) > 40 {
				snippet = string(rs[:40]) + "…"
			}
			if _, err := v.app.api.AddBookmark(v.book.ID, v.currentLocation(), lbl, snippet); err == nil {
				v.statusMsg = "已添加书签并同步到书库"
			} else {
				v.statusMsg = "添加书签失败：" + err.Error()
			}
			v.Render(false)
			return
		}

		tw := (c.W - 48 - 20) / 3
		tabY := py + 42
		for i := 0; i < 3; i++ {
			if (Rect{24 + i*(tw+10), tabY, tw, 46}).Contains(ev.X, ev.Y) {
				v.menuTab = i
				v.statusMsg = ""
				v.Render(false)
				return
			}
		}

		bw := (c.W - 48 - 30) / 4
		y1, y2 := py+104, py+174

		switch v.menuTab {
		case 0: // 导航与亮度
			if (Rect{24, y1, bw, 56}).Contains(ev.X, ev.Y) {
				v.menuOpen = false
				v.tocOpen = true
				v.tocPage = v.chIdx / 12
				v.Render(true)
				return
			}
			if (Rect{24 + bw + 10, y1, bw, 56}).Contains(ev.X, ev.Y) {
				v.menuOpen = false
				v.bookmarks, _ = v.app.api.ListBookmarks(v.book.ID)
				v.bmOpen = true
				v.Render(true)
				return
			}
			if (Rect{24 + 2*(bw+10), y1, bw, 56}).Contains(ev.X, ev.Y) && v.chIdx > 0 {
				v.menuOpen = false
				v.showLoading("加载上一章...")
				if v.loadChapter(v.chIdx-1, 0) == nil {
					v.syncProgress(true)
					v.Render(true)
				}
				return
			}
			if (Rect{24 + 3*(bw+10), y1, bw, 56}).Contains(ev.X, ev.Y) && v.chIdx+1 < len(v.meta.Chapters) {
				v.menuOpen = false
				v.showLoading("加载下一章...")
				if v.loadChapter(v.chIdx+1, 0) == nil {
					v.syncProgress(true)
					v.Render(true)
				}
				return
			}
			if (Rect{24, y2, bw, 56}).Contains(ev.X, ev.Y) {
				v.app.adjustBrightness(-v.app.brightness)
				v.statusMsg = "背光已关闭"
				v.Render(false)
				return
			}
			if (Rect{24 + bw + 10, y2, bw, 56}).Contains(ev.X, ev.Y) {
				v.app.adjustBrightness(-2)
				v.statusMsg = fmt.Sprintf("背光 %d/24", v.app.brightness)
				v.Render(false)
				return
			}
			if (Rect{24 + 2*(bw+10), y2, bw, 56}).Contains(ev.X, ev.Y) {
				v.app.adjustBrightness(2)
				v.statusMsg = fmt.Sprintf("背光 %d/24", v.app.brightness)
				v.Render(false)
				return
			}
			if (Rect{24 + 3*(bw+10), y2, bw, 56}).Contains(ev.X, ev.Y) {
				v.syncProgress(false)
				v.statusMsg = "进度已同步到书库"
				v.Render(false)
				return
			}
			if (Rect{c.W - 158, y3, 134, 54}).Contains(ev.X, ev.Y) {
				v.menuOpen = false
				jv := &PercentJumpView{
					app:        v.app,
					returnView: v,
					title:      v.book.Title,
					curPct:     v.currentPercent(),
					onJump: func(pct float64) {
						v.jumpPercent(pct)
					},
				}
				v.app.view = jv
				jv.Render(true)
				return
			}

		case 1: // 排版与显示
			if (Rect{24, y1, bw, 56}).Contains(ev.X, ev.Y) && v.app.cfg.FontSize > 18 {
				frac := float64(v.pageIdx) / float64(maxInt(1, len(v.pages)))
				v.app.cfg.FontSize -= 2
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				v.paginate()
				v.pageIdx = int(frac * float64(len(v.pages)))
				v.Render(true)
				return
			}
			if (Rect{24 + bw + 10, y1, bw, 56}).Contains(ev.X, ev.Y) && v.app.cfg.FontSize < 48 {
				frac := float64(v.pageIdx) / float64(maxInt(1, len(v.pages)))
				v.app.cfg.FontSize += 2
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				v.paginate()
				v.pageIdx = int(frac * float64(len(v.pages)))
				v.Render(true)
				return
			}
			if (Rect{24 + 2*(bw+10), y1, bw, 56}).Contains(ev.X, ev.Y) {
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
				v.Render(true)
				return
			}
			if (Rect{24 + 3*(bw+10), y1, bw, 56}).Contains(ev.X, ev.Y) {
				frac := float64(v.pageIdx) / float64(maxInt(1, len(v.pages)))
				switch {
				case v.app.cfg.MarginX <= 24:
					v.app.cfg.MarginX = 38
				case v.app.cfg.MarginX < 56:
					v.app.cfg.MarginX = 64
				default:
					v.app.cfg.MarginX = 20
				}
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				v.paginate()
				v.pageIdx = int(frac * float64(len(v.pages)))
				v.Render(true)
				return
			}
			if (Rect{24, y2, bw, 56}).Contains(ev.X, ev.Y) {
				v.app.cfg.NightMode = !v.app.cfg.NightMode
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				v.Render(true)
				return
			}
			if (Rect{24 + bw + 10, y2, bw, 56}).Contains(ev.X, ev.Y) {
				frac := float64(v.pageIdx) / float64(maxInt(1, len(v.pages)))
				v.app.cfg.T2S = !v.app.cfg.T2S
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				v.paginate()
				v.pageIdx = int(frac * float64(len(v.pages)))
				v.Render(true)
				return
			}
			if (Rect{24 + 2*(bw+10), y2, bw, 56}).Contains(ev.X, ev.Y) {
				v.app.cfg.OneHand = !v.app.cfg.OneHand
				_ = saveConfig(v.app.cfgPath, v.app.cfg)
				if v.app.cfg.OneHand {
					v.statusMsg = "单手模式：点左右皆下一页，右滑上一页"
				} else {
					v.statusMsg = "标准模式：点左上一页，点右下一页"
				}
				v.Render(false)
				return
			}
			if (Rect{24 + 3*(bw+10), y2, bw, 56}).Contains(ev.X, ev.Y) {
				v.app.cycleFont()
				v.paginate()
				v.statusMsg = "已切换字体"
				v.Render(true)
				return
			}
			if (Rect{24, y3, c.W - 48, 54}).Contains(ev.X, ev.Y) {
				v.syncProgress(false)
				v.app.openSettings()
				return
			}

		case 2: // 翻译与工具
			if (Rect{24, y1, tw, 56}).Contains(ev.X, ev.Y) {
				v.translateOn = !v.translateOn
				v.menuOpen = false
				v.Render(true)
				return
			}
			if (Rect{24 + tw + 10, y1, tw, 56}).Contains(ev.X, ev.Y) {
				v.menuOpen = false
				v.langPicker = true
				v.Render(true)
				return
			}
			if (Rect{24 + 2*(tw+10), y1, tw, 56}).Contains(ev.X, ev.Y) {
				v.menuOpen = false
				dv := &DictView{
					app:         v.app,
					returnView:  v,
					bookTitle:   v.book.Title,
					bookAuthor:  v.book.Author,
					contextText: v.currentPageText(),
				}
				v.app.view = dv
				dv.Render(true)
				return
			}
			if (Rect{24, y2, tw, 56}).Contains(ev.X, ev.Y) {
				v.cacheNextChapters(20)
				return
			}
			if (Rect{24 + tw + 10, y2, tw, 56}).Contains(ev.X, ev.Y) {
				if err := v.app.api.MarkReadState(v.book.ID, "done"); err == nil {
					v.statusMsg = "已标记为「已读完」"
				} else {
					v.statusMsg = "标记失败：" + err.Error()
				}
				v.Render(false)
				return
			}
			if (Rect{24 + 2*(tw+10), y2, tw, 56}).Contains(ev.X, ev.Y) {
				v.menuOpen = false
				v.app.showPowerMenu()
				return
			}
			if (Rect{24, y3, c.W - 48, 54}).Contains(ev.X, ev.Y) {
				v.syncProgress(false)
				v.app.openShelf()
				return
			}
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
		if ev.X >= c.W/3 && ev.X <= c.W*2/3 {
			v.menuOpen = true
			v.statusMsg = ""
			v.Render(false)
		} else if v.app.cfg.OneHand {
			// Single-hand mode: tapping either left or right turns forward!
			v.nextPage()
		} else if ev.X < c.W/3 {
			v.prevPage()
		} else {
			v.nextPage()
		}
	}
}

func (v *TextReaderView) handleLangPicker(ev TouchEvent) {
	if ev.Kind != TouchTap {
		return
	}
	c := v.app.canvas
	if (Rect{c.W - 130, 12, 108, 46}).Contains(ev.X, ev.Y) {
		v.langPicker = false
		v.Render(true)
		return
	}
	rowH := 84
	for i, l := range translateLangList {
		y := 92 + i*rowH
		if (Rect{36, y, c.W - 72, 68}).Contains(ev.X, ev.Y) {
			v.app.cfg.TranslateTo = l.code
			_ = saveConfig(v.app.cfgPath, v.app.cfg)
			v.translatedKey = ""
			v.langPicker = false
			v.translateOn = true
			v.Render(true)
			return
		}
	}
}

func (v *TextReaderView) handleBookmarks(ev TouchEvent) {
	if ev.Kind != TouchTap {
		return
	}
	c := v.app.canvas
	if (Rect{c.W - 130, 12, 108, 46}).Contains(ev.X, ev.Y) {
		v.bmOpen = false
		v.Render(true)
		return
	}
	rowH := 88
	for i := 0; i < len(v.bookmarks) && i < 10; i++ {
		bm := v.bookmarks[i]
		y := 86 + i*rowH
		if (Rect{c.W - 108, y + 18, 84, 48}).Contains(ev.X, ev.Y) {
			_ = v.app.api.DeleteBookmark(bm.ID)
			v.bookmarks = append(v.bookmarks[:i], v.bookmarks[i+1:]...)
			v.renderBookmarks(false)
			return
		}
		if (Rect{0, y, c.W - 115, rowH}).Contains(ev.X, ev.Y) {
			v.bmOpen = false
			// Jump to matching chapter loc or ch:idx:frac
			var idx int
			var frac float64
			if n, _ := fmt.Sscanf(bm.Location, "ch:%d:%f", &idx, &frac); n >= 1 {
				if v.loadChapter(idx, frac) == nil {
					v.Render(true)
					return
				}
			}
			for ci, ch := range v.meta.Chapters {
				if ch.Loc != "" && ch.Loc == bm.Location {
					if v.loadChapter(ci, 0) == nil {
						v.Render(true)
						return
					}
				}
			}
			v.Render(true)
			return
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
