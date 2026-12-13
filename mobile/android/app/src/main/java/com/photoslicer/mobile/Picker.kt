package com.photoslicer.mobile

import java.util.concurrent.CompletableFuture

// Picker connects a thread that is waiting for a path with the browser activity.
// Only one picker can be open at a time; the UI is the only thing that starts
// a second one.
object Picker {
    private var session: CompletableFuture<String?>? = null

    @Synchronized
    fun begin(): CompletableFuture<String?>? {
        if (session != null) return null
        return CompletableFuture<String?>().also { session = it }
    }

    @Synchronized
    fun deliver(path: String?) {
        session?.complete(path)
        session = null
    }

    // await blocks the engine thread until the user picks or dismisses the
    // browser. Every way out of the activity delivers, including back and
    // system destroy, so the wait has no time limit of its own.
    fun await(future: CompletableFuture<String?>?): String {
        if (future == null) return ""
        return try {
            future.get() ?: ""
        } catch (error: Exception) {
            ""
        }
    }
}
