package com.photoslicer.mobile

import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.Color
import android.graphics.Matrix
import android.graphics.pdf.PdfRenderer
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.webkit.WebView
import com.photoslicer.gobridge.bridge.Callbacks
import org.json.JSONObject
import java.io.BufferedOutputStream
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit
import kotlin.math.max
import kotlin.math.roundToInt
import kotlin.math.sqrt

/**
 * The Android half of the engine's host: web view scripts, pickers, saving,
 * the clipboard and the two system apps the UI can open. Every method is
 * reached from a Go goroutine, so anything that touches views is posted to the
 * main thread first.
 */
class ShellCallbacks(private val activity: MainActivity) : Callbacks {

    private val main = Handler(Looper.getMainLooper())
    private var webView: WebView? = null

    // The engine reports progress once per slice, which is far more often than
    // a phone can show it. Scripts are queued on the main thread and sent as
    // one evaluateJavascript call per frame-ish window instead of one per
    // update, so a long job cannot flood the web view's message queue.
    private val pendingScripts = StringBuilder()
    private var flushScheduled = false

    // The platform PDF renderer is used from the worker that runs the job, so
    // the open documents are guarded instead of being tied to the main thread.
    private val pdfLock = Any()
    private val pdfDocs = HashMap<String, PdfRenderer>()
    private val pdfFiles = HashMap<String, ParcelFileDescriptor>()

    @Volatile
    private var detached = false

    fun attach(view: WebView) {
        webView = view
    }

    fun detach() {
        detached = true
        webView = null
    }

    override fun emit(js: String) {
        if (detached || js.isEmpty()) return
        main.post {
            if (detached) return@post
            pendingScripts.append(js)
            if (!js.trimEnd().endsWith(";")) pendingScripts.append(';')
            pendingScripts.append('\n')
            if (pendingScripts.length >= JS_BATCH_LIMIT) {
                flushScripts()
            } else if (!flushScheduled) {
                flushScheduled = true
                main.postDelayed({ flushScripts() }, JS_FLUSH_MS)
            }
        }
    }

    // flushScripts runs on the main thread with the queue intact, so updates
    // keep their order and only the newest state of each element is painted.
    private fun flushScripts() {
        flushScheduled = false
        if (pendingScripts.isEmpty()) return
        val batch = pendingScripts.toString()
        pendingScripts.setLength(0)
        if (!detached) webView?.evaluateJavascript(batch, null)
    }

    // reject answers a call that never reached the engine, so the page's
    // promise settles instead of waiting for a reply that cannot come.
    fun reject(token: String, message: String) {
        val reply = JSONObject().put("ok", false).put("error", message).toString()
        emit(
            "window.__photoslicerResolve(" +
                JSONObject.quote(token) + "," + JSONObject.quote(reply) + ");"
        )
    }

    override fun pickFolder(): String = browse(PathBrowserActivity.MODE_FOLDER, null, null)

    override fun pickFile(kind: String): String {
        val extensions = when (kind) {
            "input" -> arrayOf("pdf", "zip", "cbz", "cb7", "cbr", "rar", "7z")
            "watermark", "banner" -> arrayOf("png", "jpg", "jpeg", "webp", "bmp", "gif")
            "preset" -> arrayOf("json")
            else -> emptyArray()
        }
        return browse(PathBrowserActivity.MODE_FILE, null, extensions)
    }

    override fun saveFile(suggestedName: String, data: ByteArray): String {
        val path = browse(PathBrowserActivity.MODE_SAVE, suggestedName, null)
        if (path.isEmpty()) return ""
        return try {
            File(path).writeBytes(data)
            path
        } catch (error: Exception) {
            ""
        }
    }

    override fun clipboardText(): String {
        val future = CompletableFuture<String>()
        main.post {
            val text = try {
                val manager = activity.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                val clip = manager.primaryClip
                if (clip == null || clip.itemCount == 0) "" else {
                    clip.getItemAt(0).coerceToText(activity).toString()
                }
            } catch (error: Exception) {
                ""
            }
            future.complete(text)
        }
        return try {
            future.get(3, TimeUnit.SECONDS)
        } catch (error: Exception) {
            ""
        }
    }

    override fun openPath(path: String) {
        val target = File(path)
        main.post {
            when {
                target.isDirectory -> activity.startActivity(
                    PathBrowserActivity.intent(activity, PathBrowserActivity.MODE_REVEAL, path, null, null)
                )
                target.isFile -> Share.openFile(activity, target)
            }
        }
    }

    override fun openURL(url: String) {
        if (url.isEmpty()) return
        main.post {
            try {
                activity.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)))
            } catch (error: Exception) {
                // No browser installed.
            }
        }
    }

    override fun defaultOutputDir(): String = activity.defaultOutputDir()

    // The system's own PDF renderer is native, so a chapter opens immediately
    // even though the engine's embedded renderer needs a JIT Android hides.
    override fun openPDF(path: String): Long {
        synchronized(pdfLock) {
            closePDFLocked(path)
            val file = File(path)
            if (!file.isFile) throw IOException("PDF not found")
            val descriptor = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
            try {
                val renderer = PdfRenderer(descriptor)
                pdfDocs[path] = renderer
                pdfFiles[path] = descriptor
                return renderer.pageCount.toLong()
            } catch (error: Exception) {
                descriptor.close()
                throw error
            }
        }
    }

    override fun renderPDFPage(path: String, index: Long, outputPath: String, targetWidth: Long) {
        synchronized(pdfLock) {
            val renderer = pdfDocs[path] ?: throw IOException("PDF is not open")
            renderer.openPage(index.toInt()).use { page ->
                val scale = renderScale(page.width, page.height, targetWidth)
                val width = max(1, (page.width * scale).roundToInt())
                val height = max(1, (page.height * scale).roundToInt())
                val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
                try {
                    bitmap.eraseColor(Color.WHITE)
                    val matrix = Matrix().apply { setScale(scale, scale) }
                    page.render(bitmap, null, matrix, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                    FileOutputStream(outputPath).use { raw ->
                        // JPEG compression emits many small writes; buffering
                        // them keeps page extraction off the disk's critical path.
                        BufferedOutputStream(raw, 256 * 1024).use { output ->
                            if (!bitmap.compress(Bitmap.CompressFormat.JPEG, PDF_JPEG_QUALITY, output)) {
                                throw IOException("PDF page could not be encoded")
                            }
                        }
                    }
                } finally {
                    bitmap.recycle()
                }
            }
        }
    }

    override fun closePDF(path: String) {
        synchronized(pdfLock) { closePDFLocked(path) }
    }

    private fun closePDFLocked(path: String) {
        pdfDocs.remove(path)?.close()
        pdfFiles.remove(path)?.close()
    }

    // Pages are rasterised at the width they will be sliced to, then capped so
    // a very long page cannot ask for a bitmap larger than the phone can hold.
    private fun renderScale(width: Int, height: Int, targetWidth: Long): Float {
        if (width <= 0 || height <= 0) throw IOException("invalid PDF page size")
        val nativeScale = PDF_RENDER_DPI / 72f
        var scale = if (targetWidth > 0) {
            (targetWidth.toFloat() / width).coerceIn(PDF_MIN_SCALE, nativeScale)
        } else {
            nativeScale
        }
        val pixels = width.toDouble() * height.toDouble() * scale * scale
        if (pixels > PDF_MAX_PIXELS) {
            scale *= sqrt(PDF_MAX_PIXELS / pixels).toFloat()
        }
        return scale
    }

    // browse opens the shell's file browser and waits for it. Only one browser
    // can be open at a time; a second request while one is up is refused.
    private fun browse(mode: String, suggestedName: String?, extensions: Array<String>?): String {
        val session = Picker.begin() ?: return ""
        val start = activity.lastBrowseDir()
        main.post {
            try {
                activity.startActivity(
                    PathBrowserActivity.intent(activity, mode, start, suggestedName, extensions)
                )
            } catch (error: Exception) {
                Picker.deliver(null)
            }
        }
        val path = Picker.await(session)
        if (path.isNotEmpty()) {
            activity.rememberBrowseDir(if (File(path).isDirectory) path else File(path).parent)
        }
        return path
    }

    companion object {
        private const val PDF_RENDER_DPI = 144f
        private const val PDF_MIN_SCALE = 0.5f
        private const val PDF_MAX_PIXELS = 16_000_000.0
        private const val PDF_JPEG_QUALITY = 95
        private const val JS_FLUSH_MS = 40L
        private const val JS_BATCH_LIMIT = 48_000
    }
}
