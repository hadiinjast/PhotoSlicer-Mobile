package app

import (
	"os"
	"time"
)

// FileKind selects the picker a Host opens. The desktop build maps each kind
// to a Wails dialog with its own filters; the mobile build maps it to the
// Android document picker.
type FileKind int

const (
	FolderSource FileKind = iota
	FileInput
	FileWatermark
	FileBanner
	FilePreset
	SavePreset
)

// Host is the platform half of the application: the web view, the window and
// the shell. The desktop build implements it with Wails, the mobile build with
// the Android WebView and its storage pickers.
type Host interface {
	// ExecJS runs a script in the page. Progress and status updates are
	// delivered this way.
	ExecJS(js string)

	SetTitle(title string)

	// ShowWindow reveals the window the first time it is called.
	ShowWindow(waitPaint bool)

	// RevealDelay is how long the frontend waits before showing the window
	// when the page has finished loading.
	RevealDelay() time.Duration

	// RefreshWindowShape re-applies the window's rounded corners after a size
	// change. Builds without a shaped window make it a no-op.
	RefreshWindowShape()

	Minimize()
	ToggleMaximize()
	IsMaximized() bool
	Close()

	ClipboardText() string

	PickFolder() string
	PickFile(kind FileKind) string
	// SaveFile lets the user choose a destination and writes data there. It
	// returns the written path, or "" when the dialog was cancelled or the
	// write failed.
	SaveFile(kind FileKind, suggestedName string, data []byte) string

	// OpenPath reveals a finished result in the system file manager.
	OpenPath(path string)

	OpenURL(url string)

	// DataDir holds settings.json and queue.json.
	DataDir() string
	// DefaultOutputDir is where results go when no save location is set.
	DefaultOutputDir() string
}

// PDFRenderer is implemented by shells that can turn PDF pages into images
// themselves. Android's platform renderer is native, while the board engine's
// embedded WebAssembly PDFium needs a JIT that Android does not grant to apps.
// A host that does not implement it leaves PDF input to the embedded engine.
type PDFRenderer interface {
	// OpenPDF opens a document and returns its page count. The renderer keeps
	// the document until ClosePDF, so the pages can be rendered one by one.
	OpenPDF(path string) (int, error)
	// RenderPDFPage writes page index (zero-based) to outputPath. targetWidth
	// is the width the page will be sliced to, so the renderer can rasterise
	// at that resolution instead of an arbitrary fixed DPI.
	RenderPDFPage(path string, index int, outputPath string, targetWidth int) error
	ClosePDF(path string)
}

// noopHost keeps App usable without a platform shell, as in the engine tests.
type noopHost struct{}

func (noopHost) ExecJS(string)                            {}
func (noopHost) SetTitle(string)                          {}
func (noopHost) ShowWindow(bool)                          {}
func (noopHost) RevealDelay() time.Duration               { return 120 * time.Millisecond }
func (noopHost) RefreshWindowShape()                      {}
func (noopHost) Minimize()                                {}
func (noopHost) ToggleMaximize()                          {}
func (noopHost) IsMaximized() bool                        { return false }
func (noopHost) Close()                                   {}
func (noopHost) ClipboardText() string                    { return "" }
func (noopHost) PickFolder() string                       { return "" }
func (noopHost) PickFile(FileKind) string                 { return "" }
func (noopHost) SaveFile(FileKind, string, []byte) string { return "" }
func (noopHost) OpenPath(string)                          {}
func (noopHost) OpenURL(string)                           {}
func (noopHost) DataDir() string                          { return os.TempDir() }
func (noopHost) DefaultOutputDir() string                 { return "./Results" }
