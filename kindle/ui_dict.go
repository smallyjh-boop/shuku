package main

import (
	"fmt"
	"strings"
)

// DictView provides English/Chinese dictionary lookup (/api/dict) + AI contextual explanation (/api/dict/explain).
type DictView struct {
	app         *App
	returnView  View
	bookTitle   string
	bookAuthor  string
	contextText string
	query       string
	resultLines []string
	status      string
	showResult  bool
}

func (v *DictView) Render(full bool) {
	c := v.app.canvas
	c.Clear(255)

	// Header
	c.FillRect(Rect{0, 0, c.W, 74}, 244)
	c.HLine(0, 74, c.W, 2, 30)
	c.DrawButton(Rect{20, 14, 118, 46}, "< 返回", 22, false)
	c.DrawText(156, 20, "查字典 / AI 解释", 28, 0)
	if v.showResult {
		c.DrawButton(Rect{c.W - 150, 14, 130, 46}, "查新词", 21, false)
	}

	if v.showResult {
		// Query & Result area
		c.DrawText(28, 92, "查询："+v.query, 24, 0)
		c.HLine(24, 128, c.W-48, 1, 180)
		if v.status != "" {
			c.DrawText(28, 146, v.status, 20, 70)
		}
		y := 180
		for _, line := range v.resultLines {
			if y > c.H-120 {
				break
			}
			c.DrawText(28, y, line, 22, 15)
			y += 34
		}
		// Bottom buttons: AI Explain & Back
		c.HLine(0, c.H-104, c.W, 1, 180)
		hw := (c.W - 64) / 2
		c.DrawButton(Rect{24, c.H - 86, hw, 64}, "AI 结合上下文解释", 22, true)
		c.DrawButton(Rect{40 + hw, c.H - 86, hw, 64}, "重新输入", 22, false)
	} else {
		c.DrawText(28, 96, "输入英文单词或短语（支持词形还原，如 went / running）：", 19, 70)
		box := Rect{28, 136, c.W - 56, 68}
		c.StrokeRect(box, 3, 20)
		if v.query == "" {
			c.DrawTextCenter(box, "点下方字母输入要查的词", 23, 140)
		} else {
			c.DrawText(46, 154, v.query+"_", 30, 0)
		}
		if v.status != "" {
			c.DrawText(28, 214, v.status, 19, 70)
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
		c.DrawButton(Rect{28, actY, 118, 66}, "空格", 21, false)
		c.DrawButton(Rect{156, actY, 118, 66}, "退格", 21, false)
		c.DrawButton(Rect{284, actY, 118, 66}, "清空", 21, false)
		c.DrawButton(Rect{412, actY, 154, 66}, "查字典", 22, len(v.query) > 0)
		c.DrawButton(Rect{576, actY, c.W - 604, 66}, "AI解释", 22, len(v.query) > 0)
	}

	if v.app.cfg.NightMode {
		c.Invert()
	}
	v.app.screen.Blit(c.Img, full)
}

func (v *DictView) runDictLookup() {
	q := strings.TrimSpace(v.query)
	if q == "" {
		return
	}
	v.showResult = true
	v.status = "正在查询词典..."
	v.resultLines = nil
	v.Render(false)

	resp, err := v.app.api.LookupDict(q)
	if err != nil {
		v.status = "查询失败：" + err.Error()
		v.Render(false)
		return
	}
	c := v.app.canvas
	maxW := c.W - 56
	var lines []string
	if len(resp.Words) == 0 {
		lines = append(lines, "本地词典未收录该词，可点击下方「AI 结合上下文解释」。")
	} else {
		for _, w := range resp.Words {
			head := w.Word
			if w.Ph != "" {
				head += "  [" + w.Ph + "]"
			} else if len(w.Pinyin) > 0 {
				head += "  (" + strings.Join(w.Pinyin, " / ") + ")"
			}
			lines = append(lines, c.WrapParagraph(head, 22, maxW, false)...)
			for _, tr := range w.Tr {
				if strings.TrimSpace(tr) != "" {
					lines = append(lines, c.WrapParagraph("· "+tr, 22, maxW, false)...)
				}
			}
			for _, df := range w.Defs {
				s := df.Text
				if df.Pos != "" {
					s = "[" + df.Pos + "] " + s
				}
				lines = append(lines, c.WrapParagraph("· "+s, 22, maxW, false)...)
			}
			lines = append(lines, "")
		}
	}
	v.status = fmt.Sprintf("词典来源：%s", resp.Source)
	if resp.Source == "" {
		v.status = "查询完成"
	}
	v.resultLines = lines
	v.Render(true)
}

func (v *DictView) runAIExplain() {
	q := strings.TrimSpace(v.query)
	if q == "" {
		return
	}
	v.showResult = true
	v.status = "正在请求 AI 结合上下文解释..."
	v.resultLines = nil
	v.Render(false)

	resp, err := v.app.api.ExplainDict(q, v.contextText, v.bookTitle, v.bookAuthor)
	if err != nil {
		v.status = "AI 请求失败：" + err.Error()
		v.Render(false)
		return
	}
	if !resp.OK {
		v.status = resp.Reason
		v.Render(false)
		return
	}
	c := v.app.canvas
	maxW := c.W - 56
	var lines []string
	for _, para := range strings.Split(strings.ReplaceAll(resp.Answer, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(para) == "" {
			continue
		}
		lines = append(lines, c.WrapParagraph(para, 22, maxW, false)...)
	}
	v.status = "AI 解释结果"
	v.resultLines = lines
	v.Render(true)
}

func (v *DictView) Handle(ev TouchEvent) {
	if ev.Kind != TouchTap {
		return
	}
	c := v.app.canvas
	if (Rect{20, 14, 118, 46}).Contains(ev.X, ev.Y) {
		v.app.view = v.returnView
		v.returnView.Render(true)
		return
	}
	if v.showResult {
		if (Rect{c.W - 150, 14, 130, 46}).Contains(ev.X, ev.Y) {
			v.showResult = false
			v.status = ""
			v.Render(true)
			return
		}
		hw := (c.W - 64) / 2
		if (Rect{24, c.H - 86, hw, 64}).Contains(ev.X, ev.Y) {
			v.runAIExplain()
			return
		}
		if (Rect{40 + hw, c.H - 86, hw, 64}).Contains(ev.X, ev.Y) {
			v.showResult = false
			v.status = ""
			v.Render(true)
			return
		}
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
			if (Rect{startX + col*(keyW+gap), y, keyW, keyH}).Contains(ev.X, ev.Y) {
				if len(v.query) < 32 {
					v.query += strings.ToLower(string(ch))
					v.Render(false)
				}
				return
			}
		}
	}
	actY := startY + 4*(keyH+12) + 20
	if (Rect{28, actY, 118, 66}).Contains(ev.X, ev.Y) {
		v.query += " "
		v.Render(false)
		return
	}
	if (Rect{156, actY, 118, 66}).Contains(ev.X, ev.Y) {
		if len(v.query) > 0 {
			v.query = v.query[:len(v.query)-1]
			v.Render(false)
		}
		return
	}
	if (Rect{284, actY, 118, 66}).Contains(ev.X, ev.Y) {
		v.query = ""
		v.Render(false)
		return
	}
	if (Rect{412, actY, 154, 66}).Contains(ev.X, ev.Y) {
		v.runDictLookup()
		return
	}
	if (Rect{576, actY, c.W - 604, 66}).Contains(ev.X, ev.Y) {
		v.runAIExplain()
		return
	}
}
