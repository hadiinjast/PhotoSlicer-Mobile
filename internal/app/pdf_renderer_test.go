package app

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// pdfHost stands in for a shell with a native PDF renderer, so the app-level
// extraction, progress reporting and slicing can be tested without a device.
type pdfHost struct {
	noopHost

	pages     int
	renders   []int
	targets   []int
	opened    int
	closed    int
	outputDir string
	scripts   []string
}

func (h *pdfHost) ExecJS(js string) { h.scripts = append(h.scripts, js) }

func (h *pdfHost) OpenPDF(string) (int, error) {
	h.opened++
	return h.pages, nil
}

func (h *pdfHost) RenderPDFPage(_ string, index int, outputPath string, targetWidth int) error {
	h.renders = append(h.renders, index)
	h.targets = append(h.targets, targetWidth)
	img := image.NewNRGBA(image.Rect(0, 0, 40, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 40; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(40 + index), G: uint8(x * 5), B: uint8(y * 3), A: 255})
		}
	}
	file, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(file, img, &jpeg.Options{Quality: 95}); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

func (h *pdfHost) ClosePDF(string) { h.closed++ }

func (h *pdfHost) DefaultOutputDir() string { return h.outputDir }

func TestStartExtractsPDFThroughHostRenderer(t *testing.T) {
	root := t.TempDir()
	host := &pdfHost{pages: 2, outputDir: root}
	var _ PDFRenderer = host
	var _ Host = host
	a := NewApp(host)
	a.settingsPathOverride = filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(a.settingsPathOverride, []byte(`{"language":"en"}`), 0600); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(root, "chapter.pdf")
	if err := os.WriteFile(input, []byte("%PDF-1.4\n"), 0600); err != nil {
		t.Fatal(err)
	}

	a.Start(map[string]interface{}{
		"directory": input, "save_next_to_source": true, "output_suffix": " [Processed]",
		"save_format": "PNG", "save_quality": float64(95), "no_stitch_checked": true,
		"height_limit": float64(1000), "thread_count": float64(1), "filename_digits": float64(3),
		"width": float64(800), "custom_width_checked": true,
	})
	deadline := time.Now().Add(30 * time.Second)
	for atomic.LoadInt32(&a.isBusy) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if atomic.LoadInt32(&a.isBusy) != 0 {
		if c := a.getController(); c != nil {
			c.Stop()
		}
		t.Fatal("PDF processing did not finish")
	}

	if host.opened != 1 || host.closed != 1 {
		_, isRenderer := a.host.(PDFRenderer)
		t.Fatalf("document lifecycle: opened=%d closed=%d renderer=%v output=%q", host.opened, host.closed, isRenderer, a.getLastOutput())
	}
	if len(host.renders) != 2 || host.renders[0] != 0 || host.renders[1] != 1 {
		t.Fatalf("rendered pages: %v", host.renders)
	}
	for _, target := range host.targets {
		if target != 800 {
			t.Fatalf("render target widths: %v", host.targets)
		}
	}
	for _, want := range []string{"Extracting PDF page 1/2", "Extracting PDF page 2/2"} {
		found := false
		for _, script := range host.scripts {
			if strings.Contains(script, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("page status %q was not reported", want)
		}
	}
	if output := a.getLastOutput(); output == "" {
		t.Fatal("PDF processing produced no output")
	}
	images := 0
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if filepath.Ext(path) == ".png" {
			images++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if images != 2 {
		t.Fatalf("output images = %d, want 2", images)
	}
}

// Without a custom width the pages keep their native resolution; passing the
// default 800 would downscale every page before slicing.
func TestStartRendersPDFAtNativeWidthWithoutCustomWidth(t *testing.T) {
	root := t.TempDir()
	host := &pdfHost{pages: 1, outputDir: root}
	a := NewApp(host)
	a.settingsPathOverride = filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(a.settingsPathOverride, []byte(`{"language":"en"}`), 0600); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(root, "chapter.pdf")
	if err := os.WriteFile(input, []byte("%PDF-1.4\n"), 0600); err != nil {
		t.Fatal(err)
	}

	a.Start(map[string]interface{}{
		"directory": input, "save_next_to_source": true, "output_suffix": " [Processed]",
		"save_format": "JPG", "save_quality": float64(95), "no_stitch_checked": true,
		"height_limit": float64(1000), "thread_count": float64(1), "filename_digits": float64(3),
		"width": float64(800),
	})
	deadline := time.Now().Add(30 * time.Second)
	for atomic.LoadInt32(&a.isBusy) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if atomic.LoadInt32(&a.isBusy) != 0 {
		t.Fatal("PDF processing did not finish")
	}
	if len(host.targets) != 1 || host.targets[0] != 0 {
		t.Fatalf("render target widths = %v, want [0]", host.targets)
	}
}
