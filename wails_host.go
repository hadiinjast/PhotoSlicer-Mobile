package main

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"photoslicer/engine/constants"
	"photoslicer/internal/app"

	"github.com/atotto/clipboard"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// wailsHost implements app.Host with the Wails runtime. The context is set by
// startup before the frontend can call anything.
type wailsHost struct {
	ctx     context.Context
	shown   int32
	cloaked int32
}

// prepare sizes and shapes the hidden window and cloaks it for pre-rendering.
func (h *wailsHost) prepare() {
	h.fitToScreen()
	h.RefreshWindowShape()
	if cloakWindowForPreRender() {
		atomic.StoreInt32(&h.cloaked, 1)
	}
}

// fitToScreen resizes the window for the monitor it is on. The window is
// created hidden (see main.go), so this never shows as a jump.
func (h *wailsHost) fitToScreen() {
	screens, _ := wailsRuntime.ScreenGetAll(h.ctx)
	screen, ok := pickScreen(screens)
	if !ok {
		return
	}
	layout := windowLayoutFor(screen.Size.Width, screen.Size.Height)
	if layout == baseWindowLayout {
		return
	}
	wailsRuntime.WindowSetMinSize(h.ctx, layout.MinWidth, layout.MinHeight)
	wailsRuntime.WindowSetSize(h.ctx, layout.Width, layout.Height)
	wailsRuntime.WindowCenter(h.ctx)
}

func (h *wailsHost) ExecJS(js string) {
	if h.ctx != nil {
		wailsRuntime.WindowExecJS(h.ctx, js)
	}
}

func (h *wailsHost) SetTitle(title string) {
	if h.ctx != nil {
		wailsRuntime.WindowSetTitle(h.ctx, title)
	}
}

// RevealDelay leaves the window hidden a little longer while it is cloaked, so
// the first uncloaked frame is already the fully styled page.
func (h *wailsHost) RevealDelay() time.Duration {
	if atomic.LoadInt32(&h.cloaked) == 1 {
		return 300 * time.Millisecond
	}
	return 120 * time.Millisecond
}

func (h *wailsHost) RefreshWindowShape() {
	applyWindowShape(windowCornerRadius)
}

// ShowWindow reveals the window the first time it is called. Later calls do
// nothing, so the startup deadline cannot pull a window the user has already
// minimised back onto the screen.
func (h *wailsHost) ShowWindow(waitPaint bool) {
	if h.ctx == nil || !atomic.CompareAndSwapInt32(&h.shown, 0, 1) {
		return
	}
	if atomic.LoadInt32(&h.cloaked) == 1 {
		if waitPaint {
			waitForWindowPaint(2000 * time.Millisecond)
		}
		// Restore taskbar button style while still cloaked, show via Wails,
		// wait for the warm surface to re-present (~30-60ms), then uncloak.
		restoreTaskbarStyleWhileCloaked()
		h.RefreshWindowShape()
		wailsRuntime.WindowShow(h.ctx)
		if waitPaint {
			waitForWindowPaint(400 * time.Millisecond)
		}
		uncloakWindow()
		return
	}
	h.RefreshWindowShape()
	wailsRuntime.WindowShow(h.ctx)
}

func (h *wailsHost) Minimize() {
	wailsRuntime.WindowMinimise(h.ctx)
}

// ToggleMaximize maximises the window, or restores it if it already is.
func (h *wailsHost) ToggleMaximize() {
	// On Windows this goes straight to the window API and first drops the
	// rounded shape, which would otherwise keep clipping a maximised window to
	// its old size. Elsewhere the Wails call does the job.
	if !toggleMaximise() {
		wailsRuntime.WindowToggleMaximise(h.ctx)
	}
	// The new size settles a moment later; give the window its shape for it.
	go func() {
		time.Sleep(250 * time.Millisecond)
		h.RefreshWindowShape()
	}()
}

func (h *wailsHost) IsMaximized() bool {
	return wailsRuntime.WindowIsMaximised(h.ctx)
}

func (h *wailsHost) Close() {
	wailsRuntime.Quit(h.ctx)
}

func (h *wailsHost) ClipboardText() string {
	text, err := clipboard.ReadAll()
	if err != nil {
		return ""
	}
	return text
}

func (h *wailsHost) PickFolder() string {
	res, err := wailsRuntime.OpenDirectoryDialog(h.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Select Folder",
	})
	if err != nil {
		return ""
	}
	return res
}

func (h *wailsHost) PickFile(kind app.FileKind) string {
	options := wailsRuntime.OpenDialogOptions{}
	switch kind {
	case app.FileWatermark:
		options.Title = "Select Watermark PNG"
		options.Filters = []wailsRuntime.FileFilter{
			{DisplayName: "PNG Image (*.png)", Pattern: "*.png"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		}
	case app.FileBanner:
		options.Title = "Select Banner Image"
		options.Filters = []wailsRuntime.FileFilter{
			{DisplayName: "Images (*.png;*.jpg;*.jpeg;*.webp;*.avif;*.psd)", Pattern: "*.png;*.jpg;*.jpeg;*.jfif;*.webp;*.avif;*.psd"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		}
	case app.FileInput:
		options.Title = "Select PDF / ZIP / CBZ"
		options.Filters = []wailsRuntime.FileFilter{
			{DisplayName: "PDF / ZIP / CBZ", Pattern: "*.pdf;*.zip;*.cbz"},
		}
	case app.FilePreset:
		options.Title = "Import Presets"
		options.Filters = []wailsRuntime.FileFilter{
			{DisplayName: "JSON File (*.json)", Pattern: "*.json"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		}
	default:
		options.Title = "Select File"
	}

	res, err := wailsRuntime.OpenFileDialog(h.ctx, options)
	if err != nil {
		return ""
	}
	return res
}

func (h *wailsHost) SaveFile(kind app.FileKind, suggestedName string, data []byte) string {
	options := wailsRuntime.SaveDialogOptions{DefaultFilename: suggestedName}
	switch kind {
	case app.SavePreset:
		options.Title = "Export Presets"
		options.Filters = []wailsRuntime.FileFilter{
			{DisplayName: "JSON File (*.json)", Pattern: "*.json"},
		}
	default:
		options.Title = "Save File"
	}

	res, err := wailsRuntime.SaveFileDialog(h.ctx, options)
	if err != nil || res == "" {
		return ""
	}
	if kind == app.SavePreset && !strings.HasSuffix(strings.ToLower(res), ".json") {
		res += ".json"
	}
	if err := os.WriteFile(res, data, 0644); err != nil {
		return ""
	}
	return res
}

func (h *wailsHost) OpenPath(path string) {
	fi, err := os.Stat(path)
	if err != nil {
		return
	}
	openExplorerPlatform(path, fi.IsDir())
}

func (h *wailsHost) OpenURL(url string) {
	if h.ctx != nil {
		wailsRuntime.BrowserOpenURL(h.ctx, url)
	}
}

func (h *wailsHost) DataDir() string {
	return constants.GetSettingsDir()
}

func (h *wailsHost) DefaultOutputDir() string {
	return "./Results"
}
