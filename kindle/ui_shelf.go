package main

import (
	"fmt"
	"strings"
	"time"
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
	tab          string // "reading" | "all" | "series" | "want" | "done" | "offline"
	sortIdx      int
	query        string
	activeSeries string
	page         int
	total        int
	books        []BookItem
	seriesList   []SeriesItem
	status       string
	brightPopup  bool
}

func NewShelfView(app *App) *ShelfView {
	return &ShelfView{app: app, tab: "reading"}
}

func (v *ShelfView) Load() {
	if v.tab == "offline" && v.query == "" && v.activeSeries == "" {
		all := v.app.cache.ListOfflineBooks()
		v.total = len(all)
		start := v.page * shelfPerPage
		if start > len(all) {
			start = 0
			v.page = 0
		}
		end := start + shelfPerPage
		if end > len(all) {
			end = len(all)
		}
		v.books = all[start:end]
		v.seriesList = nil
		v.status = ""
		v.Render(true)
		return
	}

	if v.tab == "series" && v.query == "" && v.activeSeries == "" {
		v.status = "正在加载系列..."
		v.Render(false)
		list, err := v.app.api.ListSeries()
		if err != nil {
			if err == ErrUnauthorized {
				v.app.openPair("登录已过期，请重新配对")
				return
			}
			v.status = "加载失败: " + err.Error()
			v.seriesList = nil
			v.Render(false)
			return
		}
		v.total = len(list)
		start := v.page * shelfPerPage
		if start > len(list) {
			start = 0
			v.page = 0
		}
		end := start + shelfPerPage
		if end > len(list) {
			end = len(list)
		}
		v.seriesList = list[start:end]
		v.books = nil
		v.status = ""
		v.Render(true)
		return
	}

	v.status = "正在加载书库..."
	v.Render(false)
	resp, err := v.app.api.ListBooks(v.tab, sortModes[v.sortIdx].id, v.query, v.activeSeries, shelfPerPage, v.page*shelfPerPage)
	if err != nil {
		if err == ErrUnauthorized {
			v.app.openPair("登录已过期，请重新配对")
			return
		}
		// Auto-fallback to offline shelf if network is unreachable
		if offline := v.app.cache.ListOfflineBooks(); len(offline) > 0 && v.tab == "reading" && v.page == 0 {
			v.tab = "offline"
			v.Load()
			return
		}
		v.status = "加载失败: " + err.Error()
		v.books = nil
		v.Render(false)
		return
	}
	v.total = resp.Total
	v.books = resp.Books
	v.seriesList = nil
	if v.query == "" && v.activeSeries == "" && v.tab == "reading" && v.page == 0 && len(v.books) == 0 {
		v.tab = "all"
		if resp2, err2 := v.app.api.ListBooks("all", sortModes[v.sortIdx].id, "", "", shelfPerPage, 0); err2 == nil {
			v.total = resp2.Total
			v.books = resp2.Books
		}
	}
	v.status = ""
	v.Render(true)
}

func (v *ShelfView) getCoverBytes(bookID int64, hasCover bool) []byte {
	if !hasCover || bookID <= 0 {
		return nil
	}
	key := v.app.cache.CoverKey(bookID)
	if data, ok := v.app.cache.GetBytes(key); ok {
		return data
	}
	if v.tab == "offline" {
		return nil
	}
	data, err := v.app.api.GetCover(bookID, 80)
	if err != nil || len(data) == 0 {
		return nil
	}
	v.app.cache.PutBytes(key, data)
	return data
}

func (v *ShelfView) Render(full bool) {
	c := v.app.canvas
	c.Clear(255)

	// Top System Status Bar (32px): Full Date + Clock + Network + Battery Icon & %
	now := time.Now()
	battPct, battChg := GetBattery()
	c.FillRect(Rect{0, 0, c.W, 32}, 252)
	c.HLine(0, 32, c.W, 1, 210)
	dateTimeStr := formatFullDate(now) + "  " + now.Format("15:04")
	c.DrawText(22, 6, dateTimeStr, 17, 50)

	battStr := fmt.Sprintf("%d%%", battPct)
	if battChg {
		battStr = fmt.Sprintf("充电 %d%%", battPct)
	}
	netStr := "远程"
	if !GetWifiEnabled() {
		netStr = "离线"
	} else if strings.Contains(v.app.api.ActiveURL(), "192.168.") || strings.Contains(v.app.api.ActiveURL(), "10.") {
		netStr = "局域网"
	}
	battW := c.Measure(battStr, 17)
	c.DrawText(c.W-22-battW, 6, battStr, 17, 40)
	iconX := c.W - 22 - battW - 36
	c.DrawBatteryIcon(iconX, 9, battPct, battChg)
	netW := c.Measure(netStr+" · ", 16)
	c.DrawText(iconX-netW-4, 7, netStr+" · ", 16, 100)

	// Clean Header (y=33..103)
	c.FillRect(Rect{0, 33, c.W, 70}, 246)
	c.HLine(0, 103, c.W, 2, 35)
	c.DrawText(24, 46, "书库", 32, 0)
	countUnit := "本"
	if v.tab == "series" && v.activeSeries == "" {
		countUnit = "个系列"
	}
	c.DrawText(98, 60, fmt.Sprintf("共 %d %s", v.total, countUnit), 18, 95)

	// 3 clean top-right actions: 搜索 | 背光 | 设置
	c.DrawButton(Rect{c.W - 332, 45, 96, 46}, "搜索", 21, v.query != "")
	c.DrawButton(Rect{c.W - 226, 45, 106, 46}, fmt.Sprintf("背光%d", v.app.brightness), 20, v.brightPopup)
	c.DrawButton(Rect{c.W - 110, 45, 88, 46}, "设置", 21, false)

	// Tabs or Active Search/Series Banner (y=114..160)
	if v.query != "" {
		c.FillRect(Rect{20, 114, c.W - 40, 46}, 240)
		c.StrokeRect(Rect{20, 114, c.W - 40, 46}, 1, 120)
		c.DrawText(36, 125, "搜索: "+v.query, 22, 10)
		c.DrawButton(Rect{c.W - 150, 119, 122, 36}, "清除搜索", 18, false)
	} else if v.activeSeries != "" {
		c.FillRect(Rect{20, 114, c.W - 40, 46}, 240)
		c.StrokeRect(Rect{20, 114, c.W - 40, 46}, 1, 120)
		c.DrawTextEllipsis(36, 125, c.W-200, "系列: "+v.activeSeries, 22, 10)
		c.DrawButton(Rect{c.W - 150, 119, 122, 36}, "返回系列", 18, false)
	} else {
		tabs := []struct {
			id, label string
		}{
			{"reading", "在读"},
			{"all", "全部"},
			{"series", "系列"},
			{"want", "想读"},
			{"done", "已读"},
			{"offline", "离线"},
		}
		tabW := (c.W - 40 - 30) / 6
		for i, t := range tabs {
			r := Rect{20 + i*(tabW+6), 114, tabW, 46}
			c.DrawButton(r, t.label, 20, v.tab == t.id)
		}
	}

	// Sub-bar: Sort & Refresh (y=168..198)
	c.DrawText(24, 171, "排序: "+sortModes[v.sortIdx].label+" ▾", 18, 70)
	c.DrawText(c.W-108, 171, "刷新列表", 18, 70)
	c.HLine(0, 199, c.W, 1, 180)

	// Content rows (7 rows × 104px)
	listTop := 204
	rowH := 104
	if v.status != "" {
		c.DrawTextCenter(Rect{0, 400, c.W, 60}, v.status, 24, 60)
	} else if v.tab == "series" && v.activeSeries == "" && v.query == "" {
		if len(v.seriesList) == 0 {
			c.DrawTextCenter(Rect{0, 400, c.W, 60}, "还没有整理好的系列", 24, 100)
		} else {
			for i, s := range v.seriesList {
				y := listTop + i*rowH
				covRect := Rect{24, y + 11, 58, 82}
				if cov := v.getCoverBytes(s.CoverID, s.Cover != ""); cov != nil {
					c.FillRect(covRect, 248)
					_ = c.DrawImageFit(cov, covRect)
					c.StrokeRect(covRect, 1, 140)
				} else {
					c.FillRect(covRect, 240)
					c.StrokeRect(covRect, 1, 120)
					c.DrawTextCenter(covRect, "系", 22, 90)
				}
				c.DrawTextEllipsis(98, y+16, c.W-180, s.Name, 25, 0)
				author := s.Author
				if author == "" {
					author = "未知作者"
				}
				c.DrawTextEllipsis(98, y+52, c.W-180, fmt.Sprintf("%s  ·  共 %d 卷（已读 %d）", author, s.Count, s.Done), 19, 95)
				c.DrawText(c.W-60, y+34, ">", 24, 90)
				c.HLine(24, y+rowH-1, c.W-48, 1, 215)
			}
		}
	} else if len(v.books) == 0 {
		msg := "这里还没有书"
		if v.tab == "offline" {
			msg = "还没有离线缓存的书（在阅读菜单点「缓存后20章」）"
		}
		c.DrawTextCenter(Rect{20, 400, c.W - 40, 60}, msg, 22, 100)
	} else {
		for i, b := range v.books {
			y := listTop + i*rowH
			covRect := Rect{24, y + 11, 58, 82}
			if cov := v.getCoverBytes(b.ID, b.Cover != ""); cov != nil {
				c.FillRect(covRect, 248)
				_ = c.DrawImageFit(cov, covRect)
				c.StrokeRect(covRect, 1, 140)
			} else {
				c.FillRect(covRect, 242)
				c.StrokeRect(covRect, 1, 120)
				c.FillRect(Rect{covRect.X + 6, covRect.Y, 2, covRect.H}, 170)
				tag := "书"
				if b.Kind == "comic" {
					tag = "漫"
				}
				c.DrawTextCenter(covRect, tag, 22, 90)
			}

			textX := 98
			textMaxW := c.W - textX - 130
			c.DrawTextEllipsis(textX, y+14, textMaxW, b.Title, 25, 0)
			author := b.Author
			if author == "" {
				author = "未知作者"
			}
			c.DrawTextEllipsis(textX, y+48, textMaxW, author, 19, 95)

			fmtTag := strings.ToUpper(strings.Split(b.Formats, ",")[0])
			if fmtTag != "" {
				tagW := c.Measure(fmtTag, 15) + 14
				tagRect := Rect{textX, y + 76, tagW, 20}
				c.StrokeRect(tagRect, 1, 130)
				c.DrawTextCenter(tagRect, fmtTag, 14, 70)
			}

			pctText := "未读"
			if b.ReadState == "done" || b.Percent >= 0.995 {
				pctText = "已读完"
			} else if b.Percent > 0 {
				pctText = fmt.Sprintf("%.0f%%", b.Percent*100)
			}
			pw := c.Measure(pctText, 20)
			c.DrawText(c.W-26-pw, y+24, pctText, 20, 35)

			bar := Rect{c.W - 116, y + 58, 90, 7}
			c.FillRect(bar, 232)
			c.StrokeRect(bar, 1, 120)
			fillW := int(float64(bar.W-2) * b.Percent)
			if fillW > 0 {
				c.FillRect(Rect{bar.X + 1, bar.Y + 1, fillW, bar.H - 2}, 25)
			}

			c.HLine(24, y+rowH-1, c.W-48, 1, 215)
		}
	}

	// Quick Brightness Popup Overlay
	if v.brightPopup {
		pop := Rect{140, 108, c.W - 164, 92}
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

	if v.app.cfg.NightMode {
		c.Invert()
	}
	v.app.screen.Blit(c.Img, full)
}

func (v *ShelfView) Handle(ev TouchEvent) {
	c := v.app.canvas
	totalPages := (v.total + shelfPerPage - 1) / shelfPerPage
	if totalPages < 1 {
		totalPages = 1
	}

	if v.brightPopup && ev.Kind == TouchTap {
		pop := Rect{140, 108, c.W - 164, 92}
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
		if (Rect{c.W - 332, 45, 96, 46}).Contains(ev.X, ev.Y) {
			sv := &SearchView{app: v.app, query: v.query, shelf: v}
			v.app.view = sv
			sv.Render(true)
			return
		}
		if (Rect{c.W - 226, 45, 106, 46}).Contains(ev.X, ev.Y) {
			v.brightPopup = !v.brightPopup
			v.Render(false)
			return
		}
		if (Rect{c.W - 110, 45, 88, 46}).Contains(ev.X, ev.Y) {
			v.app.openSettings()
			return
		}

		// Banner clear or Tabs
		if v.query != "" {
			if (Rect{c.W - 150, 114, 130, 46}).Contains(ev.X, ev.Y) {
				v.query = ""
				v.page = 0
				v.Load()
				return
			}
		} else if v.activeSeries != "" {
			if (Rect{c.W - 150, 114, 130, 46}).Contains(ev.X, ev.Y) {
				v.activeSeries = ""
				v.page = 0
				v.Load()
				return
			}
		} else {
			tabs := []string{"reading", "all", "series", "want", "done", "offline"}
			tabW := (c.W - 40 - 30) / 6
			for i, id := range tabs {
				if (Rect{20 + i*(tabW+6), 114, tabW, 46}).Contains(ev.X, ev.Y) {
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
		if (Rect{16, 164, 220, 38}).Contains(ev.X, ev.Y) {
			v.sortIdx = (v.sortIdx + 1) % len(sortModes)
			v.page = 0
			v.Load()
			return
		}
		if (Rect{c.W - 130, 164, 120, 38}).Contains(ev.X, ev.Y) {
			RefreshBatteryNow()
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

		// List rows
		listTop := 204
		rowH := 104
		if v.tab == "series" && v.activeSeries == "" && v.query == "" {
			for i, s := range v.seriesList {
				if (Rect{0, listTop + i*rowH, c.W, rowH}).Contains(ev.X, ev.Y) {
					v.activeSeries = s.Name
					v.page = 0
					v.Load()
					return
				}
			}
		} else {
			for i, b := range v.books {
				if (Rect{0, listTop + i*rowH, c.W, rowH}).Contains(ev.X, ev.Y) {
					v.app.openBook(b)
					return
				}
			}
		}
	}
}
