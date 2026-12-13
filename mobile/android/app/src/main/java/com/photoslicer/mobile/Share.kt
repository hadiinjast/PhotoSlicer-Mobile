package com.photoslicer.mobile

import android.content.Context
import android.content.Intent
import androidx.core.content.FileProvider
import java.io.File
import java.util.Locale

// A finished result is handed to whatever app the user already has for it.
// Nothing in PhotoSlicer opens images itself; the FileProvider grant is enough
// for the viewer to read the file.
object Share {

    fun openFile(context: Context, file: File) {
        val uri = FileProvider.getUriForFile(context, "${context.packageName}.files", file)
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, mimeType(file))
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        try {
            context.startActivity(Intent.createChooser(intent, null))
        } catch (error: Exception) {
            // No viewer installed; the file is still on disk and the path is
            // shown in the page.
        }
    }

    fun mimeType(file: File): String = when (file.extension.lowercase(Locale.ROOT)) {
        "jpg", "jpeg" -> "image/jpeg"
        "png" -> "image/png"
        "gif" -> "image/gif"
        "bmp" -> "image/bmp"
        "webp" -> "image/webp"
        "avif" -> "image/avif"
        "pdf" -> "application/pdf"
        "zip" -> "application/zip"
        "cbz" -> "application/vnd.comicbook+zip"
        "cb7" -> "application/x-cb7"
        "cbr" -> "application/vnd.comicbook-rar"
        else -> "*/*"
    }
}
