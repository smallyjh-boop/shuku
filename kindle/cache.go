package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type DiskCache struct {
	dir      string
	maxBytes int64
}

func NewDiskCache(dir string, maxMB int) *DiskCache {
	_ = os.MkdirAll(dir, 0o755)
	return &DiskCache{dir: dir, maxBytes: int64(maxMB) << 20}
}

func (c *DiskCache) path(key string) string {
	return filepath.Join(c.dir, key)
}

func (c *DiskCache) GetBytes(key string) ([]byte, bool) {
	p := c.path(key)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	now := time.Now()
	_ = os.Chtimes(p, now, now)
	return b, true
}

func (c *DiskCache) PutBytes(key string, data []byte) {
	p := c.path(key)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, data, 0o644)
	c.trim()
}

func (c *DiskCache) GetJSON(key string, out interface{}) bool {
	b, ok := c.GetBytes(key)
	if !ok {
		return false
	}
	return json.Unmarshal(b, out) == nil
}

func (c *DiskCache) PutJSON(key string, v interface{}) {
	b, err := json.Marshal(v)
	if err == nil {
		c.PutBytes(key, b)
	}
}

func (c *DiskCache) ChapterKey(bookID int64, index int) string {
	return filepath.Join(fmt.Sprintf("book_%d", bookID), fmt.Sprintf("ch_%d.json", index))
}

func (c *DiskCache) ChaptersMetaKey(bookID int64) string {
	return filepath.Join(fmt.Sprintf("book_%d", bookID), "chapters.json")
}

func (c *DiskCache) ImagePageKey(kind string, fileID int64, page int) string {
	return filepath.Join(fmt.Sprintf("%s_%d", kind, fileID), fmt.Sprintf("p_%d.img", page))
}

func (c *DiskCache) CoverKey(bookID int64) string {
	return filepath.Join("covers", fmt.Sprintf("c_%d.jpg", bookID))
}

func (c *DiskCache) ClearAll() {
	entries, _ := os.ReadDir(c.dir)
	for _, e := range entries {
		_ = os.RemoveAll(filepath.Join(c.dir, e.Name()))
	}
}

func (c *DiskCache) trim() {
	type entry struct {
		path string
		size int64
		mod  time.Time
	}
	var all []entry
	var total int64
	_ = filepath.Walk(c.dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			all = append(all, entry{path: p, size: info.Size(), mod: info.ModTime()})
			total += info.Size()
		}
		return nil
	})
	if total <= c.maxBytes {
		return
	}
	sort.Slice(all, func(i, j int) bool { return all[i].mod.Before(all[j].mod) })
	for _, e := range all {
		if total <= c.maxBytes*8/10 {
			break
		}
		if os.Remove(e.path) == nil {
			total -= e.size
		}
	}
}
