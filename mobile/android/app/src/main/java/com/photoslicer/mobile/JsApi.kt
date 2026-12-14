package com.photoslicer.mobile

import android.webkit.JavascriptInterface
import com.photoslicer.gobridge.bridge.Bridge
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.ThreadFactory
import java.util.concurrent.TimeUnit

/**
 * The page's only way into the engine. A call must return immediately: the
 * reply travels back through the page's own callback once the work is done, so
 * a document picker or a slow folder scan never blocks the web view's thread.
 */
class JsApi(private val shell: ShellCallbacks) {

    private val workers = Executors.newCachedThreadPool(ThreadFactory { runnable ->
        Thread(runnable, "photoslicer-call").apply { isDaemon = true }
    })

    // The page starts loading before the engine is up, so the first calls wait
    // on the main thread's work instead of failing while it finishes.
    private val ready = CountDownLatch(1)

    @Volatile
    var isReady = false
        private set

    fun markReady() {
        isReady = true
        ready.countDown()
    }

    @JavascriptInterface
    fun call(token: String, method: String, argsJson: String) {
        if (workers.isShutdown) return
        workers.execute {
            try {
                if (!ready.await(CALL_WAIT_SECONDS, TimeUnit.SECONDS)) {
                    shell.reject(token, "the engine is starting")
                    return@execute
                }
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

    private companion object {
        const val CALL_WAIT_SECONDS = 20L
    }
}
