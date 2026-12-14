package enhancer

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"photoslicer/engine/archive"
	"photoslicer/engine/constants"
	"photoslicer/engine/imageio"
	"photoslicer/engine/slicing"
	"photoslicer/engine/sorting"
)

// RunFastEnhancement batch-processes images in inputFolder with the CPU
// enhancer (EnhanceImageCPU), producing 2x JPEGs like the GPU path.
func RunFastEnhancement(
	inputFolder string,
	maxWorkers int,
	checkCanceled func() error,
	progressCallback func(pct, curr, total int),
) (string, error) {
	files, err := sorting.GetAllImagesDirectory(inputFolder)
	if err != nil || len(files) == 0 {
		return "", fmt.Errorf("no valid images in folder: %s", inputFolder)
	}

	total := len(files)
	outDir, err := os.MkdirTemp("", "photoslicer_fast_")
	if err != nil {
		return "", err
	}
	archive.RegisterTempDir(outDir)

	// EnhanceImageCPU already uses every core for one image, and each image
	// in flight holds its source plus a 4x-larger output, so only overlap
	// two images (one enhancing while the other decodes or encodes).
	if maxWorkers <= 0 || maxWorkers > 2 {
		maxWorkers = 2
	}

	taskChan := make(chan string, total)
	var completed int64
	var progressMu sync.Mutex
	var (
		errOnce  sync.Once
		firstErr error
	)
	setFirstErr := func(err error) {
		if err != nil {
			errOnce.Do(func() {
				firstErr = err
			})
		}
	}

	var wg sync.WaitGroup
	for i := 0; i < maxWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for srcPath := range taskChan {
				if checkCanceled != nil {
					if err := checkCanceled(); err != nil {
						setFirstErr(err)
						return
					}
				}

				base := filepath.Base(srcPath)
				stem := strings.TrimSuffix(base, filepath.Ext(base))
				dstPath := filepath.Join(outDir, stem+".jpg")

				img, err := imageio.OpenImageRobust(srcPath)
				if err != nil {
					// Copy original on failure
					if copyErr := copyFile(srcPath, dstPath); copyErr != nil {
						setFirstErr(fmt.Errorf("failed to copy file %s: %w", srcPath, copyErr))
						continue
					}
				} else {
					h := img.Bounds().Dy()
					if h < constants.MinEnhanceHeight {
						if copyErr := copyFile(srcPath, dstPath); copyErr != nil {
							setFirstErr(fmt.Errorf("failed to copy file %s: %w", srcPath, copyErr))
							continue
						}
					} else if h <= constants.MaxEnhanceHeight {
						enhanced := EnhanceImageCPU(img)
						if saveErr := imageio.SaveImage(enhanced, dstPath, "JPG", 98); saveErr != nil {
							setFirstErr(fmt.Errorf("failed to save image %s: %w", dstPath, saveErr))
							continue
						}
					} else {
						// Split tall images
						slicesCount := math.Ceil(float64(h) / float64(constants.MaxEnhanceHeight))
						cuts := append([]int{0}, slicing.FindSafeCutPoints(img, slicesCount)...)
						for j := 0; j < len(cuts)-1; j++ {
							if checkCanceled != nil {
								if err := checkCanceled(); err != nil {
									setFirstErr(err)
									return
								}
							}
							top := cuts[j]
							bot := cuts[j+1]
							subRect := image.Rect(0, top, img.Bounds().Dx(), bot)
							var chunk image.Image
							if sub, ok := img.(interface {
								SubImage(r image.Rectangle) image.Image
							}); ok {
								chunk = sub.SubImage(subRect)
							} else {
								chunk = img
							}
							enhancedChunk := EnhanceImageCPU(chunk)
							partDst := filepath.Join(outDir, fmt.Sprintf("%s__part_%04d.jpg", stem, j))
							if saveErr := imageio.SaveImage(enhancedChunk, partDst, "JPG", 98); saveErr != nil {
								setFirstErr(fmt.Errorf("failed to save part %s: %w", partDst, saveErr))
								break
							}
						}
					}
				}

				curr := int(atomic.AddInt64(&completed, 1))
				if progressCallback != nil {
					pct := int(math.Round(float64(curr) / float64(total) * 100.0))
					progressMu.Lock()
					progressCallback(pct, curr, total)
					progressMu.Unlock()
				}
			}
		}()
	}

	for _, f := range files {
		taskChan <- f
	}
	close(taskChan)
	wg.Wait()

	if firstErr != nil {
		return "", firstErr
	}

	if checkCanceled != nil {
		if err := checkCanceled(); err != nil {
			return "", err
		}
	}

	return outDir, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}

// stageInputAsJPEG hands NCNN a file that is already in the format it writes.
// A JPEG source is copied byte for byte; anything else is decoded once and
// stored as a high-quality JPEG, which is what the upscaler reads back anyway.
func stageInputAsJPEG(srcPath, dstPath, ext string) error {
	switch ext {
	case ".jpg", ".jpeg", ".jfif":
		if err := copyFile(srcPath, dstPath); err == nil {
			return nil
		}
	}
	img, err := imageio.OpenImageRobust(srcPath)
	if err != nil {
		return err
	}
	return imageio.SaveImage(img, dstPath, "JPG", 98)
}

var (
	platformExeDir    string
	platformModelsDir string
)

// SetPlatformPaths points the Real-ESRGAN lookup at the locations the Android
// shell prepares: the binary is unpacked into the native library directory,
// and the models are copied out of the assets on first launch.
func SetPlatformPaths(exeDir, modelsDir string) {
	platformExeDir = exeDir
	platformModelsDir = modelsDir
}

func isPureASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 127 {
			return false
		}
	}
	return true
}

func getSafeAsciiTempDir(prefix string) (string, error) {
	candidates := []string{
		os.TempDir(),
	}
	if pub := os.Getenv("PUBLIC"); pub != "" {
		candidates = append(candidates, filepath.Join(pub, "PhotoSlicerTemp"))
	}
	if sysDrive := os.Getenv("SystemDrive"); sysDrive != "" {
		candidates = append(candidates, filepath.Join(sysDrive+"\\", "PhotoSlicerTemp"))
	}
	candidates = append(candidates, "C:\\PhotoSlicerTemp")

	for _, base := range candidates {
		if !isPureASCII(base) {
			continue
		}
		if err := os.MkdirAll(base, 0755); err != nil {
			continue
		}
		tmp, err := os.MkdirTemp(base, prefix)
		if err == nil {
			return tmp, nil
		}
	}
	return os.MkdirTemp("", prefix)
}

// FindRealEsrganExecutable locates the Real-ESRGAN binary.
func FindRealEsrganExecutable(appDir string) string {
	var searchDirs []string

	// Android unpacks the binary into the native library directory, which is
	// the only app-owned location new Android releases execute from.
	if runtime.GOOS == "android" {
		if platformExeDir == "" {
			return ""
		}
		entries, err := os.ReadDir(platformModelsDir)
		if err != nil {
			return ""
		}
		hasModel := false
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".param") {
				hasModel = true
				break
			}
		}
		if !hasModel {
			return ""
		}
		searchDirs = append(searchDirs, platformExeDir)
	}

	// 1. User-specified appDir
	if appDir != "" && appDir != "." {
		searchDirs = append(searchDirs, appDir, filepath.Join(appDir, "up-model"))
	}

	// 2. Directory of currently running executable (standard release install)
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		searchDirs = append(searchDirs,
			exeDir,
			filepath.Join(exeDir, "up-model"),
			filepath.Join(exeDir, "..", "Resources", "up-model"),
			filepath.Join(exeDir, "..", "Resources"),
		)
	}

	// 3. Current working directory and project root (dev & test mode)
	if cwd, err := os.Getwd(); err == nil {
		searchDirs = append(searchDirs,
			cwd,
			filepath.Join(cwd, "up-model"),
			filepath.Join(cwd, "build", "bin"),
			filepath.Join(cwd, "build", "bin", "up-model"),
			filepath.Join(cwd, "..", ".."),
			filepath.Join(cwd, "..", "..", "up-model"),
		)
	}

	var binNames []string
	switch runtime.GOOS {
	case "windows":
		binNames = []string{"realesrgan-ncnn-vulkan.exe"}
	case "darwin":
		binNames = []string{"realesrgan-ncnn-vulkan-macos", "realesrgan-ncnn-vulkan"}
	case "android":
		binNames = []string{"librealesrgan.so"}
	default:
		binNames = []string{"realesrgan-ncnn-vulkan-ubuntu", "realesrgan-ncnn-vulkan"}
	}

	for _, dir := range searchDirs {
		for _, name := range binNames {
			p1 := filepath.Join(dir, "up-model", name)
			if fi, err := os.Stat(p1); err == nil && !fi.IsDir() {
				return p1
			}
			p2 := filepath.Join(dir, name)
			if fi, err := os.Stat(p2); err == nil && !fi.IsDir() {
				return p2
			}
		}
	}

	return ""
}

type stagedItem struct {
	stagedName string // expected file name in stageOut (e.g. "task_00000.jpg")
	destName   string // final destination file name in outDir (e.g. "صفحه ۰۱.jpg")
}

// RunRealEsrganAI executes Real-ESRGAN Vulkan executable on the input folder using safe ASCII staging.
func RunRealEsrganAI(
	exePath string,
	inputFolder string,
	modelName string,
	checkCanceled func() error,
	progressCallback func(pct, curr, total int),
) (string, error) {
	files, err := sorting.GetAllImagesDirectory(inputFolder)
	if err != nil || len(files) == 0 {
		return "", fmt.Errorf("no valid images in folder: %s", inputFolder)
	}

	// Create final output folder
	outDir, err := os.MkdirTemp("", "photoslicer_ai_out_")
	if err != nil {
		return "", err
	}
	archive.RegisterTempDir(outDir)

	// Create safe pure-ASCII staging directories
	stageBase, err := getSafeAsciiTempDir("photoslicer_stage_")
	if err != nil {
		return "", fmt.Errorf("failed to create safe staging directory: %w", err)
	}
	archive.RegisterTempDir(stageBase)
	defer func() {
		_ = os.RemoveAll(stageBase)
	}()

	stageIn := filepath.Join(stageBase, "in")
	stageOut := filepath.Join(stageBase, "out")
	if err := os.MkdirAll(stageIn, 0755); err != nil {
		return "", err
	}
	if err := os.MkdirAll(stageOut, 0755); err != nil {
		return "", err
	}

	var stagedList []stagedItem
	taskIdx := 0

	for _, srcPath := range files {
		if checkCanceled != nil {
			if err := checkCanceled(); err != nil {
				return "", err
			}
		}

		base := filepath.Base(srcPath)
		ext := strings.ToLower(filepath.Ext(base))
		stem := strings.TrimSuffix(base, filepath.Ext(base))

		// Measuring the header is enough to route the file; only tall images
		// are decoded here because their cut points depend on the pixels.
		_, h, err := imageio.GetImageSizeFast(srcPath)
		if err != nil || h < constants.MinEnhanceHeight {
			_ = copyFile(srcPath, filepath.Join(outDir, base))
			continue
		}

		if h <= constants.MaxEnhanceHeight {
			// NCNN's folder mode appends its output format to non-JPEG input
			// names (page.png becomes page.jpg.png), so every page is handed
			// over as a .jpg and its result always lands under the expected
			// task_XXXXX.jpg name.
			stagedInName := fmt.Sprintf("task_%05d.jpg", taskIdx)
			if err := stageInputAsJPEG(srcPath, filepath.Join(stageIn, stagedInName), ext); err != nil {
				_ = copyFile(srcPath, filepath.Join(outDir, base))
				continue
			}

			stagedList = append(stagedList, stagedItem{
				stagedName: stagedInName,
				destName:   stem + ".jpg",
			})
			taskIdx++
		} else {
			img, err := imageio.OpenImageRobust(srcPath)
			if err != nil {
				_ = copyFile(srcPath, filepath.Join(outDir, base))
				continue
			}
			// Split tall image to prevent JPEG height overflow (>65535) and GPU memory issues
			slicesCount := math.Ceil(float64(h) / float64(constants.MaxEnhanceHeight))
			cuts := append([]int{0}, slicing.FindSafeCutPoints(img, slicesCount)...)
			for j := 0; j < len(cuts)-1; j++ {
				if checkCanceled != nil {
					if err := checkCanceled(); err != nil {
						return "", err
					}
				}
				top := cuts[j]
				bot := cuts[j+1]
				b := img.Bounds()
				subRect := image.Rect(b.Min.X, b.Min.Y+top, b.Min.X+b.Dx(), b.Min.Y+bot)
				var chunk image.Image
				if sub, ok := img.(interface {
					SubImage(r image.Rectangle) image.Image
				}); ok {
					chunk = sub.SubImage(subRect)
				} else {
					rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), bot-top))
					for sy := top; sy < bot; sy++ {
						for sx := 0; sx < b.Dx(); sx++ {
							rgba.Set(sx, sy-top, img.At(b.Min.X+sx, b.Min.Y+sy))
						}
					}
					chunk = rgba
				}

				stagedInName := fmt.Sprintf("task_%05d_p%04d.jpg", taskIdx, j)
				if err := imageio.SaveImage(chunk, filepath.Join(stageIn, stagedInName), "JPG", 98); err != nil {
					continue
				}

				stagedList = append(stagedList, stagedItem{
					stagedName: stagedInName,
					destName:   fmt.Sprintf("%s__part_%04d.jpg", stem, j),
				})
			}
			taskIdx++
		}
	}

	if len(stagedList) == 0 {
		return outDir, nil
	}

	totalTasks := len(stagedList)

	if modelName == "" {
		modelName = "realesr-animevideov3"
	}

	modelsDir := platformModelsDir
	if modelsDir == "" {
		modelsDir = filepath.Join(filepath.Dir(exePath), "models")
	}
	args := []string{"-i", stageIn, "-o", stageOut, "-n", modelName, "-s", "2", "-f", "jpg"}
	// NCNN sizes its own tiles from the Vulkan heap budget when no size is
	// given, which keeps phones from asking for more memory than the driver
	// offers. The desktop keeps its fixed 400 px tiles.
	if runtime.GOOS != "android" {
		args = append(args, "-t", "400")
	} else {
		// One thread per load/process/save stage. The upscaling itself happens
		// on the GPU; NCNN's CPU pool only feeds it, and on a phone every core
		// it takes is a frame the page cannot draw.
		args = append(args, "-j", "1:1:1")
	}
	if fi, err := os.Stat(modelsDir); err == nil && fi.IsDir() {
		args = append(args, "-m", modelsDir)
	}

	cmd := exec.Command(exePath, args...)
	cmd.Dir = filepath.Dir(exePath)
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(exePath)+string(os.PathListSeparator)+os.Getenv("PATH"))
	prepareCommand(cmd)

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("failed to start Real-ESRGAN: %w", err)
	}

	// Poll output folder to track progress
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case waitErr := <-done:
			// The binary can exit with a non-zero status after writing every
			// page (driver teardown warnings and the like), and the names it
			// writes are not guaranteed to match the task names verbatim. The
			// files on disk decide whether the pass succeeded.
			resolved, _ := resolveStagedOutputs(stageOut, stagedList)
			moved, moveErr := moveStagedOutputs(outDir, stagedList, resolved)
			if moveErr == nil && moved == len(stagedList) {
				if progressCallback != nil {
					progressCallback(100, totalTasks, totalTasks)
				}
				return outDir, nil
			}
			detail := tailText(strings.TrimSpace(stderrBuf.String()+"\n"+stdoutBuf.String()), 600)
			if waitErr != nil {
				if detail != "" {
					return "", fmt.Errorf("realesrgan failed: %v (%s)", waitErr, detail)
				}
				return "", fmt.Errorf("realesrgan failed: %w", waitErr)
			}
			if moveErr != nil {
				return "", fmt.Errorf("failed to collect enhanced images: %w", moveErr)
			}
			if detail != "" {
				return "", fmt.Errorf("realesrgan produced %d of %d images (%s)", moved, totalTasks, detail)
			}
			return "", fmt.Errorf("realesrgan produced %d of %d images", moved, totalTasks)

		case <-ticker.C:
			if checkCanceled != nil {
				if err := checkCanceled(); err != nil {
					if cmd.Process != nil {
						_ = cmd.Process.Kill()
						select {
						case <-done:
						case <-time.After(2 * time.Second):
						}
					}
					return "", err
				}
			}
			curr := countStagedOutputs(stageOut)
			if curr > totalTasks {
				curr = totalTasks
			}
			pct := int(math.Round(float64(curr) / float64(totalTasks) * 100.0))
			if progressCallback != nil {
				progressCallback(pct, curr, totalTasks)
			}
		}
	}
}

func countStagedOutputs(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			count++
		}
	}
	return count
}

// resolveStagedOutputs pairs every staged task with the file NCNN actually
// wrote for it. Exact task names win; a name carrying NCNN's extra format
// suffix (task_00000.jpg.png) is still matched to its task.
func resolveStagedOutputs(stageOut string, staged []stagedItem) (map[string]string, int) {
	entries, _ := os.ReadDir(stageOut)
	used := make(map[string]bool, len(staged))
	resolved := make(map[string]string, len(staged))
	missing := 0
	for _, item := range staged {
		match := ""
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || used[name] {
				continue
			}
			if name == item.stagedName {
				match = name
				break
			}
		}
		if match == "" {
			stem := strings.TrimSuffix(item.stagedName, filepath.Ext(item.stagedName))
			for _, entry := range entries {
				name := entry.Name()
				if entry.IsDir() || used[name] {
					continue
				}
				if strings.HasPrefix(name, stem+".") {
					match = name
					break
				}
			}
		}
		if match == "" {
			missing++
			continue
		}
		used[match] = true
		resolved[item.stagedName] = filepath.Join(stageOut, match)
	}
	return resolved, missing
}

func moveStagedOutputs(outDir string, staged []stagedItem, resolved map[string]string) (int, error) {
	moved := 0
	var firstErr error
	for _, item := range staged {
		src, ok := resolved[item.stagedName]
		if !ok {
			continue
		}
		dst := filepath.Join(outDir, item.destName)
		if err := os.Rename(src, dst); err != nil {
			if copyErr := copyFile(src, dst); copyErr != nil {
				if firstErr == nil {
					firstErr = copyErr
				}
				continue
			}
		}
		moved++
	}
	return moved, firstErr
}

func tailText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return "..." + text[len(text)-limit:]
}
