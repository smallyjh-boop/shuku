package main

import "strings"

// SearchView lets users search by pinyin initials (e.g. "st" -> 三体) or English words.
type SearchView struct {
	app   *App
	query string
	shelf *ShelfView
}

var searchRows = []string{
	"1234567890",
	"QWERTYUIOP",
	"ASDFGHJKL",
	"ZXCVBNM",
}

func (v *SearchView) Render(full bool) {
	c := v.app.canvas
	c.Clear(255)

	c.FillRect(Rect{0, 0, c.W, 74}, 244)
	c.HLine(0, 74, c.W, 2, 30)
	c.DrawButton(Rect{20, 14, 118, 46}, "< 返回", 22, false)
	c.DrawText(156, 20, "搜索书库", 30, 0)

	c.DrawText(28, 102, "支持拼音首字母或全拼（例如输入 st 搜索《三体》）：", 20, 70)

	box := Rect{28, 144, c.W - 56, 72}
	c.StrokeRect(box, 3, 20)
	if v.query == "" {
		c.DrawTextCenter(box, "点下方字母输入关键词", 24, 140)
	} else {
		c.DrawText(46, 162, v.query+"_", 32, 0)
	}

	// Keyboard
	startY := 256
	keyH := 78
	gap := 8
	for rowIdx, row := range searchRows {
		n := len(row)
		maxCols := 10
		keyW := (c.W - 36 - gap*(maxCols-1)) / maxCols
		rowW := n*keyW + (n-1)*gap
		startX := (c.W - rowW) / 2
		y := startY + rowIdx*(keyH+12)
		for col, ch := range row {
			r := Rect{startX + col*(keyW+gap), y, keyW, keyH}
			c.DrawButton(r, string(ch), 26, false)
		}
	}

	actY := startY + 4*(keyH+12) + 20
	c.DrawButton(Rect{28, actY, 130, 68}, "空格", 22, false)
	c.DrawButton(Rect{170, actY, 130, 68}, "退格", 22, false)
	c.DrawButton(Rect{312, actY, 130, 68}, "清空", 22, false)
	c.DrawButton(Rect{454, actY, c.W - 482, 68}, "立即搜索", 24, len(v.query) > 0)

	v.app.screen.Blit(c.Img, full)
}

func (v *SearchView) Handle(ev TouchEvent) {
	if ev.Kind != TouchTap {
		return
	}
	c := v.app.canvas
	if (Rect{20, 14, 118, 46}).Contains(ev.X, ev.Y) {
		v.app.view = v.shelf
		v.shelf.Render(true)
		return
	}
	startY := 256
	keyH := 78
	gap := 8
	for rowIdx, row := range searchRows {
		n := len(row)
		maxCols := 10
		keyW := (c.W - 36 - gap*(maxCols-1)) / maxCols
		rowW := n*keyW + (n-1)*gap
		startX := (c.W - rowW) / 2
		y := startY + rowIdx*(keyH+12)
		for col, ch := range row {
			r := Rect{startX + col*(keyW+gap), y, keyW, keyH}
			if r.Contains(ev.X, ev.Y) {
				if len(v.query) < 24 {
					v.query += strings.ToLower(string(ch))
					v.Render(false)
				}
				return
			}
		}
	}
	actY := startY + 4*(keyH+12) + 20
	if (Rect{28, actY, 130, 68}).Contains(ev.X, ev.Y) {
		v.query += " "
		v.Render(false)
		return
	}
	if (Rect{170, actY, 130, 68}).Contains(ev.X, ev.Y) {
		if len(v.query) > 0 {
			v.query = v.query[:len(v.query)-1]
			v.Render(false)
		}
		return
	}
	if (Rect{312, actY, 130, 68}).Contains(ev.X, ev.Y) {
		v.query = ""
		v.Render(false)
		return
	}
	if (Rect{454, actY, c.W - 482, 68}).Contains(ev.X, ev.Y) {
		v.shelf.query = strings.TrimSpace(v.query)
		v.shelf.page = 0
		v.app.view = v.shelf
		v.shelf.Load()
		return
	}
}
