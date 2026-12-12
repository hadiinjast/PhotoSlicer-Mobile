package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"photoslicer/engine/constants"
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

// startTestApp starts the bridge and clears it when the test ends.
func startTestApp(t *testing.T, cb *fakeCallbacks) string {
	t.Helper()
	dataDir := t.TempDir()
	Start(cb, dataDir, filepath.Join(dataDir, "Results"), "")
	t.Cleanup(func() {
		mu.Lock()
		current = nil
		mu.Unlock()
	})
	return dataDir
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

func TestStartAnnouncesTheVersion(t *testing.T) {
	cb := newFakeCallbacks()
	startTestApp(t, cb)

	scripts := cb.emittedScripts()
	if len(scripts) == 0 || !strings.Contains(scripts[0], constants.Version) {
		t.Fatalf("expected the version script, got %v", scripts)
	}
}

func TestCallReturnsTheVersion(t *testing.T) {
	cb := newFakeCallbacks()
	startTestApp(t, cb)

	var version string
	if err := json.Unmarshal(replyResult(t, Call("get_app_version", "")), &version); err != nil {
		t.Fatal(err)
	}
	if version != constants.Version {
		t.Fatalf("version = %q, want %q", version, constants.Version)
	}
}

func TestSaveSettingsUsesTheDataDirectory(t *testing.T) {
	cb := newFakeCallbacks()
	dataDir := startTestApp(t, cb)

	replyResult(t, Call("save_settings", `[{"language":"en","width":640}]`))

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
	if err := json.Unmarshal(replyResult(t, Call("inspect_directory", string(args))), &result); err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "batch" || result["item_count"] != float64(1) {
		t.Fatalf("inspection = %v", result)
	}
}

func TestExportPresetsWritesThroughTheShell(t *testing.T) {
	cb := newFakeCallbacks()
	startTestApp(t, cb)

	replyResult(t, Call("export_presets", `["{\"name\":\"preset\"}","photoslicer-presets.json"]`))
	if cb.saved["photoslicer-presets.json"] == "" {
		t.Fatalf("presets were not written: %v", cb.saved)
	}
}

func TestCallRejectsUnknownMethodsAndBadArguments(t *testing.T) {
	cb := newFakeCallbacks()
	startTestApp(t, cb)

	for _, reply := range []string{
		Call("does_not_exist", ""),
		Call("inspect_directory", `[42]`),
		Call("inspect_directory", `not json`),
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
