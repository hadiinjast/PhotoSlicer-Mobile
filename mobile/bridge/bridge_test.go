package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

type fakeCallbacks struct {
	mu        sync.Mutex
	emitted   []string
	folders   []string
	files     map[string]string
	saved     map[string]string
	clipboard string
	opened    []string
	urls      []string
	output    string
}

func newFakeCallbacks() *fakeCallbacks {
	return &fakeCallbacks{
		folders: []string{""},
		files:   map[string]string{},
		saved:   map[string]string{},
	}
}

func (f *fakeCallbacks) Emit(js string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.emitted = append(f.emitted, js)
}

func (f *fakeCallbacks) PickFolder() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.folders[0]
}

func (f *fakeCallbacks) PickFile(kind string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.files[kind]
}

func (f *fakeCallbacks) SaveFile(suggestedName string, data []byte) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved[suggestedName] = string(data)
	return "/sdcard/Download/" + suggestedName
}

func (f *fakeCallbacks) ClipboardText() string { return f.clipboard }

func (f *fakeCallbacks) OpenPath(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, path)
}

func (f *fakeCallbacks) OpenURL(url string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.urls = append(f.urls, url)
}

func (f *fakeCallbacks) emittedScripts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.emitted...)
}

func (f *fakeCallbacks) DefaultOutputDir() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.output
}

func (f *fakeCallbacks) OpenPDF(string) (int, error) { return 0, nil }

func (f *fakeCallbacks) RenderPDFPage(string, int, string, int) error { return nil }

func (f *fakeCallbacks) ClosePDF(string) {}

// startTestApp starts the bridge and clears it when the test ends.
func startTestApp(t *testing.T, cb *fakeCallbacks) string {
	t.Helper()
	dataDir := t.TempDir()
	previousTemp := os.Getenv("TMPDIR")
	Start(cb, dataDir, filepath.Join(dataDir, "cache"), "")
	t.Cleanup(func() {
		mu.Lock()
		current = nil
		mu.Unlock()
		_ = os.Setenv("TMPDIR", previousTemp)
	})
	return dataDir
}

func TestStartPointsTempAtTheCacheDirectory(t *testing.T) {
	cb := newFakeCallbacks()
	dataDir := startTestApp(t, cb)

	if got, want := os.Getenv("TMPDIR"), filepath.Join(dataDir, "cache"); got != want {
		t.Fatalf("TMPDIR = %q, want %q", got, want)
	}
	// The engine extracts PDF and archive input through os.MkdirTemp.
	dir, err := os.MkdirTemp("", "photoslicer_extract_")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
}

// A phone renders the page and runs the engine on the same cores. Two of them
// have to stay free for the web view or a running job turns scrolling into a
// slideshow, so Start trims the scheduler to the configured count.
func TestStartReservesTwoCoresForThePage(t *testing.T) {
	cb := newFakeCallbacks()
	previous := runtime.GOMAXPROCS(0)
	dataDir := t.TempDir()
	previousTemp := os.Getenv("TMPDIR")
	Start(cb, dataDir, filepath.Join(dataDir, "cache"), `{"cpu_count":6}`)
	t.Cleanup(func() {
		mu.Lock()
		current = nil
		mu.Unlock()
		_ = os.Setenv("TMPDIR", previousTemp)
		runtime.GOMAXPROCS(previous)
	})

	if got := runtime.GOMAXPROCS(0); got != 4 {
		t.Fatalf("GOMAXPROCS = %d, want 4", got)
	}
}

// call runs a request the way the shell does and returns the reply envelope.
func call(t *testing.T, cb *fakeCallbacks, method, args string) string {
	t.Helper()
	before := cb.calls()
	Call("1", method, args)
	scripts := cb.emittedScripts()
	if len(scripts) != before+1 {
		t.Fatalf("expected one reply, got %v", scripts[before:])
	}
	script := scripts[before]
	const prefix = "window.__photoslicerResolve("
	if !strings.HasPrefix(script, prefix) || !strings.HasSuffix(script, ");") {
		t.Fatalf("unexpected reply script: %s", script)
	}
	payload := script[len(prefix) : len(script)-2]
	var pair []string
	if err := json.Unmarshal([]byte("["+payload+"]"), &pair); err != nil {
		t.Fatalf("reply is not a JSON pair: %v", err)
	}
	if len(pair) != 2 || pair[0] != "1" {
		t.Fatalf("unexpected reply pair: %v", pair)
	}
	return pair[1]
}

func replyResult(t *testing.T, reply string) json.RawMessage {
	t.Helper()
	var envelope struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := json.Unmarshal([]byte(reply), &envelope); err != nil {
		t.Fatalf("reply is not JSON: %v (%s)", err, reply)
	}
	if !envelope.OK {
		t.Fatalf("call failed: %s", envelope.Error)
	}
	return envelope.Result
}

// calls is the number of scripts emitted so far.
func (f *fakeCallbacks) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.emitted)
}

func TestStartAnnouncesTheVersion(t *testing.T) {
	cb := newFakeCallbacks()
	startTestApp(t, cb)

	scripts := cb.emittedScripts()
	if len(scripts) == 0 || !strings.Contains(scripts[0], appVersion) {
		t.Fatalf("expected the version script, got %v", scripts)
	}
}

func TestCallReturnsTheVersion(t *testing.T) {
	cb := newFakeCallbacks()
	startTestApp(t, cb)

	var version string
	if err := json.Unmarshal(replyResult(t, call(t, cb, "get_app_version", "")), &version); err != nil {
		t.Fatal(err)
	}
	if version != appVersion {
		t.Fatalf("version = %q, want %q", version, appVersion)
	}
}

func TestSaveSettingsUsesTheDataDirectory(t *testing.T) {
	cb := newFakeCallbacks()
	dataDir := startTestApp(t, cb)

	replyResult(t, call(t, cb, "save_settings", `[{"language":"en","width":640}]`))

	data, err := os.ReadFile(filepath.Join(dataDir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]interface{}
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	if settings["width"] != float64(640) {
		t.Fatalf("settings width = %v", settings["width"])
	}
}

func TestInspectDirectoryRoundTrip(t *testing.T) {
	cb := newFakeCallbacks()
	startTestApp(t, cb)

	root := t.TempDir()
	chapter := filepath.Join(root, "Chapter 1")
	if err := os.MkdirAll(chapter, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chapter, "01.jpg"), []byte("page"), 0644); err != nil {
		t.Fatal(err)
	}

	args, err := json.Marshal([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	if err := json.Unmarshal(replyResult(t, call(t, cb, "inspect_directory", string(args))), &result); err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "batch" || result["item_count"] != float64(1) {
		t.Fatalf("inspection = %v", result)
	}
}

func TestExportPresetsWritesThroughTheShell(t *testing.T) {
	cb := newFakeCallbacks()
	startTestApp(t, cb)

	replyResult(t, call(t, cb, "export_presets", `["{\"name\":\"preset\"}","photoslicer-presets.json"]`))
	if cb.saved["photoslicer-presets.json"] == "" {
		t.Fatalf("presets were not written: %v", cb.saved)
	}
}

func TestCallRejectsUnknownMethodsAndBadArguments(t *testing.T) {
	cb := newFakeCallbacks()
	startTestApp(t, cb)

	for _, reply := range []string{
		call(t, cb, "does_not_exist", ""),
		call(t, cb, "inspect_directory", `[42]`),
		call(t, cb, "inspect_directory", `not json`),
	} {
		var envelope struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(reply), &envelope); err != nil {
			t.Fatalf("reply is not JSON: %v", err)
		}
		if envelope.OK || envelope.Error == "" {
			t.Fatalf("expected an error reply, got %s", reply)
		}
	}
}

func TestAnswerTurnsAPanicIntoAnErrorReply(t *testing.T) {
	// A call that reaches a nil controller panics inside the method, which is
	// what an unexpected engine fault looks like from the page's side.
	reply := (&bridgeState{}).answer("app_ready", "")

	var envelope struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(reply), &envelope); err != nil {
		t.Fatalf("reply is not JSON: %v", err)
	}
	if envelope.OK || envelope.Error == "" {
		t.Fatalf("expected an error reply, got %s", reply)
	}
}
