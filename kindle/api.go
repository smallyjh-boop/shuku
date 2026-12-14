package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type API struct {
	mu        sync.RWMutex
	lanURL    string
	remoteURL string
	activeURL string
	token     string
	device    string
	hc        *http.Client
}

func NewAPI(cfg Config) *API {
	tr := &http.Transport{
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true}, // KPW1 system clock / CA bundle may be outdated
		MaxIdleConns:        4,
		IdleConnTimeout:     60 * time.Second,
		TLSHandshakeTimeout: 8 * time.Second,
	}
	return &API{
		lanURL:    strings.TrimRight(cfg.LanURL, "/"),
		remoteURL: strings.TrimRight(cfg.RemoteURL, "/"),
		token:     cfg.Token,
		device:    cfg.DeviceName,
		hc:        &http.Client{Transport: tr, Timeout: 20 * time.Second},
	}
}

func (a *API) SetToken(t string) {
	a.mu.Lock()
	a.token = t
	a.mu.Unlock()
}

func (a *API) ActiveURL() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.activeURL != "" {
		return a.activeURL
	}
	if a.lanURL != "" {
		return a.lanURL
	}
	return a.remoteURL
}

// Probe tests LAN first (fast timeout), then RemoteURL.
func (a *API) Probe() string {
	candidates := []string{}
	if a.lanURL != "" {
		candidates = append(candidates, a.lanURL)
	}
	if a.remoteURL != "" && a.remoteURL != a.lanURL {
		candidates = append(candidates, a.remoteURL)
	}
	probeClient := &http.Client{
		Transport: a.hc.Transport,
		Timeout:   2500 * time.Millisecond,
	}
	for _, base := range candidates {
		resp, err := probeClient.Get(base + "/api/ping")
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == 200 {
				a.mu.Lock()
				a.activeURL = base
				a.mu.Unlock()
				return base
			}
		}
	}
	return a.ActiveURL()
}

func (a *API) doJSON(method, path string, reqBody, out interface{}) error {
	base := a.ActiveURL()
	if base == "" {
		return errors.New("未配置服务器地址")
	}
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, base+path, bodyReader)
	if err != nil {
		return err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	a.mu.RLock()
	tok := a.token
	a.mu.RUnlock()
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := a.hc.Do(req)
	if err != nil {
		// Re-probe alternate URL once on network failure
		alt := a.Probe()
		if alt != "" && alt != base {
			if reqBody != nil {
				b, _ := json.Marshal(reqBody)
				bodyReader = bytes.NewReader(b)
			}
			req2, _ := http.NewRequest(method, alt+path, bodyReader)
			if reqBody != nil {
				req2.Header.Set("Content-Type", "application/json")
			}
			if tok != "" {
				req2.Header.Set("Authorization", "Bearer "+tok)
			}
			resp, err = a.hc.Do(req2)
		}
		if err != nil {
			return err
		}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == 401 {
		return ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var er struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &er) == nil && er.Error != "" {
			return errors.New(er.Error)
		}
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (a *API) GetBytes(path string) ([]byte, error) {
	base := a.ActiveURL()
	if base == "" {
		return nil, errors.New("未配置服务器地址")
	}
	req, err := http.NewRequest("GET", base+path, nil)
	if err != nil {
		return nil, err
	}
	a.mu.RLock()
	tok := a.token
	a.mu.RUnlock()
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := a.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return nil, ErrUnauthorized
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

var ErrUnauthorized = errors.New("未登录或令牌已失效")

// --- Models matching shuku/server ---

type PairResp struct {
	Token     string `json:"token"`
	LanURL    string `json:"lan_url"`
	RemoteURL string `json:"remote_url"`
	Name      string `json:"name"`
}

func (a *API) ClaimPair(code string) (*PairResp, error) {
	var resp PairResp
	err := a.doJSON("POST", "/api/pair/claim", map[string]string{
		"code":   code,
		"device": a.device,
	}, &resp)
	if err != nil {
		return nil, err
	}
	if resp.Token != "" {
		a.SetToken(resp.Token)
	}
	return &resp, nil
}

type BookItem struct {
	ID        int64   `json:"id"`
	Title     string  `json:"title"`
	Author    string  `json:"author"`
	Kind      string  `json:"kind"` // "book" | "comic"
	Cover     string  `json:"cover"`
	Formats   string  `json:"formats"` // comma-separated
	ReadState string  `json:"read_state"`
	Percent   float64 `json:"percent"`
	UpdatedAt int64   `json:"last_read"`
}

type BooksResp struct {
	Total int        `json:"total"`
	Books []BookItem `json:"items"`
}

func (a *API) ListBooks(tab, sortBy, query, series string, limit, offset int) (*BooksResp, error) {
	q := url.Values{}
	q.Set("limit", fmt.Sprintf("%d", limit))
	q.Set("offset", fmt.Sprintf("%d", offset))
	if sortBy != "" && sortBy != "recent" {
		q.Set("sort", sortBy)
	}
	if series != "" {
		q.Set("series", series)
	} else if strings.TrimSpace(query) != "" {
		q.Set("q", strings.TrimSpace(query))
	} else {
		switch tab {
		case "reading":
			q.Set("reading", "1")
		case "book":
			q.Set("kind", "book")
		case "comic":
			q.Set("kind", "comic")
		case "want":
			q.Set("want", "1")
		case "done":
			q.Set("state", "done")
		}
	}
	var resp BooksResp
	if err := a.doJSON("GET", "/api/books?"+q.Encode(), nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (a *API) GetCover(bookID int64, width int) ([]byte, error) {
	return a.GetBytes(fmt.Sprintf("/api/books/%d/cover?w=%d", bookID, width))
}

type BookFile struct {
	ID     int64  `json:"id"`
	Format string `json:"format"`
	Reader string `json:"reader"`
	Size   int64  `json:"size"`
}

type BookDetail struct {
	ID     int64      `json:"id"`
	Title  string     `json:"title"`
	Author string     `json:"author"`
	Kind   string     `json:"kind"`
	Files  []BookFile `json:"files"`
}

func (a *API) GetBook(id int64) (*BookDetail, error) {
	var resp BookDetail
	if err := a.doJSON("GET", fmt.Sprintf("/api/books/%d", id), nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

type ChapterMeta struct {
	Index int    `json:"i"`
	Title string `json:"title"`
	Chars int    `json:"chars"`
	Start int    `json:"start"`
	Loc   string `json:"loc"`
}

type ResumeInfo struct {
	Index     int     `json:"i"`
	Frac      float64 `json:"frac"`
	Percent   float64 `json:"percent"`
	UpdatedAt int64   `json:"updated_at"`
}

type ChaptersResp struct {
	BookID   int64         `json:"book_id"`
	FileID   int64         `json:"file_id"`
	Format   string        `json:"format"`
	Title    string        `json:"title"`
	Author   string        `json:"author"`
	Total    int           `json:"total"`
	Chapters []ChapterMeta `json:"chapters"`
	Resume   ResumeInfo    `json:"resume"`
}

func (a *API) GetChapters(bookID int64) (*ChaptersResp, error) {
	var resp ChaptersResp
	if err := a.doJSON("GET", fmt.Sprintf("/api/books/%d/chapters", bookID), nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

type ChapterTextResp struct {
	BookID int64  `json:"book_id"`
	FileID int64  `json:"file_id"`
	Index  int    `json:"i"`
	Title  string `json:"title"`
	Text   string `json:"text"`
	Chars  int    `json:"chars"`
	Start  int    `json:"start"`
	Total  int    `json:"total"`
	Loc    string `json:"loc"`
	Count  int    `json:"count"`
}

func (a *API) GetChapterText(bookID int64, index int) (*ChapterTextResp, error) {
	var resp ChapterTextResp
	if err := a.doJSON("GET", fmt.Sprintf("/api/books/%d/chapters/%d", bookID, index), nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

type Progress struct {
	FileID    int64   `json:"file_id"`
	Location  string  `json:"location"`
	Percent   float64 `json:"percent"`
	Device    string  `json:"device"`
	UpdatedAt int64   `json:"updated_at"`
}

func (a *API) GetProgress(bookID int64) (*Progress, error) {
	var resp Progress
	if err := a.doJSON("GET", fmt.Sprintf("/api/books/%d/progress", bookID), nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

type PutProgressResp struct {
	UpdatedAt int64     `json:"updated_at"`
	Conflict  bool      `json:"conflict"`
	Current   *Progress `json:"current"`
}

func (a *API) PutProgress(bookID, fileID int64, location string, percent float64, seconds int, base int64) (*PutProgressResp, error) {
	body := map[string]interface{}{
		"file_id":  fileID,
		"location": location,
		"percent":  percent,
		"device":   a.device,
		"seconds":  seconds,
	}
	if base > 0 {
		body["base"] = base
	}
	var resp PutProgressResp
	if err := a.doJSON("PUT", fmt.Sprintf("/api/books/%d/progress", bookID), body, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

type ComicPagesResp struct {
	Count int `json:"count"`
}

func (a *API) GetComicPages(fileID int64) (*ComicPagesResp, error) {
	var resp ComicPagesResp
	if err := a.doJSON("GET", fmt.Sprintf("/api/files/%d/pages", fileID), nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (a *API) GetComicPageImage(fileID int64, page, width int) ([]byte, error) {
	return a.GetBytes(fmt.Sprintf("/api/files/%d/pages/%d?w=%d", fileID, page, width))
}

type PDFInfoResp struct {
	Pages int `json:"pages"`
}

func (a *API) GetPDFInfo(fileID int64) (*PDFInfoResp, error) {
	var resp PDFInfoResp
	if err := a.doJSON("GET", fmt.Sprintf("/api/files/%d/pdf/info", fileID), nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (a *API) GetPDFPageImage(fileID int64, page1Based, width int) ([]byte, error) {
	return a.GetBytes(fmt.Sprintf("/api/files/%d/pdf/page/%d?w=%d&g=1", fileID, page1Based, width))
}

// --- Series ---

type SeriesItem struct {
	Name    string `json:"name"`
	Count   int    `json:"count"`
	Kind    string `json:"kind"`
	CoverID int64  `json:"cover_id"`
	Cover   string `json:"cover"`
	Done    int    `json:"done"`
	Author  string `json:"author"`
}

func (a *API) ListSeries() ([]SeriesItem, error) {
	var resp []SeriesItem
	if err := a.doJSON("GET", "/api/series", nil, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

type NextInSeriesResp struct {
	Next *BookItem `json:"next"`
}

func (a *API) GetNextInSeries(bookID int64) (*BookItem, error) {
	var resp NextInSeriesResp
	if err := a.doJSON("GET", fmt.Sprintf("/api/books/%d/next", bookID), nil, &resp); err != nil {
		return nil, err
	}
	return resp.Next, nil
}

func (a *API) MarkReadState(bookID int64, state string) error {
	return a.doJSON("PATCH", fmt.Sprintf("/api/books/%d/me", bookID), map[string]interface{}{
		"read_state": state,
	}, nil)
}

// --- Bookmarks ---

type BookmarkItem struct {
	ID        int64  `json:"id"`
	BookID    int64  `json:"book_id"`
	Kind      string `json:"kind"`
	Location  string `json:"location"`
	Label     string `json:"label"`
	Text      string `json:"text"`
	Note      string `json:"note"`
	CreatedAt int64  `json:"created_at"`
}

func (a *API) ListBookmarks(bookID int64) ([]BookmarkItem, error) {
	var resp []BookmarkItem
	if err := a.doJSON("GET", fmt.Sprintf("/api/books/%d/bookmarks", bookID), nil, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (a *API) AddBookmark(bookID int64, location, label, text string) (*BookmarkItem, error) {
	var resp BookmarkItem
	err := a.doJSON("POST", fmt.Sprintf("/api/books/%d/bookmarks", bookID), map[string]string{
		"kind":     "bookmark",
		"location": location,
		"label":    label,
		"text":     text,
	}, &resp)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

func (a *API) DeleteBookmark(bid int64) error {
	return a.doJSON("DELETE", fmt.Sprintf("/api/bookmarks/%d", bid), nil, nil)
}

// --- Translate ---

type TranslateResp struct {
	Translations []string `json:"translations"`
	Engine       string   `json:"engine"`
	To           string   `json:"to"`
}

func (a *API) Translate(texts []string, to string) (*TranslateResp, error) {
	var resp TranslateResp
	err := a.doJSON("POST", "/api/translate", map[string]interface{}{
		"texts": texts,
		"to":    to,
	}, &resp)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

// --- Dictionary & AI Explain & T2S ---

type DictWord struct {
	Word   string   `json:"word"`
	Ph     string   `json:"ph"`
	Pinyin []string `json:"pinyin"`
	Tr     []string `json:"tr"`
	Def    []string `json:"def"`
	Defs   []struct {
		Pos  string `json:"pos"`
		Text string `json:"text"`
	} `json:"defs"`
}

type DictResp struct {
	Query     string     `json:"q"`
	Lang      string     `json:"lang"`
	AI        bool       `json:"ai"`
	Installed bool       `json:"installed"`
	Source    string     `json:"source"`
	Words     []DictWord `json:"words"`
}

func (a *API) LookupDict(q string) (*DictResp, error) {
	var resp DictResp
	if err := a.doJSON("GET", "/api/dict?q="+url.QueryEscape(q), nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

type DictExplainResp struct {
	OK     bool   `json:"ok"`
	Answer string `json:"answer"`
	Reason string `json:"reason"`
}

func (a *API) ExplainDict(text, contextText, title, author string) (*DictExplainResp, error) {
	var resp DictExplainResp
	err := a.doJSON("POST", "/api/dict/explain", map[string]string{
		"text":    text,
		"context": contextText,
		"title":   title,
		"author":  author,
	}, &resp)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

type T2SResp struct {
	T string `json:"t"`
	S string `json:"s"`
}

func (a *API) GetT2S() (map[rune]rune, error) {
	var resp T2SResp
	if err := a.doJSON("GET", "/api/dict/t2s", nil, &resp); err != nil {
		return nil, err
	}
	tr, sr := []rune(resp.T), []rune(resp.S)
	m := make(map[rune]rune, len(tr))
	for i := 0; i < len(tr) && i < len(sr); i++ {
		m[tr[i]] = sr[i]
	}
	return m, nil
}

// --- Reading Stats ---

type StatsResp struct {
	Today        int `json:"today"`
	Week         int `json:"week"`
	Month        int `json:"month"`
	Year         int `json:"year"`
	Total        int `json:"total"`
	BooksRead    int `json:"books_read"`
	FinishedYear int `json:"finished_year"`
	Streak       int `json:"streak"`
}

func (a *API) GetStats() (*StatsResp, error) {
	var resp StatsResp
	if err := a.doJSON("GET", "/api/stats", nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}
