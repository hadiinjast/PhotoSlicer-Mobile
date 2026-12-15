# PhotoSlicer for Android

This repository holds the Android build of PhotoSlicer:

```
mobile/bridge      Go shim that gomobile binds; owns app.App and the Host
mobile/android     Kotlin shell: WebView, pickers, notifications, packaging
engine/            Go image, PDF, slicing and enhancement engine
internal/app       Shared job and queue logic behind the bridge
frontend/          Web UI synced into the APK
```

`frontend/` is compiled into the APK from its single copy at the repository
root.

## Build

Prerequisites: Go 1.26+, JDK 17+, Android SDK with NDK r27 and build-tools 36,
`gomobile` on `PATH`.

```sh
export ANDROID_HOME=$HOME/Android/Sdk
export ANDROID_NDK_HOME=$ANDROID_HOME/ndk/27.0.12077973

go install golang.org/x/mobile/cmd/gomobile@latest
gomobile init

# Android 15 devices use 16 KB pages; the Go runtime has to be linked for them.
export CGO_LDFLAGS="-O2 -Wl,-z,max-page-size=16384"

# The engine binary, one AAR for both ABIs. -androidapi 26 matches minSdk.
gomobile bind -target=android/arm,android/arm64 -androidapi 26 \
    -javapkg=com.photoslicer.gobridge \
    -o mobile/android/app/libs/bridge.aar ./mobile/bridge

cd mobile/android
echo "sdk.dir=$ANDROID_HOME" > local.properties
./gradlew assembleDebug
```

`app/libs/bridge.aar` is generated, not committed. `abiFilters` limits the APK
to `arm64-v8a` and `armeabi-v7a`; an x86_64 emulator needs a temporary
`x86_64` filter, and cannot run the real upscaler (see below).

`assembleDebug` signs with the throwaway Android Debug key and sets
`android:debuggable`, which is why Play Protect and the vendor installers warn
about the APK. For a device build, create `mobile/android/keystore.properties`
(ignored by git) and run `assembleRelease`:

```properties
storeFile=photoslicer.jks
storePassword=changeit
keyAlias=photoslicer
keyPassword=changeit
```

Keep the same key for later versions: Android refuses to update an installed
app whose signing certificate changed. Without the properties file,
`assembleRelease` builds an unsigned APK.

## Release

The app version is the `versionName` in `mobile/android/app/build.gradle.kts`
(currently `0.1.1`, `versionCode` 2). Releases use SemVer tags such as
`v0.1.1`, matching the desktop project's release conventions.

Pushing a `v*` tag or starting the **Build & Release Android** workflow from the
Actions tab runs `.github/workflows/android-release.yml`. It runs `go vet` and
the race-enabled Go tests, builds the bridge AAR with `gomobile`, builds a
signed release APK, verifies the signature, and publishes a GitHub Release
with `PhotoSlicer-<tag>-Android.apk`. Manual runs can build without publishing
or create a draft release.

Signing credentials come from repository Actions secrets:

| Secret | Meaning |
| --- | --- |
| `ANDROID_KEYSTORE_BASE64` | Base64 of the `.jks` release keystore |
| `ANDROID_KEYSTORE_PASSWORD` | Keystore password |
| `ANDROID_KEY_ALIAS` | Key alias (defaults to `photoslicer`) |
| `ANDROID_KEY_PASSWORD` | Key password (defaults to the keystore password) |

The keystore and `keystore.properties` stay untracked and are never committed.
Back up the keystore: every future APK update must be signed with the same key.

## Where the app keeps its files

| What | Where |
| --- | --- |
| `settings.json`, `queue.json` | app private storage (`filesDir`) |
| Real-ESRGAN models | app private storage (`filesDir/enhancer-models`) |
| Results | `Pictures/PhotoSlicer` when all-files access is granted, otherwise the app's own `Results` folder |

The engine works on real paths, so the app asks for all-files access instead of
routing every read through a document URI. Without the grant it still runs, but
results and sources have to live where the app can reach them.

## Device budget

`MainActivity.deviceConfig` sizes the engine to the phone and hands the numbers
to `bridge.Start`:

| RAM | Stitch canvas | AVIF budget | Workers | Go memory limit |
| --- | --- | --- | --- | --- |
| ≤ 2.5 GB | 24 MP | 2 MP | 2 | 640 MB |
| ≤ 4.5 GB | 48 MP | 3 MP | 3 | 1 GB |
| ≤ 7 GB | 72 MP | 4 MP | 4 | 1.5 GB |
| > 7 GB | 120 MP | 6 MP | 4 | 2 GB |

A stitched column larger than the budget is refused instead of being allowed to
take the process down; the desktop keeps its 300 MP default.

## AI enhancement

> **Locked in this release.** The AI Enhance control is shown disabled and the
> engine ignores any enhancement request, so every job exports unenhanced
> slices. The binaries, models and detection below are still built and shipped
> so a future release can re-enable the feature without reworking the app.

The Real-ESRGAN engine is built from
[xinntao/Real-ESRGAN-ncnn-vulkan](https://github.com/xinntao/Real-ESRGAN-ncnn-vulkan)
at `37026f4`, with NCNN at `6125c9f` and libwebp at `8ea8156`. Release builds
for `arm64-v8a` and `armeabi-v7a` are committed as
`app/src/main/jniLibs/<abi>/librealesrgan.so`: Android only executes binaries
that were unpacked into the app's native library directory, so the upscaler
ships under a library name and `extractNativeLibs` stays on.

The `realesr-animevideov3` x2 model lives in
`app/src/main/assets/enhancer-models` and is copied to `filesDir` once per app
version. The NCNN command line reads its models as ordinary files, so a real
path is required.

`MainActivity` measures the adapter and memory, and `GetOptimalEnhanceEngine`
picks Real-ESRGAN only when Vulkan compute is available, the adapter is not a
software renderer, and half the device RAM reaches the 1800 MB threshold. Every
other device keeps the CPU enhancer. On Android the tile size comes from the
driver's heap budget rather than the desktop's fixed 400 px.

On the x86_64 test emulator the path around the binary (discovery, model copy,
staging, output naming and stitching) was exercised with a stand-in executable
that copies the staged images. SwiftShader cannot create a Vulkan compute
device, so a real upscale still needs a physical Adreno, Mali or PowerVR device.

To rebuild the binaries, configure Real-ESRGAN-ncnn-vulkan with the NDK 27
toolchain for `android-26`, `-DNCNN_VULKAN=ON`,
`-DCMAKE_DISABLE_FIND_PACKAGE_OpenMP=ON` and
`-DANDROID_SUPPORT_FLEXIBLE_PAGE_SIZES=ON`, strip the output, and copy it to
`jniLibs/<abi>/librealesrgan.so`. The flexible-page option keeps the executable
loadable on 16 KB-page devices.

## What is not the same as desktop

- **AI enhancement** is locked in this release: the control is disabled and
  jobs always use the unenhanced path. The engine still contains the CPU and
  Real-ESRGAN paths described above.
- **Window controls**: minimise/maximise/close are no-ops; the title bar shows
  the app name only.
- **Drag and drop** has no phone equivalent; the folder picker replaces it.
