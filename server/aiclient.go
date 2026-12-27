package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// 所有 AI 请求（识别书名、AI 助手、AI 解释、AI 翻译）都从这里走，要能用各种“中转站”（one-api、new-api 之类）：
// 地址少写 /v1、多写了 /chat/completions 都认；先按 OpenAI 的 chat/completions 问，中转站没有这个接口时
// 换 Claude 的 messages、OpenAI 的 responses；不管回的是整段还是一行一行的流都能读；
// 不收 temperature 或只肯用流式的，按它的要求再问一次。试出来的问法记在内存里，下次直接用。

const (
	aiKindChat      = "chat/completions"
	aiKindMessages  = "messages"
	aiKindResponses = "responses"
)

type aiRoute struct {
	base, kind string
	noTemp     bool // 不收 temperature
	stream     bool // 只肯用流式回
}

var (
	aiRoutesMu sync.Mutex
	aiRoutes   = map[string]aiRoute{} // 地址+模型 → 上次成功的问法
	verTail    = regexp.MustCompile(`/v\d+[a-z0-9]*$`)
)

// 填的地址整理成可能的接口根地址（按顺序试）和用户写明的接口格式
func aiBases(raw string) (bases []string, kind string) {
	s := strings.TrimRight(strings.TrimSpace(raw), "/")
	if s == "" {
		return nil, ""
	}
	if !strings.Contains(s, "://") {
		host := s
		if i := strings.IndexByte(host, '/'); i >= 0 {
			host = host[:i]
		}
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		// 只写了域名的按 https；IP、NAS 上的容器名（ollama:11434）按 http
		if strings.Contains(host, ".") && net.ParseIP(host) == nil {
			s = "https://" + s
		} else {
			s = "http://" + s
		}
	}
	for _, k := range []string{aiKindChat, aiKindMessages, aiKindResponses, "models"} {
		if strings.HasSuffix(s, "/"+k) {
			s = strings.TrimSuffix(s, "/"+k)
			if k != "models" {
				kind = k
			}
			break
		}
	}
	s = strings.TrimRight(s, "/")
	path := ""
	if u, err := url.Parse(s); err == nil {
		path = strings.TrimRight(u.Path, "/")
	}
	switch {
	case verTail.MatchString(path):
		return []string{s}, kind
	case path == "" && kind == "":
		return []string{s + "/v1", s}, kind
	}
	return []string{s, s + "/v1"}, kind
}

// 两个地址是不是同一家（换了一家就不能把原来的 Key 发过去）
func sameAIHost(a, b string) bool {
	x, _ := aiBases(a)
	y, _ := aiBases(b)
	if len(x) == 0 || len(y) == 0 {
		return len(x) == len(y)
	}
	u, e1 := url.Parse(x[0])
	v, e2 := url.Parse(y[0])
	return e1 == nil && e2 == nil && strings.EqualFold(u.Host, v.Host)
}

// 网页传回来的 Key 是打码的（没有重新填）：地址还是原来那家才用存着的 Key
func fillAIKey(a *AIConfig, old AIConfig) error {
	if a.APIKey != "" && !strings.Contains(a.APIKey, "•") {
		return nil
	}
	if a.APIKey == "" || old.APIKey == "" {
		a.APIKey = ""
		return nil
	}
	if a.BaseURL != "" && !sameAIHost(a.BaseURL, old.BaseURL) {
		return errors.New("换了接口地址，请重新填写这一家的 API Key（原来的 Key 不会发给新地址）")
	}
	a.APIKey = old.APIKey
	return nil
}

// 这个地址没有这种接口：换一种问法接着试
type aiNoRoute struct{ msg string }

func (e aiNoRoute) Error() string { return e.msg }

// AI 回了错误
type aiHTTPError struct {
	code int
	msg  string
}

func (e aiHTTPError) Error() string {
	hint := map[int]string{401: "API Key 不对或者过期了", 402: "余额不足", 403: "这个 Key 没有权限，或者中转站拦住了", 429: "请求太多或者额度用完了", 503: "中转站现在没有这个模型的可用渠道", 524: "中转站等模型超时了", 504: "中转站等模型超时了"}[e.code]
	if hint != "" {
		return fmt.Sprintf("AI 返回 %d（%s）：%s", e.code, hint, e.msg)
	}
	return fmt.Sprintf("AI 返回 %d：%s", e.code, e.msg)
}

// 被转到别的网站时不带 Key（Authorization 标准库自己会去掉）
var aiHTTP = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) > 5 {
		return errors.New("转来转去，接口地址不正确")
	}
	if req.URL.Host != via[0].URL.Host {
		req.Header.Del("x-api-key")
	}
	return nil
}}

func aiSend(ctx context.Context, method, u, key string, body any) (int, http.Header, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, nil, nil, errors.New("接口地址不正确")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Shuku/"+version) // 有的中转站拦 Go 默认的名字
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
		if strings.HasSuffix(u, "/"+aiKindMessages) {
			req.Header.Set("x-api-key", key)
		}
	}
	if strings.HasSuffix(u, "/"+aiKindMessages) {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	resp, err := aiHTTP.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("AI 请求失败：%s", simplifyNetErr(err))
	}
	defer resp.Body.Close()
	rb, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return 0, nil, nil, fmt.Errorf("AI 的回答没收完：%s", simplifyNetErr(err))
	}
	return resp.StatusCode, resp.Header, rb, nil
}

func looksHTML(h http.Header, b []byte) bool {
	t := bytes.TrimSpace(b)
	return strings.Contains(h.Get("Content-Type"), "text/html") || bytes.HasPrefix(t, []byte("<!")) || bytes.HasPrefix(t, []byte("<html"))
}

// 错误说明：{"error":{"message"}}、{"error":"…"}、{"message":"…"}、{"detail":"…"}
func aiErrText(b []byte) string {
	var m map[string]any
	if json.Unmarshal(b, &m) == nil {
		if e, ok := m["error"].(map[string]any); ok {
			if s, _ := e["message"].(string); s != "" {
				return truncate(s, 200)
			}
		}
		for _, k := range []string{"error", "message", "msg", "detail"} {
			if s, _ := m[k].(string); s != "" {
				return truncate(s, 200)
			}
		}
	}
	return truncate(strings.TrimSpace(string(b)), 200)
}

// content 可能是字符串，也可能是 [{"type":"text","text":"…"}]
func aiText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var b strings.Builder
		for _, it := range x {
			if m, ok := it.(map[string]any); ok {
				if t, _ := m["type"].(string); t == "" || t == "text" || t == "output_text" {
					s, _ := m["text"].(string)
					b.WriteString(s)
				}
			}
		}
		return b.String()
	}
	return ""
}

func aiObj(v any) map[string]any { m, _ := v.(map[string]any); return m }

// 一整段的回答。ok=false 表示不是认识的格式
func aiParseWhole(m map[string]any) (string, bool) {
	if cs, ok := m["choices"].([]any); ok && len(cs) > 0 {
		c := aiObj(cs[0])
		if msg := aiObj(c["message"]); msg != nil {
			return aiText(msg["content"]), true
		}
		if s, ok := c["text"].(string); ok {
			return s, true
		}
		return "", false
	}
	if c, ok := m["content"].([]any); ok { // messages
		return aiText(c), true
	}
	if out, ok := m["output"].([]any); ok { // responses
		var b strings.Builder
		for _, it := range out {
			if o := aiObj(it); o["type"] == "message" {
				b.WriteString(aiText(o["content"]))
			}
		}
		return b.String(), true
	}
	return "", false
}

// 流式的回答（data: {…} 一行一行的），三种接口都认
func aiParseStream(b []byte) (string, bool, error) {
	var out strings.Builder
	known := false
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		line, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "data:")
		if !ok {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &m) != nil {
			continue // [DONE]、心跳
		}
		if m["error"] != nil {
			return "", true, errors.New("AI 出错：" + aiErrText([]byte(line)))
		}
		if cs, ok := m["choices"].([]any); ok {
			known = true
			if len(cs) > 0 {
				c := aiObj(cs[0])
				if d := aiObj(c["delta"]); d != nil {
					out.WriteString(aiText(d["content"]))
				} else if msg := aiObj(c["message"]); msg != nil {
					out.WriteString(aiText(msg["content"]))
				}
			}
			continue
		}
		switch m["type"] {
		case "message_start", "response.created":
			known = true
		case "content_block_delta":
			known = true
			if d := aiObj(m["delta"]); d["type"] == "text_delta" {
				s, _ := d["text"].(string)
				out.WriteString(s)
			}
		case "response.output_text.delta":
			known = true
			s, _ := m["delta"].(string)
			out.WriteString(s)
		}
	}
	return out.String(), known, nil
}

func aiAsk(ctx context.Context, c AIConfig, rt aiRoute, system, user string, temperature float64) (string, error) {
	body := map[string]any{"model": c.Model}
	if !rt.noTemp {
		body["temperature"] = temperature
	}
	if rt.stream {
		body["stream"] = true
	}
	msg := func(role, s string) map[string]string { return map[string]string{"role": role, "content": s} }
	switch rt.kind {
	case aiKindMessages:
		body["system"], body["max_tokens"] = system, 8192
		body["messages"] = []map[string]string{msg("user", user)}
	case aiKindResponses:
		body["instructions"], body["store"] = system, false
		body["input"] = []map[string]string{msg("user", user)}
	default:
		body["messages"] = []map[string]string{msg("system", system), msg("user", user)}
	}
	code, hdr, rb, err := aiSend(ctx, "POST", rt.base+"/"+rt.kind, c.APIKey, body)
	if err != nil {
		return "", err
	}
	text := aiErrText(rb)
	low := strings.ToLower(text)
	if looksHTML(hdr, rb) {
		if code == 200 || code == 404 || code == 405 {
			return "", aiNoRoute{"这个地址回的是网页，不是 AI 接口。请检查接口地址，一般是“https://中转站域名/v1”"}
		}
		return "", aiHTTPError{code, "对方回了一个网页（可能是中转站的防护页，或者中转站出错了）"}
	}
	if code == 404 || code == 405 {
		// 模型不存在也常常回 404，这种换问法没有用
		if strings.Contains(low, "model") && !strings.Contains(low, "url") {
			return "", aiHTTPError{code, text}
		}
		return "", aiNoRoute{fmt.Sprintf("AI 返回 %d：%s", code, text)}
	}
	if code < 200 || code > 299 {
		return "", aiHTTPError{code, text}
	}
	var m map[string]any
	var out string
	if json.Unmarshal(rb, &m) == nil {
		if m["error"] != nil {
			return "", aiHTTPError{code, text} // 有的中转站出错也回 200
		}
		s, ok := aiParseWhole(m)
		if !ok {
			return "", aiNoRoute{"AI 返回格式不正确：" + truncate(string(rb), 120)}
		}
		out = s
	} else {
		s, ok, err := aiParseStream(rb)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", aiNoRoute{"AI 返回格式不正确：" + truncate(strings.TrimSpace(string(rb)), 120)}
		}
		out = s
	}
	// 推理模型会带 <think>…</think>
	out = strings.TrimSpace(thinkRe.ReplaceAllString(out, ""))
	if out == "" {
		return "", errors.New("AI 回了空的内容，请换一个模型试试")
	}
	return out, nil
}

// 同一个接口：不收 temperature、只肯用流式的，照它说的改了再问
func aiAskAdapt(ctx context.Context, c AIConfig, rt *aiRoute, system, user string, temperature float64) (string, error) {
	for {
		out, err := aiAsk(ctx, c, *rt, system, user, temperature)
		var he aiHTTPError
		if err == nil || !errors.As(err, &he) || (he.code != 400 && he.code != 422) {
			return out, err
		}
		low := strings.ToLower(he.msg)
		switch {
		case !rt.noTemp && strings.Contains(low, "temperature"):
			rt.noTemp = true
		case !rt.stream && strings.Contains(low, "stream"):
			rt.stream = true
		default:
			return "", err
		}
	}
}

func aiCall(ctx context.Context, c AIConfig, system, user string, temperature float64) (string, error) {
	if !c.Enabled || c.BaseURL == "" || c.Model == "" {
		return "", errors.New("AI 未配置")
	}
	id := c.BaseURL + "\n" + c.Model
	aiRoutesMu.Lock()
	last, ok := aiRoutes[id]
	aiRoutesMu.Unlock()
	var tries []aiRoute
	if ok {
		tries = append(tries, last)
	}
	bases, kind := aiBases(c.BaseURL)
	kinds := []string{aiKindChat, aiKindMessages, aiKindResponses}
	if kind != "" {
		kinds = []string{kind}
	}
	for _, k := range kinds {
		for _, b := range bases {
			if !ok || last.base != b || last.kind != k {
				tries = append(tries, aiRoute{base: b, kind: k})
			}
		}
	}
	var first error
	for _, rt := range tries {
		out, err := aiAskAdapt(ctx, c, &rt, system, user, temperature)
		if err == nil {
			aiRoutesMu.Lock()
			aiRoutes[id] = rt
			aiRoutesMu.Unlock()
			return out, nil
		}
		var no aiNoRoute
		if !errors.As(err, &no) {
			return "", err
		}
		if first == nil {
			first = err
		}
	}
	return "", first
}

// 这个地址有哪些模型（设置页“获取模型”）
func aiModels(ctx context.Context, c AIConfig) ([]string, error) {
	bases, _ := aiBases(c.BaseURL)
	if len(bases) == 0 {
		return nil, errors.New("请先填接口地址")
	}
	var last error
	for _, b := range bases {
		code, hdr, rb, err := aiSend(ctx, "GET", b+"/models", c.APIKey, nil)
		if err != nil {
			return nil, err
		}
		if looksHTML(hdr, rb) || code == 404 || code == 405 {
			last = errors.New("这个地址查不到模型列表，请照中转站的说明手动填模型名")
			continue
		}
		if code != 200 {
			return nil, aiHTTPError{code, aiErrText(rb)}
		}
		var r struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		json.Unmarshal(rb, &r)
		seen := map[string]bool{}
		out := []string{}
		for _, m := range r.Data {
			if m.ID != "" && !seen[m.ID] {
				seen[m.ID] = true
				out = append(out, m.ID)
			}
		}
		if len(out) == 0 {
			last = errors.New("模型列表是空的，请照中转站的说明手动填模型名")
			continue
		}
		sort.Strings(out)
		return out, nil
	}
	return nil, last
}

// POST /api/ai/models {base_url, api_key}
func handleAIModels(w http.ResponseWriter, r *http.Request) {
	var a AIConfig
	readJSON(r, &a)
	if err := fillAIKey(&a, aiConfig()); err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	list, err := aiModels(ctx, a)
	if err != nil {
		errJSON(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"models": list})
}
