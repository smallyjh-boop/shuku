package main

import (
	"flag"
	"fmt"
	"image/png"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

type View interface {
	Render(full bool)
	Handle(ev TouchEvent)
}

type App struct {
	cfgPath     string
	cfg         Config
	api         *API
	cache       *DiskCache
	screen      *Screen
	canvas      *Canvas
	touch       *TouchReader
	view        View
	brightness  int
	savedBright int
	sleeping    bool
	powerMenu   bool
	t2sMap      map[rune]rune
	quit        bool
}

func (a *App) ensureT2S() map[rune]rune {
	if a.t2sMap != nil {
		return a.t2sMap
	}
	if m, err := a.api.GetT2S(); err == nil {
		a.t2sMap = m
		return m
	}
	return nil
}

func (a *App) cycleFont() string {
	fonts := ListAvailableFonts()
	if len(fonts) <= 1 {
		return "系统默认"
	}
	cur := 0
	for i, f := range fonts {
		if f.Path == a.cfg.FontPath {
			cur = i
			break
		}
	}
	next := fonts[(cur+1)%len(fonts)]
	if err := a.canvas.ReloadFont(next.Path); err == nil {
		a.cfg.FontPath = next.Path
		_ = saveConfig(a.cfgPath, a.cfg)
		return next.Name
	}
	return "切换失败"
}

func (a *App) adjustBrightness(delta int) {
	a.brightness = SetBrightness(a.brightness + delta)
	a.cfg.Brightness = a.brightness
	_ = saveConfig(a.cfgPath, a.cfg)
}

func (a *App) openPair(msg string) {
	pv := &PairView{app: a, status: msg}
	a.view = pv
	pv.Render(true)
}

func (a *App) openShelf() {
	sv := NewShelfView(a)
	a.view = sv
	sv.Load()
}

func (a *App) openSettings() {
	sv := &SettingsView{app: a}
	a.view = sv
	sv.Render(true)
}

func (a *App) openBook(b BookItem) {
	// Comics use ImageReaderView directly
	if b.Kind == "comic" {
		detail, err := a.api.GetBook(b.ID)
		if err == nil && len(detail.Files) > 0 {
			iv := NewImageReaderView(a, b, detail.Files[0].ID, false)
			if err := iv.Open(); err == nil {
				a.view = iv
				return
			}
		}
	}
	// Pure PDFs prefer server-rendered 16-level grayscale pages
	fmts := strings.ToLower(b.Formats)
	if fmts == "pdf" || fmts == "djvu" {
		detail, err := a.api.GetBook(b.ID)
		if err == nil && len(detail.Files) > 0 {
			iv := NewImageReaderView(a, b, detail.Files[0].ID, true)
			if err := iv.Open(); err == nil {
				a.view = iv
				return
			}
		}
	}
	// Default: text reader (EPUB, TXT, MOBI, AZW3, FB2, DOCX, or fallback PDF)
	rv := NewTextReaderView(a, b)
	if err := rv.Open(); err != nil {
		// Fallback: if text extraction failed (e.g. scanned PDF), try PDF image reader
		if detail, derr := a.api.GetBook(b.ID); derr == nil && len(detail.Files) > 0 {
			iv := NewImageReaderView(a, b, detail.Files[0].ID, true)
			if ierr := iv.Open(); ierr == nil {
				a.view = iv
				return
			}
		}
		if sv, ok := a.view.(*ShelfView); ok {
			sv.status = "无法打开: " + err.Error()
			sv.Render(false)
		}
		return
	}
	a.view = rv
}

func main() {
	defaultDir := "/mnt/us/shuku"
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		if _, err := os.Stat(filepath.Join(d, "config.json")); err == nil {
			defaultDir = d
		}
	}
	cfgPath := flag.String("config", filepath.Join(defaultDir, "config.json"), "path to config.json")
	preview := flag.String("preview", "", "render a sample screen to PNG path and exit (desktop debug)")
	flag.Parse()

	cfg := loadConfig(*cfgPath)
	log.Printf("starting shuku-kindle config=%s lan=%s", *cfgPath, cfg.LanURL)
	screen, err := OpenScreen(cfg.FullRefreshEvery)
	if err != nil {
		log.Fatalf("初始化屏幕失败: %v", err)
	}
	defer screen.Close()
	log.Printf("screen opened %dx%d", screen.Width, screen.Height)

	canvas, err := NewCanvas(screen.Width, screen.Height, cfg.FontPath)
	if err != nil {
		log.Fatalf("初始化字体失败: %v", err)
	}
	log.Printf("font loaded OK")

	curBright := GetBrightness()
	if cfg.Brightness >= 0 {
		curBright = SetBrightness(cfg.Brightness)
	}
	app := &App{
		cfgPath:    *cfgPath,
		cfg:        cfg,
		api:        NewAPI(cfg),
		cache:      NewDiskCache(cfg.CacheDir, cfg.CacheMaxMB),
		screen:     screen,
		canvas:     canvas,
		brightness: curBright,
	}

	if *preview != "" {
		app.renderPreview(*preview)
		return
	}

	touch, err := OpenTouch(screen.Width, screen.Height)
	if err != nil {
		log.Fatalf("初始化触摸屏失败: %v", err)
	}
	defer touch.Close()
	app.touch = touch

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		app.quit = true
		touch.Close()
	}()

	// Splash screen while probing LAN / Tailscale
	canvas.Clear(255)
	canvas.DrawTextCenter(Rect{0, canvas.H/2 - 60, canvas.W, 60}, "书库 Shuku", 42, 0)
	canvas.DrawTextCenter(Rect{0, canvas.H/2 + 10, canvas.W, 40}, "正在连接服务器...", 22, 80)
	screen.Blit(canvas.Img, true)

	app.api.Probe()

	if cfg.Token == "" {
		app.openPair("")
	} else {
		app.openShelf()
	}

	for !app.quit {
		ev, err := touch.Next()
		if err != nil {
			if app.quit {
				break
			}
			continue
		}
		if ev.Kind == TouchSleepNow {
			app.enterSleep()
			continue
		}
		if ev.Kind == TouchWakeNow {
			app.wakeUp()
			continue
		}
		if ev.Kind == TouchPowerShort {
			if app.powerMenu {
				app.powerMenu = false
				if app.view != nil {
					app.view.Render(true)
				}
			} else if app.sleeping {
				app.wakeUp()
			} else {
				app.enterSleep()
			}
			continue
		}
		if ev.Kind == TouchPowerLong {
			app.showPowerMenu()
			continue
		}
		if app.sleeping {
			// Swipe gesture wakes up as a fallback in addition to power button
			if ev.Kind == TouchSwipeLeft || ev.Kind == TouchSwipeRight {
				app.wakeUp()
			}
			continue
		}
		if app.powerMenu {
			app.handlePowerMenu(ev)
			continue
		}
		if app.view != nil {
			app.view.Handle(ev)
		}
	}
	fmt.Println("shuku-kindle exited cleanly")
}

func (a *App) renderPreview(out string) {
	sv := NewShelfView(a)
	sv.total = 42
	sv.books = []BookItem{
		{ID: 1, Title: "三体全集", Author: "刘慈欣", Kind: "book", Formats: "epub", Percent: 0.42},
		{ID: 2, Title: "人类简史：从动物到上帝", Author: "尤瓦尔·赫拉利", Kind: "book", Formats: "azw3", Percent: 0.18},
		{ID: 3, Title: "灌篮高手 完全版 01", Author: "井上雄彦", Kind: "comic", Formats: "cbz", Percent: 0.75},
		{ID: 4, Title: "深入理解计算机系统", Author: "Randal E. Bryant", Kind: "book", Formats: "pdf", Percent: 0.05},
	}
	sv.Render(true)
	if f, err := os.Create(out); err == nil {
		defer f.Close()
		_ = png.Encode(f, a.canvas.Img)
	}
	fmt.Println("preview rendered:", out)
}
