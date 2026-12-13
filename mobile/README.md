# PhotoSlicer for Android

The Android build keeps the desktop engine and the desktop web UI. Only the
shell around them is new:

```
mobile/bridge      Go shim that gomobile binds; owns app.App and the Host
mobile/android     Kotlin shell: WebView, pickers, notifications, packaging
```

`frontend/` is compiled into the APK from its single copy at the repository
root. The Kotlin build does not keep its own copy, so a change to the page is
visible on both platforms at once.

## Build

Prerequisites: Go 1.26+, JDK 17+, Android SDK with NDK r27 and build-tools 36,
`gomobile` on `PATH`.

```sh
export ANDROID_HOME=$HOME/Android/Sdk
export ANDROID_NDK_HOME=$ANDROID_HOME/ndk/27.0.12077973

go install golang.org/x/mobile/cmd/gomobile@latest
gomobile init

# The engine binary, one AAR for both ABIs. -androidapi 26 matches minSdk.
gomobile bind -target=android/arm,android/arm64 -androidapi 26 \
    -javapkg=com.photoslicer.gobridge \
    -o mobile/android/app/libs/bridge.aar ./mobile/bridge

cd mobile/android
echo "sdk.dir=$ANDROID_HOME" > local.properties
./gradlew assembleDebug
```

`app/libs/bridge.aar` is generated, not committed.

## Where the app keeps its files

| What | Where |
| --- | --- |
| `settings.json`, `queue.json` | app private storage (`filesDir`) |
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

## What is not the same as desktop

- **Real-ESRGAN** runs from an external executable on desktop. The phone build
  only has the built-in CPU enhancer until an ARM64 NCNN binary is packaged.
- **Window controls**: minimise/maximise/close are no-ops; the title bar shows
  the app name only.
- **Drag and drop** has no phone equivalent; the folder picker replaces it.
