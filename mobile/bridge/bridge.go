package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"sync"

	"photoslicer/engine/enhancer"
	"photoslicer/engine/imageio"
	"photoslicer/engine/pipeline"
	"photoslicer/internal/app"
)

// Callbacks is implemented by the Android shell. Every method is called from a
// Go goroutine, so the implementation has to hand work to the UI thread itself.
type Callbacks interface {
	// Emit runs a script in the page.
	Emit(js string)
	PickFolder() string
	PickFile(kind string) string
	// SaveFile asks for a destination and writes data there. It returns a
	// displayable path, or "" when the user cancelled.
	SaveFile(suggestedName string, data []byte) string
	ClipboardText() string
	OpenPath(path string)
	OpenURL(url string)
	// DefaultOutputDir is read on every job, so it can follow a permission
	// change without restarting the engine.
	DefaultOutputDir() string
	// OpenPDF starts a PDF with the platform renderer and returns its page
	// count. RenderPDFPage writes one page; ClosePDF releases the document.
	OpenPDF(path string) (int, error)
	RenderPDFPage(path string, index int, outputPath string, targetWidth int) error
	ClosePDF(path string)
}

// mobileConfig carries the device tier the shell measured at startup.
type mobileConfig struct {
	MaxStitchPixels int64  `json:"max_stitch_pixels"`
	AVIFBudget      int64  `json:"avif_budget"`
	WorkerCeiling   int    `json:"worker_ceiling"`
	MemoryLimitMB   int    `json:"memory_limit_mb"`
	CPUCount        int    `json:"cpu_count"`
	ExeDir          string `json:"exe_dir"`
	ModelsDir       string `json:"models_dir"`
	GPUName         string `json:"gpu_name"`
	VulkanCompute   bool   `json:"vulkan_compute"`
	TotalRAMMB      int    `json:"total_ram_mb"`
}

const (
	defaultMaxStitchPixels = 80_000_000
	defaultAVIFBudget      = 2_000_000
	defaultWorkerCeiling   = 4
	appVersion             = "0.1.1"
)

var (
	mu      sync.Mutex
	current *bridgeState
)

type bridgeState struct {
	app *app.App
	cb  Callbacks
}

// Start creates the shared app controller for the process. The shell calls it
// once, after the web view exists, and keeps the returned value alive through
// this package.
//
// cacheDir becomes the process temp directory. Archive and PDF input is
// extracted with os.MkdirTemp, which asks the OS for a temp directory, and on
// Android that answer is /tmp, which no app can write to.
func Start(callbacks Callbacks, dataDir string, cacheDir string, configJSON string) {
	config := mobileConfig{
		MaxStitchPixels: defaultMaxStitchPixels,
		AVIFBudget:      defaultAVIFBudget,
		WorkerCeiling:   defaultWorkerCeiling,
	}
	if configJSON != "" {
		_ = json.Unmarshal([]byte(configJSON), &config)
	}
	if config.MaxStitchPixels <= 0 {
		config.MaxStitchPixels = defaultMaxStitchPixels
	}
	if config.AVIFBudget <= 0 {
		config.AVIFBudget = defaultAVIFBudget
	}
	if config.WorkerCeiling <= 0 {
		config.WorkerCeiling = defaultWorkerCeiling
	}
	if cacheDir != "" {
		_ = os.MkdirAll(cacheDir, 0o755)
		_ = os.Setenv("TMPDIR", cacheDir)
	}

	imageio.SetAVIFPixelBudget(config.AVIFBudget)
	// The WASM libaom encoder is single-threaded; on a phone the space search
	// of the default preset dominates a slice, while the next preset up is
	// several times faster for about a tenth more bytes.
	imageio.SetAVIFSpeedFloor(9)
	pipeline.SetWorkerCeiling(config.WorkerCeiling)
	if config.MemoryLimitMB > 0 {
		debug.SetMemoryLimit(int64(config.MemoryLimitMB) << 20)
	}

	// The page renders on the same chip as the engine. Left alone, the Go
	// scheduler and the resize library spread across every core and the web
	// view only gets whatever the scheduler hands it, which turns a running job
	// into a slideshow. Reserving two cores for the page keeps scrolling and
	// the progress bar smooth at a small cost in throughput.
	if config.CPUCount > 1 {
		gomax := config.CPUCount - 2
		if gomax < 2 {
			gomax = 2
		}
		runtime.GOMAXPROCS(gomax)
	}

	// The shell unpacks the Real-ESRGAN binary and models before starting the
	// engine, because Android only executes binaries from the native library
	// directory and model files cannot live inside the APK.
	if config.ExeDir != "" {
		enhancer.SetPlatformPaths(config.ExeDir, config.ModelsDir)
	}
	gpuName := config.GPUName
	if gpuName == "" {
		gpuName = "Android GPU"
	}
	gpu := enhancer.GPUInfo{
		Name:       gpuName,
		Vendor:     enhancer.NormalizeVendor(gpuName),
		IsSoftware: !config.VulkanCompute,
	}
	// Mobile GPUs share system RAM, so half of it is the practical budget the
	// Vulkan heap can use for upscaling.
	if config.VulkanCompute && config.TotalRAMMB > 0 {
		gpu.DedicatedVRAMMB = config.TotalRAMMB / 2
	}
	enhancer.SetPrimaryGPUInfo(gpu)

	host := &mobileHost{
		cb:      callbacks,
		dataDir: dataDir,
	}
	a := app.NewApp(host)
	a.SetVersion(appVersion)

	mu.Lock()
	current = &bridgeState{app: a, cb: callbacks}
	mu.Unlock()

	a.Boot()
}

// Boot announces the version to the page. The shell calls it after the page
// has loaded, matching the desktop startup order.
func Boot() {
	state := get()
	if state != nil {
		state.app.Boot()
	}
}

// AppReady mirrors the desktop hook the frontend calls when the DOM is ready.
func AppReady() {
	state := get()
	if state != nil {
		state.app.AppReady()
	}
}

// Call runs one frontend request on the shell's worker thread and reports the
// outcome back to the page under the token the page chose. argsJSON is a JSON
// array of arguments, because gomobile cannot bind maps or variadic calls. The
// reply is always a JSON object: {"ok":true,"result":...} or
// {"ok":false,"error":"..."}.
//
// The call must not run on the page's thread: pickers and directory scans
// block until the user or the disk answers, and the desktop build leaves the
// page responsive while they do.
func Call(token string, method string, argsJSON string) {
	state := get()
	if state == nil {
		return
	}
	emitReply(state.cb, token, state.answer(method, argsJSON))
}

// answer runs one call and turns a panic into an error reply. A panic that
// escapes a bound method takes the whole process with it, and the page is the
// one sending the arguments, so it has to be the one that hears about a bad
// one.
func (s *bridgeState) answer(method string, argsJSON string) (reply string) {
	defer func() {
		if recovered := recover(); recovered != nil {
			reply = errorReply(fmt.Sprint(recovered))
		}
	}()
	return s.dispatch(method, argsJSON)
}

// Busy reports whether a job or a queue run is in progress. The shell watches
// it to keep the process in the foreground only while there is work to finish.
func Busy() bool {
	state := get()
	return state != nil && state.app.Busy()
}

func (s *bridgeState) dispatch(method string, argsJSON string) string {
	var args []json.RawMessage
	if argsJSON != "" {
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return errorReply("invalid arguments: " + err.Error())
		}
	}

	result, err := s.call(method, args)
	if err != nil {
		return errorReply(err.Error())
	}
	if result == nil {
		return `{"ok":true}`
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return errorReply(err.Error())
	}
	return fmt.Sprintf(`{"ok":true,"result":%s}`, encoded)
}

// emitReply hands the finished reply to the page. Both the token and the reply
// are encoded as JS strings so a reply can never break out of the call.
func emitReply(cb Callbacks, token, reply string) {
	if cb == nil {
		return
	}
	encodedToken, err := json.Marshal(token)
	if err != nil {
		return
	}
	encodedReply, err := json.Marshal(reply)
	if err != nil {
		return
	}
	cb.Emit("window.__photoslicerResolve(" + string(encodedToken) + "," + string(encodedReply) + ");")
}

func get() *bridgeState {
	mu.Lock()
	defer mu.Unlock()
	return current
}

func errorReply(message string) string {
	encoded, _ := json.Marshal(message)
	return fmt.Sprintf(`{"ok":false,"error":%s}`, encoded)
}

func (s *bridgeState) call(method string, args []json.RawMessage) (interface{}, error) {
	a := s.app
	switch method {
	case "app_ready":
		a.AppReady()
	case "select_folder":
		return a.SelectFolder(), nil
	case "select_input_file":
		return a.SelectInputFile(), nil
	case "select_watermark_file":
		return a.SelectWatermarkFile(), nil
	case "select_banner_file":
		return a.SelectBannerFile(), nil
	case "export_presets":
		jsonText, err := stringArg(args, 0)
		if err != nil {
			return nil, err
		}
		name, err := stringArg(args, 1)
		if err != nil {
			return nil, err
		}
		return a.ExportPresets(jsonText, name), nil
	case "import_presets":
		return a.ImportPresets(), nil
	case "save_settings":
		settings, err := objectArg(args, 0)
		if err != nil {
			return nil, err
		}
		a.SaveSettings(settings)
	case "pause_processing":
		a.PauseProcessing()
	case "resume_processing":
		a.ResumeProcessing()
	case "stop_processing":
		a.StopProcessing()
	case "open_file_explorer":
		path, err := stringArg(args, 0)
		if err != nil {
			return nil, err
		}
		a.OpenFileExplorer(path)
	case "start":
		params, err := objectArg(args, 0)
		if err != nil {
			return nil, err
		}
		a.Start(params)
	case "enqueue_job":
		params, err := objectArg(args, 0)
		if err != nil {
			return nil, err
		}
		return a.EnqueueJob(params), nil
	case "get_queue":
		return a.GetQueue(), nil
	case "start_queue":
		a.StartQueue()
	case "remove_queue_job":
		id, err := stringArg(args, 0)
		if err != nil {
			return nil, err
		}
		a.RemoveQueueJob(id)
	case "move_queue_job":
		id, err := stringArg(args, 0)
		if err != nil {
			return nil, err
		}
		direction, err := intArg(args, 1)
		if err != nil {
			return nil, err
		}
		a.MoveQueueJob(id, direction)
	case "retry_queue_job":
		id, err := stringArg(args, 0)
		if err != nil {
			return nil, err
		}
		a.RetryQueueJob(id)
	case "clear_finished_jobs":
		a.ClearFinishedJobs()
	case "minimize_window":
		a.MinimizeWindow()
	case "toggle_maximise_window":
		a.ToggleMaximiseWindow()
	case "is_window_maximised":
		return a.IsWindowMaximised(), nil
	case "update_window_shape":
		a.UpdateWindowShape()
	case "show_window":
		a.ShowWindow()
	case "close_window":
		a.CloseWindow()
	case "get_clipboard_text":
		return a.GetClipboardText(), nil
	case "is_directory", "isDirectory":
		path, err := stringArg(args, 0)
		if err != nil {
			return nil, err
		}
		return a.IsDirectory(path), nil
	case "folder_name", "folderName":
		path, err := stringArg(args, 0)
		if err != nil {
			return nil, err
		}
		return a.FolderName(path), nil
	case "inspect_directory":
		path, err := stringArg(args, 0)
		if err != nil {
			return nil, err
		}
		return a.InspectDirectory(path), nil
	case "get_app_version":
		return a.GetAppVersion(), nil
	case "auto_detect_enhance_engine":
		return a.AutoDetectEnhanceEngine(), nil
	case "get_gpu_info":
		return a.GetGPUInfo(), nil
	case "check_for_update":
		return a.CheckForUpdate()
	case "open_url":
		url, err := stringArg(args, 0)
		if err != nil {
			return nil, err
		}
		a.OpenURL(url)
	default:
		return nil, fmt.Errorf("unknown method %q", method)
	}
	return nil, nil
}

func stringArg(args []json.RawMessage, index int) (string, error) {
	if index >= len(args) {
		return "", fmt.Errorf("missing argument %d", index)
	}
	var value string
	if err := json.Unmarshal(args[index], &value); err != nil {
		return "", fmt.Errorf("argument %d must be a string", index)
	}
	return value, nil
}

func intArg(args []json.RawMessage, index int) (int, error) {
	if index >= len(args) {
		return 0, fmt.Errorf("missing argument %d", index)
	}
	var value int
	if err := json.Unmarshal(args[index], &value); err != nil {
		return 0, fmt.Errorf("argument %d must be a number", index)
	}
	return value, nil
}

func objectArg(args []json.RawMessage, index int) (map[string]interface{}, error) {
	if index >= len(args) {
		return nil, fmt.Errorf("missing argument %d", index)
	}
	var value map[string]interface{}
	if err := json.Unmarshal(args[index], &value); err != nil {
		return nil, fmt.Errorf("argument %d must be an object", index)
	}
	if value == nil {
		value = make(map[string]interface{})
	}
	return value, nil
}
