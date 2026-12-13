package main

import (
	"fmt"
	"strings"
)

const shelfPerPage = 8

type ShelfView struct {
	app    *App
	tab    string // "reading" | "all" | "book" | "comic"
	page   int
	total  int
	books  []BookItem
	status string
}

func NewShelfView(app *App) *ShelfView {
	return &ShelfView{app: app, tab: "reading"}
}

func (v *ShelfView) Load() {
	v.status = "正在加载书库..."
	v.Render(false)
	resp, err := v.app.api.ListBooks(v.tab, shelfPerPage, v.page*shelfPerPage)
	if err != nil {
		if err == ErrUnauthorized {
			v.app.openPair("登录已过期，请重新配对")
			return
		}
		v.status = "加载失败: " + err.Error()
		v.books = nil
		v.Render(false)
		return
	}
	v.total = resp.Total
	v.books = resp.Books
	// If "reading" tab is empty on first open, automatically fall back to "all"
	if v.tab == "reading" && v.page == 0 && len(v.books) == 0 {
		v.tab = "all"
		if resp2, err2 := v.app.api.ListBooks("all", shelfPerPage, 0); err2 == nil {
			v.total = resp2.Total
			v.books = resp2.Books
		}
	}
	v.status = ""
	v.Render(true)
}

func (v *ShelfView) Render(full bool) {
	c := v.app.canvas
	c.Clear(255)

	// Header
	c.FillRect(Rect{0, 0, c.W, 70}, 242)
	c.HLine(0, 70, c.W, 2, 40)
	c.DrawText(20, 18, "书库 Shuku", 28, 0)
	c.DrawButton(Rect{c.W - 500, 12, 76, 46}, "亮-", 20, false)
	c.DrawTextCenter(Rect{c.W - 424, 12, 62, 46}, fmt.Sprintf("%d", v.app.brightness), 20, 30)
	c.DrawButton(Rect{c.W - 362, 12, 76, 46}, "亮+", 20, false)
	c.DrawButton(Rect{c.W - 276, 12, 82, 46}, "刷新", 20, false)
	c.DrawButton(Rect{c.W - 186, 12, 82, 46}, "配对", 20, false)
	c.DrawButton(Rect{c.W - 96, 12, 82, 46}, "退出", 20, false)

	// Tabs
	tabs := []struct {
		id, label string
	}{
		{"reading", "在读"},
		{"all", "全部"},
		{"book", "图书"},
		{"comic", "漫画"},
	}
	tabW := (c.W - 48 - 30) / 4
	for i, t := range tabs {
		r := Rect{24 + i*(tabW+10), 84, tabW, 48}
		c.DrawButton(r, t.label, 22, v.tab == t.id)
	}
	c.HLine(0, 144, c.W, 1, 160)

	// Book list
	listTop := 152
	rowH := 96
	if v.status != "" {
		c.DrawTextCenter(Rect{0, 360, c.W, 60}, v.status, 24, 60)
	} else if len(v.books) == 0 {
		c.DrawTextCenter(Rect{0, 360, c.W, 60}, "这里还没有书", 26, 90)
	} else {
		for i, b := range v.books {
			y := listTop + i*rowH
			c.DrawTextEllipsis(28, y+12, c.W-170, b.Title, 26, 0)
			meta := b.Author
			if meta == "" {
				meta = "未知作者"
			}
			fmts := strings.ToUpper(strings.ReplaceAll(b.Formats, ",", " / "))
			if fmts != "" {
				meta += "  ·  " + fmts
			}
			c.DrawTextEllipsis(28, y+52, c.W-180, meta, 19, 95)

			// Right progress badge
			pctText := "未读"
			if b.ReadState == "done" || b.Percent >= 0.995 {
				pctText = "已读完"
			} else if b.Percent > 0 {
				pctText = fmt.Sprintf("%.0f%%", b.Percent*100)
			}
			c.DrawText(c.W-120, y+22, pctText, 22, 40)

			// Mini progress bar
			bar := Rect{c.W - 124, y+56, 96, 8}
			c.StrokeRect(bar, 1, 100)
			fillW := int(float64(bar.W-2) * b.Percent)
			if fillW > 0 {
				c.FillRect(Rect{bar.X + 1, bar.Y + 1, fillW, bar.H - 2}, 30)
			}

			c.HLine(24, y+rowH-1, c.W-48, 1, 200)
		}
	}

	// Footer pagination
	footY := c.H - 76
	c.HLine(0, footY-8, c.W, 2, 60)
	totalPages := (v.total + shelfPerPage - 1) / shelfPerPage
	if totalPages < 1 {
		totalPages = 1
	}
	c.DrawButton(Rect{24, footY, 160, 56}, "上一页", 22, false)
	c.DrawTextCenter(Rect{200, footY, c.W - 400, 56}, fmt.Sprintf("第 %d / %d 页（共 %d 本）", v.page+1, totalPages, v.total), 20, 40)
	c.DrawButton(Rect{c.W - 184, footY, 160, 56}, "下一页", 22, false)

	v.app.screen.Blit(c.Img, full)
}

func (v *ShelfView) Handle(ev TouchEvent) {
	c := v.app.canvas
	totalPages := (v.total + shelfPerPage - 1) / shelfPerPage
	if totalPages < 1 {
		totalPages = 1
	}

	switch ev.Kind {
	case TouchSwipeLeft:
		if v.page+1 < totalPages {
			v.page++
			v.Load()
		}
		return
	case TouchSwipeRight:
		if v.page > 0 {
			v.page--
			v.Load()
		}
		return
	case TouchTap:
		// Header buttons
		if (Rect{c.W - 500, 12, 76, 46}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(-2)
			v.Render(false)
			return
		}
		if (Rect{c.W - 362, 12, 76, 46}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(2)
			v.Render(false)
			return
		}
		if (Rect{c.W - 276, 12, 82, 46}).Contains(ev.X, ev.Y) {
			v.app.api.Probe()
			v.Load()
			return
		}
		if (Rect{c.W - 186, 12, 82, 46}).Contains(ev.X, ev.Y) {
			v.app.openPair("")
			return
		}
		if (Rect{c.W - 96, 12, 82, 46}).Contains(ev.X, ev.Y) {
			v.app.quit = true
			return
		}
		// Tabs
		tabs := []string{"reading", "all", "book", "comic"}
		tabW := (c.W - 48 - 30) / 4
		for i, id := range tabs {
			r := Rect{24 + i*(tabW+10), 84, tabW, 48}
			if r.Contains(ev.X, ev.Y) {
				if v.tab != id {
					v.tab = id
					v.page = 0
					v.Load()
				}
				return
			}
		}
		// Pagination
		footY := c.H - 76
		if (Rect{24, footY, 160, 56}).Contains(ev.X, ev.Y) {
			if v.page > 0 {
				v.page--
				v.Load()
			}
			return
		}
		if (Rect{c.W - 184, footY, 160, 56}).Contains(ev.X, ev.Y) {
			if v.page+1 < totalPages {
				v.page++
				v.Load()
			}
			return
		}
		// Book rows
		listTop := 152
		rowH := 96
		for i, b := range v.books {
			r := Rect{0, listTop + i*rowH, c.W, rowH}
			if r.Contains(ev.X, ev.Y) {
				v.app.openBook(b)
				return
			}
		}
	}
}
