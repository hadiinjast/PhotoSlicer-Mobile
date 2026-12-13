package com.photoslicer.mobile

import android.webkit.JavascriptInterface
import com.photoslicer.gobridge.bridge.Bridge
import java.util.concurrent.Executors
import java.util.concurrent.ThreadFactory

/**
 * The page's only way into the engine. A call must return immediately: the
 * reply travels back through the page's own callback once the work is done, so
 * a document picker or a slow folder scan never blocks the web view's thread.
 */
class JsApi(private val shell: ShellCallbacks) {

    private val workers = Executors.newCachedThreadPool(ThreadFactory { runnable ->
        Thread(runnable, "photoslicer-call").apply { isDaemon = true }
    })

    @JavascriptInterface
    fun call(token: String, method: String, argsJson: String) {
        if (workers.isShutdown) return
        workers.execute {
            try {
                Bridge.call(token, method, argsJson)
            } catch (error: Throwable) {
                // The engine answers every argument it understands; this is for
                // the call that never got there, whose promise would otherwise
                // stay pending.
                shell.reject(token, error.message ?: "the call failed")
            }
        }
    }

    fun shutdown() {
        workers.shutdownNow()
    }
}
