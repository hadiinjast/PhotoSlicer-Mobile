package com.photoslicer.mobile

import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.webkit.WebView
import com.photoslicer.gobridge.bridge.Callbacks
import org.json.JSONObject
import java.io.File
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit

/**
 * The Android half of the engine's host: web view scripts, pickers, saving,
 * the clipboard and the two system apps the UI can open. Every method is
 * reached from a Go goroutine, so anything that touches views is posted to the
 * main thread first.
 */
class ShellCallbacks(private val activity: MainActivity) : Callbacks {

    private val main = Handler(Looper.getMainLooper())
    private var webView: WebView? = null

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
        if (detached) return
        main.post {
            if (!detached) webView?.evaluateJavascript(js, null)
        }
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
}
