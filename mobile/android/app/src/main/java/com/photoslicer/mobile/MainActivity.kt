package com.photoslicer.mobile

import android.Manifest
import android.app.Activity
import android.app.ActivityManager
import android.app.AlertDialog
import android.content.Intent
import android.content.SharedPreferences
import android.content.pm.PackageManager
import android.graphics.Color
import android.net.Uri
import android.opengl.EGL14
import android.opengl.EGLConfig
import android.opengl.EGLContext
import android.opengl.EGLSurface
import android.opengl.GLES20
import android.os.Build
import android.os.Bundle
import android.os.Environment
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.util.Log
import android.view.KeyEvent
import android.view.ViewGroup
import android.webkit.ConsoleMessage
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.updateLayoutParams
import androidx.webkit.WebSettingsCompat
import androidx.webkit.WebViewAssetLoader
import androidx.webkit.WebViewFeature
import com.photoslicer.gobridge.bridge.Bridge
import java.io.File
import java.io.IOException
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import kotlin.math.max
import kotlin.math.min

class MainActivity : Activity() {

    private lateinit var webView: WebView
    private lateinit var shell: ShellCallbacks
    private lateinit var api: JsApi
    private lateinit var prefs: SharedPreferences

    private val main = Handler(Looper.getMainLooper())
    private var jobServiceRunning = false
    private var askedForStorage = false

    // onPageFinished and the engine thread race; the boot waits here.
    private val pageReady = CountDownLatch(1)
    // Model extraction and the device probe are disk and driver work; they run
    // behind the page instead of in front of it.
    private val engineInit = Executors.newSingleThreadExecutor { runnable ->
        Thread(runnable, "engine-start").apply { isDaemon = true }
    }

    private val jobWatcher = object : Runnable {
        override fun run() {
            if (!api.isReady) {
                main.postDelayed(this, JOB_POLL_MS)
                return
            }
            val busy = Bridge.busy()
            if (busy != jobServiceRunning) {
                jobServiceRunning = busy
                if (busy) askForNotifications()
                val intent = Intent(this@MainActivity, JobService::class.java)
                try {
                    if (busy) startForegroundService(intent) else stopService(intent)
                } catch (error: Exception) {
                    Log.w(TAG, "job service transition failed", error)
                }
            }
            main.postDelayed(this, JOB_POLL_MS)
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        prefs = getSharedPreferences("shell", MODE_PRIVATE)

        WindowCompat.setDecorFitsSystemWindows(window, false)
        window.statusBarColor = Color.TRANSPARENT
        window.navigationBarColor = Color.TRANSPARENT

        val root = FrameLayout(this).apply { setBackgroundColor(BACKGROUND) }
        webView = createWebView()
        shell = ShellCallbacks(this)
        shell.attach(webView)
        api = JsApi(shell)

        root.addView(
            webView,
            FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
        )
        setContentView(root)
        applyInsets(root)

        webView.addJavascriptInterface(api, "AndroidBridge")

        // The page loads first and the engine comes up behind it. Bringing the
        // Go runtime and the device probe up before the load kept the web view
        // from starting on the assets for a fifth of a second; calls that arrive
        // before the engine is ready wait for it instead of failing.
        webView.loadUrl("https://appassets.androidplatform.net/assets/index.html")
        engineInit.execute {
            try {
                val modelsDir = prepareEnhancerModels()
                Bridge.start(shell, filesDir.absolutePath, cacheDir.absolutePath, deviceConfig(modelsDir))
            } catch (error: Throwable) {
                Log.e(TAG, "engine start failed", error)
            } finally {
                api.markReady()
            }
            // The controller's boot lands in the page's own elements, so it
            // waits for the page as well as the engine.
            if (pageReady.await(PAGE_WAIT_SECONDS, TimeUnit.SECONDS)) {
                try {
                    Bridge.boot()
                } catch (error: Throwable) {
                    Log.e(TAG, "engine boot failed", error)
                }
            }
        }
        main.postDelayed(jobWatcher, JOB_POLL_MS)
    }

    private fun createWebView(): WebView {
        val view = WebView(this)
        view.setBackgroundColor(BACKGROUND)
        if (BuildConfig.DEBUG) WebView.setWebContentsDebuggingEnabled(true)

        with(view.settings) {
            javaScriptEnabled = true
            domStorageEnabled = true
            allowFileAccess = false
            allowContentAccess = false
            databaseEnabled = false
            setSupportZoom(false)
            builtInZoomControls = false
            displayZoomControls = false
            // The completion chime is played by the page, without a tap.
            mediaPlaybackRequiresUserGesture = false
            // The layout is a fixed canvas; the system font size must not
            // change the measurements the stylesheet was built around.
            textZoom = 100
            useWideViewPort = false
            loadWithOverviewMode = false
            cacheMode = WebSettings.LOAD_DEFAULT
            javaScriptCanOpenWindowsAutomatically = false
            setGeolocationEnabled(false)
            mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            // Ready the tiles just outside the viewport while the finger is on
            // the page instead of rasterising them as they appear, which is
            // what made a fast flick show blank strips for a frame or two.
            offscreenPreRaster = true
        }
        // The page ships its own palette; the WebView's force-dark must not
        // second-guess it.
        if (WebViewFeature.isFeatureSupported(WebViewFeature.ALGORITHMIC_DARKENING)) {
            WebSettingsCompat.setAlgorithmicDarkeningAllowed(view.settings, false)
        }

        val assetLoader = WebViewAssetLoader.Builder()
            .addPathHandler("/assets/", WebViewAssetLoader.AssetsPathHandler(this))
            .build()

        view.webViewClient = object : WebViewClient() {
            override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest): WebResourceResponse? =
                assetLoader.shouldInterceptRequest(request.url)

            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                val url = request.url
                if (url.host == ASSET_HOST) return false
                return try {
                    startActivity(Intent(Intent.ACTION_VIEW, url))
                    true
                } catch (error: Exception) {
                    true
                }
            }

            override fun onPageFinished(view: WebView, url: String) {
                // The page's own scripts are in place now; the controller's boot
                // waits on this and is answered from the engine thread.
                pageReady.countDown()
            }
        }
        view.webChromeClient = object : WebChromeClient() {
            override fun onConsoleMessage(message: ConsoleMessage): Boolean {
                if (BuildConfig.DEBUG) {
                    Log.d(TAG, "${message.message()} (${message.sourceId()}:${message.lineNumber()})")
                }
                return true
            }
        }
        return view
    }

    // The page draws edge to edge. The system bars and the keyboard become
    // margins on the web view, so nothing the user needs is behind a gesture
    // area and the page viewport matches what CSS sees.
    private fun applyInsets(root: FrameLayout) {
        ViewCompat.setOnApplyWindowInsetsListener(root) { _, insets ->
            val bars = insets.getInsets(
                WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout()
            )
            val keyboard = insets.getInsets(WindowInsetsCompat.Type.ime())
            webView.updateLayoutParams<FrameLayout.LayoutParams> {
                leftMargin = bars.left
                topMargin = bars.top
                rightMargin = bars.right
                bottomMargin = max(bars.bottom, keyboard.bottom)
            }
            insets
        }
    }

    // The tier decides the engine's caps. Physical memory is the number that
    // matters: the Go heap is native, not part of the Java heap Android
    // reports as memoryClass.
    private fun deviceConfig(modelsDir: String): String {
        val info = ActivityManager.MemoryInfo()
        (getSystemService(ACTIVITY_SERVICE) as ActivityManager).getMemoryInfo(info)
        val totalGb = info.totalMem / (1024.0 * 1024.0 * 1024.0)
        val cores = Runtime.getRuntime().availableProcessors()

        val stitch: Long
        val avif: Long
        val workers: Int
        val memoryLimitMb: Int
        when {
            totalGb <= 2.5 -> {
                stitch = 24_000_000
                avif = 2_000_000
                workers = 2
                memoryLimitMb = 640
            }
            totalGb <= 4.5 -> {
                stitch = 48_000_000
                avif = 3_000_000
                workers = 3
                memoryLimitMb = 1024
            }
            totalGb <= 7.0 -> {
                stitch = 72_000_000
                avif = 4_000_000
                workers = 4
                memoryLimitMb = 1536
            }
            else -> {
                stitch = 120_000_000
                avif = 6_000_000
                workers = 4
                memoryLimitMb = 2048
            }
        }

        val cappedWorkers = max(1, min(workers, max(1, cores / 2)))
        val gpu = gpuName()
        val vulkan = packageManager.hasSystemFeature(PackageManager.FEATURE_VULKAN_HARDWARE_COMPUTE) &&
            !gpu.contains("swiftshader", ignoreCase = true)
        val totalRamMb = info.totalMem / (1024L * 1024L)
        return """{"max_stitch_pixels":$stitch,"avif_budget":$avif,""" +
            """"worker_ceiling":$cappedWorkers,"memory_limit_mb":$memoryLimitMb,""" +
            """"cpu_count":$cores,"exe_dir":"${applicationInfo.nativeLibraryDir}","models_dir":"$modelsDir",""" +
            """"gpu_name":"$gpu","vulkan_compute":$vulkan,"total_ram_mb":$totalRamMb}"""
    }

    // Real-ESRGAN reads its models as ordinary files, so the copies that ship
    // in the APK are written out once per app version and read from there.
    // AI enhancement is locked in this build, so skip the first-launch copy
    // until a release flips AI_ENHANCE_ENABLED back on.
    private fun prepareEnhancerModels(): String {
        val target = File(filesDir, "enhancer-models")
        target.mkdirs()
        if (!AI_ENHANCE_ENABLED) return target.absolutePath
        val marker = File(target, "version")
        if (marker.isFile && marker.readText().trim() == BuildConfig.VERSION_NAME) {
            return target.absolutePath
        }
        try {
            val names = assets.list("enhancer-models") ?: emptyArray()
            for (name in names) {
                assets.open("enhancer-models/$name").use { input ->
                    File(target, name).outputStream().use { output -> input.copyTo(output) }
                }
            }
            marker.writeText(BuildConfig.VERSION_NAME)
        } catch (error: IOException) {
            Log.w(TAG, "enhancer models unavailable", error)
        }
        return target.absolutePath
    }

    // The adapter name shown in settings comes from an off-screen GL context;
    // Android has no system API that reports it.
    private fun gpuName(): String {
        val display = EGL14.eglGetDisplay(EGL14.EGL_DEFAULT_DISPLAY)
        val version = IntArray(2)
        if (display == EGL14.EGL_NO_DISPLAY || !EGL14.eglInitialize(display, version, 0, version, 1)) {
            return "Android GPU"
        }
        var surface: EGLSurface? = null
        var context: EGLContext? = null
        try {
            val configs = arrayOfNulls<EGLConfig>(1)
            val count = IntArray(1)
            val configAttrs = intArrayOf(
                EGL14.EGL_RENDERABLE_TYPE, EGL14.EGL_OPENGL_ES2_BIT,
                EGL14.EGL_SURFACE_TYPE, EGL14.EGL_PBUFFER_BIT,
                EGL14.EGL_NONE
            )
            if (!EGL14.eglChooseConfig(display, configAttrs, 0, configs, 0, 1, count, 0) || count[0] == 0) {
                return "Android GPU"
            }
            context = EGL14.eglCreateContext(
                display, configs[0], EGL14.EGL_NO_CONTEXT,
                intArrayOf(EGL14.EGL_CONTEXT_CLIENT_VERSION, 2, EGL14.EGL_NONE), 0
            )
            surface = EGL14.eglCreatePbufferSurface(
                display, configs[0],
                intArrayOf(EGL14.EGL_WIDTH, 1, EGL14.EGL_HEIGHT, 1, EGL14.EGL_NONE), 0
            )
            if (context == null || surface == null ||
                !EGL14.eglMakeCurrent(display, surface, surface, context)
            ) {
                return "Android GPU"
            }
            return GLES20.glGetString(GLES20.GL_RENDERER) ?: "Android GPU"
        } finally {
            EGL14.eglMakeCurrent(display, EGL14.EGL_NO_SURFACE, EGL14.EGL_NO_SURFACE, EGL14.EGL_NO_CONTEXT)
            if (surface != null) EGL14.eglDestroySurface(display, surface)
            if (context != null) EGL14.eglDestroyContext(display, context)
            EGL14.eglTerminate(display)
        }
    }

    override fun onResume() {
        super.onResume()
        askForStorageOnce()
    }

    override fun onDestroy() {
        main.removeCallbacks(jobWatcher)
        engineInit.shutdownNow()
        shell.detach()
        api.shutdown()
        webView.stopLoading()
        (webView.parent as? ViewGroup)?.removeView(webView)
        webView.destroy()
        super.onDestroy()
    }

    // The launcher is a single view; back leaves a browsed folder before it
    // leaves the app.
    override fun onKeyDown(keyCode: Int, event: KeyEvent): Boolean {
        if (keyCode == KeyEvent.KEYCODE_BACK && !event.isCanceled) {
            if (webView.canGoBack()) {
                webView.goBack()
            } else {
                finish()
            }
            return true
        }
        return super.onKeyDown(keyCode, event)
    }

    fun hasStorageAccess(): Boolean =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            Environment.isExternalStorageManager()
        } else {
            checkSelfPermission(Manifest.permission.READ_EXTERNAL_STORAGE) == PackageManager.PERMISSION_GRANTED
        }

    // Results land in the public Pictures folder, next to everything else the
    // user saved from other apps. Without access they fall back to the app's
    // own directory, which needs no permission.
    fun defaultOutputDir(): String {
        if (hasStorageAccess()) {
            val pictures = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_PICTURES)
            val folder = File(pictures, "PhotoSlicer")
            if ((folder.isDirectory || folder.mkdirs()) && folder.canWrite()) return folder.path
        }
        val fallback = getExternalFilesDir("Results") ?: File(filesDir, "Results")
        if (!fallback.isDirectory) fallback.mkdirs()
        return fallback.path
    }

    fun lastBrowseDir(): String? = prefs.getString("browse_dir", null)

    fun rememberBrowseDir(path: String?) {
        if (path.isNullOrEmpty()) return
        prefs.edit().putString("browse_dir", path).apply()
    }

    // All-files access is the only grant that lets the engine read a folder
    // tree and write beside it. Android grants it from a settings screen, so
    // the app explains why before sending the user there.
    private fun askForStorageOnce() {
        if (hasStorageAccess() || askedForStorage) return
        askedForStorage = true
        AlertDialog.Builder(this, android.R.style.Theme_Material_Dialog_Alert)
            .setTitle(R.string.storage_permission_title)
            .setMessage(R.string.storage_permission_message)
            .setPositiveButton(R.string.storage_permission_action) { _, _ -> openStorageSettings() }
            .setNegativeButton(R.string.storage_permission_cancel, null)
            .show()
    }

    private fun askForNotifications() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return
        if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) return
        requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), NOTIFICATIONS_REQUEST)
    }

    private fun openStorageSettings() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            val intent = Intent(
                Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
                Uri.parse("package:$packageName")
            )
            try {
                startActivity(intent)
            } catch (error: Exception) {
                startActivity(Intent(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION))
            }
        } else {
            requestPermissions(
                arrayOf(
                    Manifest.permission.READ_EXTERNAL_STORAGE,
                    Manifest.permission.WRITE_EXTERNAL_STORAGE
                ),
                STORAGE_REQUEST
            )
        }
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode == STORAGE_REQUEST) {
            // The engine re-reads the default folder for every job, so a late
            // grant needs no further plumbing.
            Log.d(TAG, "storage grant: ${grantResults.firstOrNull() == PackageManager.PERMISSION_GRANTED}")
        }
    }

    companion object {
        private const val TAG = "PhotoSlicer"
        private const val ASSET_HOST = "appassets.androidplatform.net"
        private const val STORAGE_REQUEST = 1
        private const val NOTIFICATIONS_REQUEST = 2
        private const val JOB_POLL_MS = 1500L
        private const val PAGE_WAIT_SECONDS = 15L
        // The AI Enhance control is locked in this release. The engine binaries
        // still ship, but models are not deployed and jobs never enhance.
        private const val AI_ENHANCE_ENABLED = false
        private const val BACKGROUND = 0xFF02030A.toInt()
    }
}
