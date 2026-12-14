package bridge

import (
	"time"

	"photoslicer/internal/app"
)

// mobileHost is the Android half of app.Host. Windows, dialogs and the
// clipboard are all delegated to the shell through Callbacks.
type mobileHost struct {
	cb      Callbacks
	dataDir string
}

func (h *mobileHost) ExecJS(js string) {
	if h.cb != nil {
		h.cb.Emit(js)
	}
}

func (h *mobileHost) SetTitle(string) {}

func (h *mobileHost) ShowWindow(bool) {}

func (h *mobileHost) RevealDelay() time.Duration { return 0 }

func (h *mobileHost) RefreshWindowShape() {}

func (h *mobileHost) Minimize() {}

func (h *mobileHost) ToggleMaximize() {}

func (h *mobileHost) IsMaximized() bool { return false }

func (h *mobileHost) Close() {}

func (h *mobileHost) ClipboardText() string {
	if h.cb == nil {
		return ""
	}
	return h.cb.ClipboardText()
}

func (h *mobileHost) PickFolder() string {
	if h.cb == nil {
		return ""
	}
	return h.cb.PickFolder()
}

func (h *mobileHost) PickFile(kind app.FileKind) string {
	if h.cb == nil {
		return ""
	}
	return h.cb.PickFile(fileKindName(kind))
}

func (h *mobileHost) SaveFile(kind app.FileKind, suggestedName string, data []byte) string {
	if h.cb == nil {
		return ""
	}
	return h.cb.SaveFile(suggestedName, data)
}

func (h *mobileHost) OpenPath(path string) {
	if h.cb != nil {
		h.cb.OpenPath(path)
	}
}

func (h *mobileHost) OpenURL(url string) {
	if h.cb != nil {
		h.cb.OpenURL(url)
	}
}

func (h *mobileHost) DataDir() string { return h.dataDir }

func (h *mobileHost) DefaultOutputDir() string {
	if h.cb == nil {
		return h.dataDir
	}
	return h.cb.DefaultOutputDir()
}

// The platform PDF renderer is native, so the engine's WebAssembly copy is
// never started for input on Android. See app.PDFRenderer.
func (h *mobileHost) OpenPDF(path string) (int, error) {
	if h.cb == nil {
		return 0, nil
	}
	return h.cb.OpenPDF(path)
}

func (h *mobileHost) RenderPDFPage(path string, index int, outputPath string, targetWidth int) error {
	if h.cb == nil {
		return nil
	}
	return h.cb.RenderPDFPage(path, index, outputPath, targetWidth)
}

func (h *mobileHost) ClosePDF(path string) {
	if h.cb != nil {
		h.cb.ClosePDF(path)
	}
}

func fileKindName(kind app.FileKind) string {
	switch kind {
	case app.FileInput:
		return "input"
	case app.FileWatermark:
		return "watermark"
	case app.FileBanner:
		return "banner"
	case app.FilePreset:
		return "preset"
	default:
		return "folder"
	}
}
