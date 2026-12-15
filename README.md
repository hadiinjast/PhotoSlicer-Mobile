# 📸 PhotoSlicer for Android
### Manhwa & Webtoon stitching and slicing, on your phone

[![Release](https://img.shields.io/github/v/release/hadiinjast/PhotoSlicer-Mobile?label=Version&color=blue)](https://github.com/hadiinjast/PhotoSlicer-Mobile/releases/latest)
[![Download](https://img.shields.io/github/downloads/hadiinjast/PhotoSlicer-Mobile/total?label=Downloads&color=success)](https://github.com/hadiinjast/PhotoSlicer-Mobile/releases/latest)
[![Stars](https://img.shields.io/github/stars/hadiinjast/PhotoSlicer-Mobile?style=flat&label=Stars&color=tomato)](https://github.com/hadiinjast/PhotoSlicer-Mobile)
[![Platform](https://img.shields.io/badge/platform-Android%208.0%2B-brightgreen?logo=android&logoColor=white)](#-installation)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License](https://img.shields.io/badge/license-MIT-green)](LICENSE)

<p align="left">
  <img src="assets/mobile-workspace.jpg" alt="PhotoSlicer for Android workspace" width="260">
</p>

**PhotoSlicer for Android** is the native Android port of [PhotoSlicer-Go](https://github.com/esmail-mkh/PhotoSlicer-Go). It runs the same Go image engine on the device, wrapped in a Kotlin shell with a WebView interface. Nothing is uploaded anywhere: stitching, slicing, resizing, watermarking and enhancement all happen on the phone, offline.

It is built for **webtoon, manhwa and manga translators, scanlation teams and editors** who want the desktop pipeline on a phone: seamless vertical stitching, smart content-aware slicing that avoids cutting through speech bubbles, high-quality resizing, watermarking, dual-engine enhancement, batch and queue processing, and exports to images and archives.

---

## 📱 Screenshots

| Workspace | Queue | Settings | About |
|:---:|:---:|:---:|:---:|
| <img src="assets/mobile-workspace.jpg" alt="Workspace" width="210"> | <img src="assets/mobile-queue.jpg" alt="Queue" width="210"> | <img src="assets/mobile-settings.jpg" alt="Settings" width="210"> | <img src="assets/mobile-info.jpg" alt="About" width="210"> |

---

## ✨ Features

### 🚀 Core pipeline

* **Native Go engine:** the same fast multi-threaded stitching, slicing, resizing and encoding pipeline as the desktop app. Jobs run in the background while the UI shows live progress.
* **Smart stitching:** merges fragmented vertical panels into continuous long strips.
* **Content-aware slicing:** boundary detection finds safe cut points in gutters and whitespace so speech bubbles and artwork are not split in half.
* **Custom sizing:** target output width with high-quality resizing, configurable maximum slice height, compression quality and output format.
* **No-stitch mode:** process, resize, enhance and watermark images individually without stitching them first.
* **Format support:** input from **JPG, JFIF, PNG, WEBP, AVIF** and layered **PSD**, plus **PDF, ZIP and CBZ** files or folders. Export to **JPG, PNG, WEBP or layered PSD**.
* **Bundled outputs:** optionally package slices into **ZIP**, **PDF** or **CBZ** archives.
* **Filename templates:** tokens such as `[number]`, `[folder]`, `[date]` and `[total]`, zero-padding, and a configurable starting number.

### 🖼️ Watermarking and enhancement

* **Smart watermark placement:** puts watermarks inside panels, clear of speech bubbles, line art and faces; supports left/right edge alignment, margins and multiple instances per slice. When exporting PSD, watermarks stay as editable layers.
* **Dual-engine enhancement:**
  * ⚡ **Fast Clean (CPU):** built-in denoise and 2× upscale on all CPU cores, no GPU required.
  * 🔥 **Real-ESRGAN (GPU):** Vulkan-powered AI upscaler bundled for `arm64-v8a` and `armeabi-v7a`.
  * Automatic hardware detection uses Real-ESRGAN only when Vulkan compute is available, the GPU is not a software renderer and the device has enough RAM; every other device falls back to the CPU enhancer. Tile sizes adapt to the GPU driver's memory budget.

### 📋 Workflow and Android integration

* **Single and batch modes:** point at one chapter folder or a parent folder of chapters and let PhotoSlicer work through them.
* **Job queue:** line up several folders, archives or PDFs, each with its own settings; reorder, remove or re-run jobs, and pick up where you left off after a restart.
* **Presets:** save, star and import/export configurations.
* **Bilingual UI:** instant switching between **English** and **Persian (فارسی)**, including right-to-left layout.
* **Six neon themes:** Cyber Blue, Electric Purple, Ruby Red, Sunset Orange, Luxury Gold and Neo Emerald, plus a custom theme creator.
* **Native folder picker:** choose source and output folders through Android's system picker.
* **Background processing:** long jobs keep running while the app is in the background and show a foreground notification with progress.
* **Phone-sized budgets:** the engine picks stitch canvas, AVIF memory, worker count and Go memory limits from the device's RAM so oversized jobs are refused cleanly instead of killing the app.
* **Results where you can find them:** saved to `Pictures/PhotoSlicer` when all-files access is granted, otherwise to the app's own `Results` folder.

---

## 📥 Installation

Download the latest APK from the [Releases page](https://github.com/hadiinjast/PhotoSlicer-Mobile/releases/latest):

| File | Architecture | Minimum Android |
|:---|:---|:---|
| `PhotoSlicer-v<Version>-Android.apk` | `arm64-v8a`, `armeabi-v7a` | Android 8.0 (API 26) |

1. Copy the APK to your phone and open it, or install it with `adb install PhotoSlicer-v<Version>-Android.apk`.
2. Allow installing from this source when Android asks.
3. On first launch, grant **all-files access** when prompted so PhotoSlicer can read source folders and write results next to them. Without the grant the app still runs, but only in folders it can reach.
4. Grant notification permission so background jobs can show progress.

> ℹ️ The APK is signed with the project's own release key. Android refuses to update an installed copy if the signing key changes, so keep installing updates from this repository.
>
> ℹ️ Because the APK is distributed outside Google Play, Play Protect may show a warning. Choose **Install anyway** after checking that the file came from this repository's Releases page.

---

## 🎮 How to use

1. **Pick a source folder** (or a PDF/ZIP/CBZ file) from the workspace.
2. **Adjust width, slice height, quality and output format** in Settings. Toggle enhancement on if you want CPU or GPU upscaling.
3. **Add optional watermarks, presets, themes and output naming.**
4. **Press Start** to run immediately, or add the job to the **Queue** and run jobs one after another.

Single mode processes a folder of images as one chapter. Batch mode detects chapter sub-folders and processes each one in order. Results are written to `Pictures/PhotoSlicer` (or your chosen destination).

---

## 🤖 Android vs desktop

The Android app shares the web UI and the Go engine with the desktop build, with a few deliberate differences:

* **ARM release:** the release APK ships `arm64-v8a` and `armeabi-v7a` only. Emulators and x86_64 devices need a temporary test build (see [mobile/README.md](mobile/README.md)).
* **AI enhancement depends on the device:** Real-ESRGAN requires Vulkan compute, a hardware GPU and enough RAM. Software renderers and low-memory devices use the CPU enhancer instead. See [mobile/README.md](mobile/README.md) for how the choice is made.
* **Phone controls:** the desktop title-bar minimize/maximize/close buttons are no-ops; the app fills the screen. Drag and drop is replaced by Android's folder and file pickers.
* **Storage:** Android needs all-files access for folder based jobs; without it, keep sources and results inside app-reachable folders.
* **Background jobs:** Android may pause or kill background apps, so PhotoSlicer runs a foreground notification while a job is active.

---

## 🛠️ Build from source

Prerequisites:

* Go 1.26+
* JDK 17+
* Android SDK with API 36 platform, build-tools 36.0.0 and NDK r27
* `gomobile`

```sh
export ANDROID_HOME=$HOME/Android/Sdk
export ANDROID_NDK_HOME=$ANDROID_HOME/ndk/27.0.12077973

go install golang.org/x/mobile/cmd/gomobile@latest
gomobile init

# Android 15 devices use 16 KB pages; link the Go runtime accordingly.
export CGO_LDFLAGS="-O2 -Wl,-z,max-page-size=16384"

# Build the Go bridge (engine + app logic) into one AAR for both ABIs.
gomobile bind -target=android/arm,android/arm64 -androidapi 26 \
    -javapkg=com.photoslicer.gobridge \
    -o mobile/android/app/libs/bridge.aar ./mobile/bridge

cd mobile/android
echo "sdk.dir=$ANDROID_HOME" > local.properties
./gradlew assembleRelease
```

A signed release needs `mobile/android/keystore.properties` pointing at a keystore (see [mobile/README.md](mobile/README.md#build)). Without it, Gradle produces an unsigned release APK. The generated `app-release.apk` is written to `mobile/android/app/build/outputs/apk/release/`.

See [mobile/README.md](mobile/README.md) for architecture notes, signing, device budgets, AI binaries and emulator instructions.

---

## 📦 Releases

Releases follow the same model as the desktop project:

* Version numbers are SemVer tags (`v0.1.0`). The app version lives in `mobile/android/app/build.gradle.kts`.
* Pushing a `v*` tag runs [`.github/workflows/android-release.yml`](.github/workflows/android-release.yml), which runs the Go checks, builds the bridge and a signed release APK, and publishes a GitHub Release with `PhotoSlicer-<tag>-Android.apk`.
* Release builds are signed from repository secrets: `ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS` and `ANDROID_KEY_PASSWORD`.
* The release can also be run manually from the Actions tab (`workflow_dispatch`), optionally as a draft.

---

## 🗂️ Project layout

```
mobile/bridge      Go shim bound with gomobile; owns app.App and the Android host
mobile/android     Kotlin shell: WebView, pickers, foreground notification, packaging
engine/            Go image, PDF, slicing, watermark and enhancement engine
internal/app       Shared job and queue logic behind the Go bridge
frontend/          Single copy of the web UI and assets, synced into the APK
assets/            README screenshots
```

---

## 🙏 Credits

* Original desktop project: [esmail-mkh/PhotoSlicer-Go](https://github.com/esmail-mkh/PhotoSlicer-Go)
* AI upscaler: [xinntao/Real-ESRGAN-ncnn-vulkan](https://github.com/xinntao/Real-ESRGAN-ncnn-vulkan), [Tencent/ncnn](https://github.com/Tencent/ncnn) and [webmproject/libwebp](https://github.com/webmproject/libwebp)

## 📄 License

MIT — see [LICENSE](LICENSE).
