package imageio

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestStitchHonoursPixelLimit(t *testing.T) {
	root := t.TempDir()
	page := filepath.Join(root, "1.png")
	if err := createTestPng(page, 20, 20); err != nil {
		t.Fatal(err)
	}

	// The page stitches to 20x20, so 399 pixels must be refused and 400 allowed.
	img, err := GetConcatVOptimizedWithLimit([]string{page}, 20, true, 1, 399)
	if err == nil || img != nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("expected the pixel limit to reject the stitch; image=%v err=%v", img, err)
	}

	img, err = GetConcatVOptimizedWithLimit([]string{page}, 20, true, 1, 400)
	if err != nil || img == nil {
		t.Fatalf("the exact budget must be allowed: image=%v err=%v", img, err)
	}
}
