package main

import (
	"fmt"
	"strings"
)

const shelfPerPage = 7

var sortModes = []struct {
	id, label string
}{
	{"recent", "最近阅读"},
	{"added", "最近添加"},
	{"title", "按书名"},
	{"author", "按作者"},
}

type ShelfView struct {
	app          *App
	tab          string // "reading" | "all" | "book" | "comic" | "want"
	sortIdx      int
	query        string
	page         int
	total        int
	books        []BookItem
	status       string
	brightPopup  bool
}

func NewShelfView(app *App) *ShelfView {
	return &ShelfView{app: app, tab: "reading"}
}

func (v *ShelfView) Load() {
	v.status = "正在加载书库..."
	v.Render(false)
	resp, err := v.app.api.ListBooks(v.tab, sortModes[v.sortIdx].id, v.query, shelfPerPage, v.page*shelfPerPage)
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
	// If "reading" tab is empty on initial open, fall back to "all"
	if v.query == "" && v.tab == "reading" && v.page == 0 && len(v.books) == 0 {
		v.tab = "all"
		if resp2, err2 := v.app.api.ListBooks("all", sortModes[v.sortIdx].id, "", shelfPerPage, 0); err2 == nil {
			v.total = resp2.Total
			v.books = resp2.Books
		}
	}
	v.status = ""
	v.Render(true)
}

func (v *ShelfView) getCoverBytes(b BookItem) []byte {
	if b.Cover == "" {
		return nil
	}
	key := v.app.cache.CoverKey(b.ID)
	if data, ok := v.app.cache.GetBytes(key); ok {
		return data
	}
	data, err := v.app.api.GetCover(b.ID, 80)
	if err != nil || len(data) == 0 {
		return nil
	}
	v.app.cache.PutBytes(key, data)
	return data
}

func (v *ShelfView) Render(full bool) {
	c := v.app.canvas
	c.Clear(255)

	// Clean Header (No "配对" or "退出" clutter!)
	c.FillRect(Rect{0, 0, c.W, 74}, 246)
	c.HLine(0, 74, c.W, 2, 35)
	c.DrawText(24, 14, "书库", 32, 0)
	sub := fmt.Sprintf("共 %d 本", v.total)
	if strings.Contains(v.app.api.ActiveURL(), "192.168.") {
		sub += " · 局域网"
	} else if v.app.api.ActiveURL() != "" {
		sub += " · 远程"
	}
	c.DrawText(98, 28, sub, 18, 95)

	// 3 clean top-right actions: 搜索 | 背光 | 设置
	c.DrawButton(Rect{c.W - 332, 14, 96, 46}, "搜索", 21, v.query != "")
	c.DrawButton(Rect{c.W - 226, 14, 106, 46}, fmt.Sprintf("背光%d", v.app.brightness), 20, v.brightPopup)
	c.DrawButton(Rect{c.W - 110, 14, 88, 46}, "设置", 21, false)

	// Tabs or Active Search Banner
	if v.query != "" {
		c.FillRect(Rect{20, 86, c.W - 40, 48}, 240)
		c.StrokeRect(Rect{20, 86, c.W - 40, 48}, 1, 120)
		c.DrawText(36, 98, "搜索: "+v.query, 22, 10)
		c.DrawButton(Rect{c.W - 150, 92, 122, 36}, "清除搜索", 18, false)
	} else {
		tabs := []struct {
			id, label string
		}{
			{"reading", "在读"},
			{"all", "全部"},
			{"book", "图书"},
			{"comic", "漫画"},
			{"want", "想读"},
		}
		tabW := (c.W - 40 - 32) / 5
		for i, t := range tabs {
			r := Rect{20 + i*(tabW+8), 86, tabW, 46}
			c.DrawButton(r, t.label, 21, v.tab == t.id)
		}
	}

	// Sub-bar: Sort & Refresh
	c.DrawText(24, 145, "排序: "+sortModes[v.sortIdx].label+" ▾", 18, 70)
	c.DrawText(c.W-108, 145, "刷新列表", 18, 70)
	c.HLine(0, 174, c.W, 1, 180)

	// Book cards (7 rows × 108px)
	listTop := 180
	rowH := 108
	if v.status != "" {
		c.DrawTextCenter(Rect{0, 400, c.W, 60}, v.status, 24, 60)
	} else if len(v.books) == 0 {
		c.DrawTextCenter(Rect{0, 400, c.W, 60}, "这里还没有书", 26, 100)
	} else {
		for i, b := range v.books {
			y := listTop + i*rowH
			// Cover thumbnail (58x82)
			covRect := Rect{24, y + 13, 58, 82}
			if cov := v.getCoverBytes(b); cov != nil {
				c.FillRect(covRect, 248)
				_ = c.DrawImageFit(cov, covRect)
				c.StrokeRect(covRect, 1, 140)
			} else {
				// Clean minimalist book cover placeholder
				c.FillRect(covRect, 242)
				c.StrokeRect(covRect, 1, 120)
				c.FillRect(Rect{covRect.X + 6, covRect.Y, 2, covRect.H}, 170)
				tag := "书"
				if b.Kind == "comic" {
					tag = "漫"
				}
				c.DrawTextCenter(covRect, tag, 22, 90)
			}

			// Title & Author
			textX := 98
			textMaxW := c.W - textX - 130
			c.DrawTextEllipsis(textX, y+16, textMaxW, b.Title, 25, 0)
			author := b.Author
			if author == "" {
				author = "未知作者"
			}
			c.DrawTextEllipsis(textX, y+52, textMaxW, author, 19, 95)

			// Format tag
			fmtTag := strings.ToUpper(strings.Split(b.Formats, ",")[0])
			if fmtTag != "" {
				tagW := c.Measure(fmtTag, 15) + 14
				tagRect := Rect{textX, y + 80, tagW, 20}
				c.StrokeRect(tagRect, 1, 130)
				c.DrawTextCenter(tagRect, fmtTag, 14, 70)
			}

			// Right progress badge & sleek progress bar
			pctText := "未读"
			if b.ReadState == "done" || b.Percent >= 0.995 {
				pctText = "已读完"
			} else if b.Percent > 0 {
				pctText = fmt.Sprintf("%.0f%%", b.Percent*100)
			}
			pw := c.Measure(pctText, 20)
			c.DrawText(c.W-26-pw, y+26, pctText, 20, 35)

			bar := Rect{c.W - 116, y + 60, 90, 7}
			c.FillRect(bar, 232)
			c.StrokeRect(bar, 1, 120)
			fillW := int(float64(bar.W-2) * b.Percent)
			if fillW > 0 {
				c.FillRect(Rect{bar.X + 1, bar.Y + 1, fillW, bar.H - 2}, 25)
			}

			c.HLine(24, y+rowH-1, c.W-48, 1, 215)
		}
	}

	// Quick Brightness Popup Overlay (if open)
	if v.brightPopup {
		pop := Rect{140, 82, c.W - 164, 92}
		c.FillRect(pop, 250)
		c.StrokeRect(pop, 2, 20)
		bw := (pop.W - 40 - 24) / 4
		by := pop.Y + 18
		c.DrawButton(Rect{pop.X + 16, by, bw, 56}, "关闭", 20, v.app.brightness == 0)
		c.DrawButton(Rect{pop.X + 16 + bw + 8, by, bw, 56}, "暗 -", 21, false)
		c.DrawButton(Rect{pop.X + 16 + 2*(bw+8), by, bw, 56}, "亮 +", 21, false)
		c.DrawButton(Rect{pop.X + 16 + 3*(bw+8), by, bw, 56}, "完成", 20, true)
	}

	// Footer pagination
	footY := c.H - 72
	c.HLine(0, footY-8, c.W, 1, 120)
	totalPages := (v.total + shelfPerPage - 1) / shelfPerPage
	if totalPages < 1 {
		totalPages = 1
	}
	c.DrawButton(Rect{24, footY, 152, 54}, "上一页", 21, false)
	c.DrawTextCenter(Rect{190, footY, c.W - 380, 54}, fmt.Sprintf("第 %d / %d 页", v.page+1, totalPages), 20, 40)
	c.DrawButton(Rect{c.W - 176, footY, 152, 54}, "下一页", 21, false)

	v.app.screen.Blit(c.Img, full)
}

func (v *ShelfView) Handle(ev TouchEvent) {
	c := v.app.canvas
	totalPages := (v.total + shelfPerPage - 1) / shelfPerPage
	if totalPages < 1 {
		totalPages = 1
	}

	if v.brightPopup && ev.Kind == TouchTap {
		pop := Rect{140, 82, c.W - 164, 92}
		bw := (pop.W - 40 - 24) / 4
		by := pop.Y + 18
		if (Rect{pop.X + 16, by, bw, 56}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(-v.app.brightness)
			v.Render(false)
			return
		}
		if (Rect{pop.X + 16 + bw + 8, by, bw, 56}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(-2)
			v.Render(false)
			return
		}
		if (Rect{pop.X + 16 + 2*(bw+8), by, bw, 56}).Contains(ev.X, ev.Y) {
			v.app.adjustBrightness(2)
			v.Render(false)
			return
		}
		if (Rect{pop.X + 16 + 3*(bw+8), by, bw, 56}).Contains(ev.X, ev.Y) || !pop.Contains(ev.X, ev.Y) {
			v.brightPopup = false
			v.Render(false)
			return
		}
		return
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
		// Header: 搜索 | 背光 | 设置
		if (Rect{c.W - 332, 14, 96, 46}).Contains(ev.X, ev.Y) {
			sv := &SearchView{app: v.app, query: v.query, shelf: v}
			v.app.view = sv
			sv.Render(true)
			return
		}
		if (Rect{c.W - 226, 14, 106, 46}).Contains(ev.X, ev.Y) {
			v.brightPopup = !v.brightPopup
			v.Render(false)
			return
		}
		if (Rect{c.W - 110, 14, 88, 46}).Contains(ev.X, ev.Y) {
			v.app.openSettings()
			return
		}

		// Search clear or Tabs
		if v.query != "" {
			if (Rect{c.W - 150, 86, 130, 48}).Contains(ev.X, ev.Y) {
				v.query = ""
				v.page = 0
				v.Load()
				return
			}
		} else {
			tabs := []string{"reading", "all", "book", "comic", "want"}
			tabW := (c.W - 40 - 32) / 5
			for i, id := range tabs {
				if (Rect{20 + i*(tabW+8), 86, tabW, 46}).Contains(ev.X, ev.Y) {
					if v.tab != id {
						v.tab = id
						v.page = 0
						v.Load()
					}
					return
				}
			}
		}

		// Sub-bar: Sort & Refresh
		if (Rect{16, 136, 220, 38}).Contains(ev.X, ev.Y) {
			v.sortIdx = (v.sortIdx + 1) % len(sortModes)
			v.page = 0
			v.Load()
			return
		}
		if (Rect{c.W - 130, 136, 120, 38}).Contains(ev.X, ev.Y) {
			v.app.api.Probe()
			v.Load()
			return
		}

		// Pagination
		footY := c.H - 72
		if (Rect{24, footY, 152, 54}).Contains(ev.X, ev.Y) {
			if v.page > 0 {
				v.page--
				v.Load()
			}
			return
		}
		if (Rect{c.W - 176, footY, 152, 54}).Contains(ev.X, ev.Y) {
			if v.page+1 < totalPages {
				v.page++
				v.Load()
			}
			return
		}

		// Book cards
		listTop := 180
		rowH := 108
		for i, b := range v.books {
			if (Rect{0, listTop + i*rowH, c.W, rowH}).Contains(ev.X, ev.Y) {
				v.app.openBook(b)
				return
			}
		}
	}
}
