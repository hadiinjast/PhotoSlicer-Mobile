package main

import (
	"context"
	"embed"
	"time"

	"photoslicer/engine/constants"
	"photoslicer/internal/app"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend
var assets embed.FS

// startupShowDeadline is how long the hidden window may wait for the frontend
// before it is shown anyway.
const startupShowDeadline = 5 * time.Second

// App is the Wails-bound view of the application. Binding a type that embeds
// *app.App keeps the generated bindings under window.go.main.App, so the
// frontend does not change while the logic lives in internal/app.
type App struct {
	*app.App
	host *wailsHost
}

func NewApp() *App {
	host := &wailsHost{}
	return &App{App: app.NewApp(host), host: host}
}

func (a *App) startup(ctx context.Context) {
	a.host.ctx = ctx
	a.host.prepare()
	// The window stays hidden/cloaked until the frontend has applied the saved
	// settings and WebView2 has committed its first GPU frame (see ShowWindow).
	// Reveal it regardless if that never happens.
	time.AfterFunc(startupShowDeadline, func() { a.host.ShowWindow(false) })
	a.Boot()
}

func main() {
	application := NewApp()

	err := wails.Run(&options.App{
		Title:     "PhotoSlicer v" + constants.Version,
		Width:     baseWindowLayout.Width,
		Height:    baseWindowLayout.Height,
		MinWidth:  baseWindowLayout.MinWidth,
		MinHeight: baseWindowLayout.MinHeight,
		// Shown by the frontend (App.ShowWindow) once the saved theme, language
		// and layout are applied, so nothing visibly changes right after launch.
		StartHidden: true,
		// The native frame is replaced by the title bar in frontend/index.html.
		// Wails keeps the drop shadow and, on Windows 11, the rounded corners.
		Frameless: true,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 5, G: 7, B: 13, A: 255},
		OnStartup:        application.startup,
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop: true,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			// Avoids WebView2's ~1.2s cold GPU-process D3D11/ANGLE startup on Windows
			// so the small utility UI paints in ~0.5s with zero black-screen delay.
			// Does not affect Real-ESRGAN, which runs its own Vulkan binary.
			WebviewGpuIsDisabled: true,
			BackdropType:         windows.Auto,
		},
		Bind: []interface{}{
			application,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
