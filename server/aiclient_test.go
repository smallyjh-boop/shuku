package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAIBases(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.x.com":                     "[https://api.x.com/v1 https://api.x.com]",
		"api.x.com/":                            "[https://api.x.com/v1 https://api.x.com]",
		"https://api.x.com/v1/chat/completions": "[https://api.x.com/v1]chat/completions",
		"https://api.x.com/v1/messages":         "[https://api.x.com/v1]messages",
		"https://x.com/api/paas/v4":             "[https://x.com/api/paas/v4]",
		"https://x.com/openai":                  "[https://x.com/openai https://x.com/openai/v1]",
		"192.168.1.5:3000":                      "[http://192.168.1.5:3000/v1 http://192.168.1.5:3000]",
		"ollama:11434/v1":                       "[http://ollama:11434/v1]",
	} {
		b, k := aiBases(in)
		if got := fmt.Sprint(b) + k; got != want {
			t.Errorf("%s：%s，应该是 %s", in, got, want)
		}
	}
}

// 各种脾气的中转站
func TestAIRelays(t *testing.T) {
	sse := func(w http.ResponseWriter, lines ...string) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, l := range lines {
			io.WriteString(w, "data: "+l+"\n\n")
		}
	}
	html := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<!doctype html><title>new-api</title>")
	}
	cases := []struct {
		name, path, want, err string
		h                     func(w http.ResponseWriter, path string, m map[string]any)
	}{
		{"没写v1，根地址回网页", "", "好", "", func(w http.ResponseWriter, p string, m map[string]any) {
			if p != "/v1/chat/completions" {
				html(w)
				return
			}
			io.WriteString(w, `{"choices":[{"message":{"content":"好"}}]}`)
		}},
		{"没要流式也回流式", "/v1", "你好", "", func(w http.ResponseWriter, p string, m map[string]any) {
			sse(w, `{"choices":[{"delta":{"role":"assistant"}}]}`, `{"choices":[{"delta":{"content":"你"}}]}`, `{"choices":[{"delta":{"content":"好"}}]}`, `{"choices":[],"usage":{}}`, `[DONE]`)
		}},
		{"只肯流式、不收温度", "/v1", "行", "", func(w http.ResponseWriter, p string, m map[string]any) {
			if m["temperature"] != nil {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"message":"Unsupported value: 'temperature' does not support 0.3"}}`)
			} else if m["stream"] != true {
				w.WriteHeader(400)
				io.WriteString(w, `{"detail":"Stream must be set to true"}`)
			} else {
				sse(w, `{"choices":[{"delta":{"content":"行"}}]}`)
			}
		}},
		{"内容是数组", "/v1", "甲乙", "", func(w http.ResponseWriter, p string, m map[string]any) {
			io.WriteString(w, `{"choices":[{"message":{"content":[{"type":"text","text":"甲"},{"type":"text","text":"乙"}]}}]}`)
		}},
		{"只有Claude接口", "", "克", "", func(w http.ResponseWriter, p string, m map[string]any) {
			if p != "/v1/messages" || m["max_tokens"] == nil || m["system"] != "系统" {
				w.WriteHeader(404)
				io.WriteString(w, `{"error":{"message":"Invalid URL (POST /v1/chat/completions)"}}`)
				return
			}
			io.WriteString(w, `{"content":[{"type":"thinking","thinking":"想"},{"type":"text","text":"克"}]}`)
		}},
		{"只有responses接口", "", "应", "", func(w http.ResponseWriter, p string, m map[string]any) {
			if p != "/v1/responses" {
				w.WriteHeader(404)
				return
			}
			sse(w, `{"type":"response.created"}`, `{"type":"response.output_text.delta","delta":"应"}`)
		}},
		{"Key不对", "/v1", "", "API Key 不对", func(w http.ResponseWriter, p string, m map[string]any) {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"message":"无效的令牌"}}`)
		}},
		{"模型不存在", "/v1", "", "model_not", func(w http.ResponseWriter, p string, m map[string]any) {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":{"message":"model_not_found: x"}}`)
		}},
		{"出错也回200", "/v1", "", "余额", func(w http.ResponseWriter, p string, m map[string]any) {
			io.WriteString(w, `{"error":{"message":"余额不足"}}`)
		}},
		{"全是网页", "/v1", "", "回的是网页", func(w http.ResponseWriter, p string, m map[string]any) { html(w) }},
	}
	for _, c := range cases {
		n := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n++
			if r.Header.Get("Authorization") != "Bearer k" {
				t.Error(c.name, "没带 Key")
			}
			var m map[string]any
			json.NewDecoder(r.Body).Decode(&m)
			c.h(w, r.URL.Path, m)
		}))
		cfg := AIConfig{Enabled: true, BaseURL: srv.URL + c.path, APIKey: "k", Model: "x"}
		got, err := aiCall(context.Background(), cfg, "系统", "问", 0.3)
		if got != c.want || (c.err == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s：%q %v", c.name, got, err)
		}
		if err == nil { // 第二次直接用试出来的问法
			n = 0
			if got, err = aiCall(context.Background(), cfg, "系统", "问", 0.3); got != c.want || n != 1 {
				t.Errorf("%s 第二次：%q %v，问了 %d 次", c.name, got, err, n)
			}
		}
		srv.Close()
	}
}

func TestAIModelsAndKey(t *testing.T) {
	setupDB(t)
	var keys []string
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Authorization"))
		if r.URL.Path != "/v1/models" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, `{"data":[{"id":"b"},{"id":"a"},{"id":"a"}]}`)
	}))
	defer relay.Close()
	setSetting("ai", toJSON(AIConfig{Enabled: true, BaseURL: relay.URL, APIKey: "sk-old-key-123456", Model: "a"}))
	tok := tokenFor(addTestUser(t, "管理员", "secret1", "admin"))
	srv := httptest.NewServer(routes())
	defer srv.Close()
	code, m, raw := call(t, srv, tok, "POST", "/api/ai/models", map[string]any{"base_url": relay.URL, "api_key": "sk-••••••••3456"})
	if code != 200 || fmt.Sprint(m["models"]) != "[a b]" || keys[0] != "Bearer sk-old-key-123456" {
		t.Error(code, string(raw), keys)
	}
	// 换了一家又没重填 Key：旧 Key 不能发过去，也不能存
	keys = nil
	other := map[string]any{"enabled": true, "base_url": "https://other.example/v1", "api_key": "sk-••••••••3456", "model": "x"}
	for _, p := range []string{"/api/ai/models", "/api/ai/test"} {
		if code, _, raw := call(t, srv, tok, "POST", p, other); code != 400 || !strings.Contains(string(raw), "重新填写") {
			t.Error(p, code, string(raw))
		}
	}
	if code, _, _ := call(t, srv, tok, "PUT", "/api/settings", map[string]any{"ai": other}); code != 400 {
		t.Error("保存应该拦下", code)
	}
	if c := aiConfig(); c.BaseURL != relay.URL || c.APIKey != "sk-old-key-123456" {
		t.Error("设置被改了", c.BaseURL)
	}
	if len(keys) != 0 {
		t.Error("Key 发出去了")
	}
}
