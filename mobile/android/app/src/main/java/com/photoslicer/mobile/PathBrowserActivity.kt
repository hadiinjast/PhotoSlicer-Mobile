package com.photoslicer.mobile

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.content.res.ColorStateList
import android.graphics.Typeface
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Environment
import android.provider.Settings
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.EditorInfo
import android.widget.BaseAdapter
import android.widget.Button
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ListView
import android.widget.TextView
import android.util.TypedValue
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.updateLayoutParams
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.Executors
import kotlin.math.max

/**
 * The shell's own file browser. The engine works with real paths, so the app
 * walks the storage tree directly instead of paying for the document picker's
 * URI round trip. It covers four jobs: choose the source folder, choose an
 * input file, choose where a preset is saved, and reveal a finished result.
 */
class PathBrowserActivity : Activity() {

    private lateinit var mode: String
    private lateinit var extensions: List<String>
    private lateinit var pathView: TextView
    private lateinit var nameEdit: EditText
    private lateinit var confirmButton: Button
    private lateinit var listView: ListView
    private lateinit var adapter: EntryAdapter

    private var current: File = Environment.getExternalStorageDirectory()
    private var entries: List<Entry> = emptyList()
    private var delivered = false
    private var askedForStorage = false

    // Listing a folder stats every child, which is disk work a phone should not
    // do on the UI thread: a 400-file chapter folder froze the list for a beat
    // on the way in and again on every scroll that bound a row.
    private val listExecutor = Executors.newSingleThreadExecutor { runnable ->
        Thread(runnable, "path-browser-list").apply { isDaemon = true }
    }
    private var listingToken = 0
    private var listingInFlight = false

    // One row as the list needs it. Everything that costs a syscall or a
    // formatter call is read once, in the background, and not per bind.
    private data class Entry(val file: File, val isDirectory: Boolean, val subtitle: String)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        mode = intent.getStringExtra(EXTRA_MODE) ?: MODE_FOLDER
        val rawExtensions = intent.getStringArrayExtra(EXTRA_EXTENSIONS) ?: emptyArray()
        extensions = rawExtensions.map { it.lowercase(Locale.ROOT).removePrefix(".") }
        current = File(intent.getStringExtra(EXTRA_START) ?: Environment.getExternalStorageDirectory().path)
        if (!current.isDirectory) current = Environment.getExternalStorageDirectory()

        setContentView(buildUi())
        if (mode == MODE_SAVE) {
            nameEdit.setText(intent.getStringExtra(EXTRA_NAME) ?: "")
        }
        navigate(current)
    }

    private fun buildUi(): View {
        WindowCompat.setDecorFitsSystemWindows(window, false)
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setBackgroundColor(color(R.color.browser_background))
        }

        val header = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(8), dp(12), dp(12), dp(12))
        }
        val up = ImageView(this).apply {
            setImageResource(R.drawable.ic_up)
            contentDescription = getString(R.string.browser_up)
            setPadding(dp(10), dp(10), dp(10), dp(10))
            setBackgroundResource(R.drawable.bg_touch_target)
            setOnClickListener { navigate(current.parentFile ?: current) }
        }
        pathView = TextView(this).apply {
            setTextColor(color(R.color.browser_text))
            textSize = 13f
            setSingleLine(true)
            ellipsize = android.text.TextUtils.TruncateAt.START
            setPadding(dp(8), 0, 0, 0)
        }
        header.addView(up, LinearLayout.LayoutParams(dp(44), dp(44)))
        header.addView(pathView, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        root.addView(header)

        listView = ListView(this).apply {
            dividerHeight = 0
            setBackgroundColor(color(R.color.browser_background))
            overScrollMode = View.OVER_SCROLL_IF_CONTENT_SCROLLS
        }
        adapter = EntryAdapter()
        listView.adapter = adapter
        root.addView(listView, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))

        if (mode == MODE_SAVE) {
            nameEdit = EditText(this).apply {
                setTextColor(color(R.color.browser_text))
                setHintTextColor(color(R.color.browser_text_dim))
                setHint(R.string.browser_file_name)
                textSize = 14f
                inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                imeOptions = EditorInfo.IME_ACTION_DONE
                setSingleLine(true)
                setPadding(dp(14), dp(10), dp(14), dp(10))
            }
            root.addView(nameEdit, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        }

        if (mode == MODE_FOLDER || mode == MODE_SAVE) {
            confirmButton = Button(this).apply {
                setText(if (mode == MODE_SAVE) R.string.browser_save else R.string.browser_use_folder)
                setTextColor(color(R.color.window_background))
                textSize = 15f
                isAllCaps = false
                setBackgroundColor(color(R.color.browser_accent))
                setOnClickListener { confirm() }
            }
            val wrap = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, dp(52))
            wrap.setMargins(dp(12), dp(8), dp(12), dp(12))
            root.addView(confirmButton, wrap)
        }

        ViewCompat.setOnApplyWindowInsetsListener(root) { view, insets ->
            val bars = insets.getInsets(WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout())
            val ime = insets.getInsets(WindowInsetsCompat.Type.ime())
            view.updateLayoutParams<FrameLayout.LayoutParams> {
                leftMargin = bars.left
                topMargin = bars.top
                rightMargin = bars.right
                bottomMargin = max(bars.bottom, ime.bottom)
            }
            insets
        }
        return root
    }

    private fun confirm() {
        if (mode == MODE_SAVE) {
            val name = nameEdit.text.toString().trim()
            if (name.isEmpty()) {
                nameEdit.error = getString(R.string.browser_file_name)
                return
            }
            finishWith(File(current, name).path)
        } else {
            finishWith(current.path)
        }
    }

    private fun finishWith(path: String) {
        delivered = true
        Picker.deliver(path)
        finish()
    }

    override fun finish() {
        // Back, a swipe or a system teardown: the waiting engine thread must
        // never hang. A chosen path is already answered and is not cancelled.
        if (!delivered && mode != MODE_REVEAL) Picker.deliver(null)
        super.finish()
    }

    // Reopen where the last pick ended, so a second run does not walk the
    // storage tree from the top again.
    private fun navigate(directory: File) {
        if (!directory.isDirectory) return
        current = directory
        pathView.text = shortPath(directory)

        // The old folder's rows go at once; the new list arrives a frame or two
        // later instead of the UI thread standing still while the card is read.
        val token = ++listingToken
        listingInFlight = true
        entries = emptyList()
        adapter.notifyDataSetChanged()

        listExecutor.execute {
            val children = directory.listFiles()
            val listed = listEntries(children)
            runOnUiThread {
                if (token != listingToken || isFinishing || isDestroyed) return@runOnUiThread
                listingInFlight = false
                entries = listed
                adapter.notifyDataSetChanged()
                // A folder that holds nothing the browser shows leaves the
                // adapter empty, and ListView still asks it for row 0 while
                // resetting the scroll position.
                if (entries.isNotEmpty()) listView.setSelection(0)
                if (children == null) askForStorage()
            }
        }
    }

    override fun onResume() {
        super.onResume()
        // Coming back from the settings screen, the folder that could not be
        // listed before is readable now.
        if (entries.isEmpty() && !listingInFlight) navigate(current)
    }

    override fun onDestroy() {
        listingToken++
        listExecutor.shutdownNow()
        super.onDestroy()
    }

    // Without all-files access an Android 11+ phone hides every folder the
    // engine works on, and the browser has nothing to show. The prompt is the
    // same one the main screen uses.
    private fun askForStorage() {
        if (askedForStorage || Build.VERSION.SDK_INT < Build.VERSION_CODES.R) return
        if (Environment.isExternalStorageManager()) return
        askedForStorage = true
        AlertDialog.Builder(this, android.R.style.Theme_Material_Dialog_Alert)
            .setTitle(R.string.storage_permission_title)
            .setMessage(R.string.storage_permission_message)
            .setPositiveButton(R.string.storage_permission_action) { _, _ ->
                val intent = Intent(
                    Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
                    Uri.parse("package:$packageName")
                )
                try {
                    startActivity(intent)
                } catch (error: Exception) {
                    startActivity(Intent(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION))
                }
            }
            .setNegativeButton(R.string.storage_permission_cancel, null)
            .show()
    }

    private fun listEntries(children: Array<File>?): List<Entry> {
        if (children == null) return emptyList()
        val dateFormat = SimpleDateFormat("d MMM yyyy", Locale.getDefault())
        val folders = ArrayList<Entry>()
        val files = ArrayList<Entry>()
        for (child in children) {
            if (child.name.startsWith(".")) continue
            val isDirectory = child.isDirectory
            val entry = Entry(
                file = child,
                isDirectory = isDirectory,
                subtitle = if (isDirectory) getString(R.string.browser_folder) else describeFile(child, dateFormat)
            )
            if (isDirectory) {
                folders.add(entry)
                continue
            }
            when (mode) {
                MODE_FILE -> {
                    if (extensions.isEmpty() || extensions.any { child.name.lowercase(Locale.ROOT).endsWith(".$it") }) {
                        files.add(entry)
                    }
                }
                MODE_REVEAL -> files.add(entry)
            }
        }
        folders.sortBy { it.file.name.lowercase(Locale.ROOT) }
        files.sortBy { it.file.name.lowercase(Locale.ROOT) }
        return folders + files
    }

    private fun describeFile(file: File, dateFormat: SimpleDateFormat): String =
        "${dateFormat.format(Date(file.lastModified()))} · ${readableSize(file.length())}"

    private fun shortPath(directory: File): String {
        val root = Environment.getExternalStorageDirectory().path
        val path = directory.path
        return if (path == root) "/" else if (path.startsWith(root)) path.removePrefix(root) else path
    }

    private inner class EntryAdapter : BaseAdapter() {
        private val folderTint = ColorStateList.valueOf(color(R.color.browser_accent))
        private val fileTint = ColorStateList.valueOf(color(R.color.browser_text_dim))

        override fun getCount(): Int = entries.size

        override fun getItem(position: Int): Entry = entries[position]

        // Position is enough: the rows carry no stable identity, and ListView
        // asks for this even when the folder on screen is empty.
        override fun getItemId(position: Int): Long = position.toLong()

        override fun getView(position: Int, recycled: View?, parent: ViewGroup?): View {
            val row = recycled as? LinearLayout ?: buildRow()
            val entry = entries[position]
            val icon = row.getChildAt(0) as ImageView
            val texts = row.getChildAt(1) as LinearLayout
            val name = texts.getChildAt(0) as TextView
            val subtitle = texts.getChildAt(1) as TextView

            icon.setImageResource(if (entry.isDirectory) R.drawable.ic_folder else R.drawable.ic_file)
            icon.imageTintList = if (entry.isDirectory) folderTint else fileTint
            name.text = entry.file.name
            subtitle.text = entry.subtitle
            row.setOnClickListener { onEntry(entry) }
            return row
        }

        private fun buildRow(): LinearLayout {
            val row = LinearLayout(this@PathBrowserActivity).apply {
                orientation = LinearLayout.HORIZONTAL
                gravity = Gravity.CENTER_VERTICAL
                setPadding(dp(14), dp(10), dp(14), dp(10))
                isClickable = true
                setBackgroundResource(R.drawable.bg_touch_target)
            }
            row.addView(ImageView(this@PathBrowserActivity).apply {
                setPadding(0, 0, 0, 0)
            }, LinearLayout.LayoutParams(dp(24), dp(24)).apply { marginEnd = dp(14) })
            val texts = LinearLayout(this@PathBrowserActivity).apply { orientation = LinearLayout.VERTICAL }
            texts.addView(TextView(this@PathBrowserActivity).apply {
                textSize = 15f
                setTextColor(color(R.color.browser_text))
                setSingleLine(true)
                ellipsize = android.text.TextUtils.TruncateAt.MIDDLE
                typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
            })
            texts.addView(TextView(this@PathBrowserActivity).apply {
                textSize = 12f
                setTextColor(color(R.color.browser_text_dim))
                setSingleLine(true)
            })
            row.addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            return row
        }
    }

    private fun onEntry(entry: Entry) {
        when {
            entry.isDirectory -> navigate(entry.file)
            mode == MODE_FILE -> finishWith(entry.file.path)
            mode == MODE_REVEAL -> Share.openFile(this, entry.file)
        }
    }

    private fun readableSize(bytes: Long): String {
        if (bytes < 1024) return "$bytes B"
        val kb = bytes / 1024.0
        if (kb < 1024) return String.format(Locale.US, "%.0f KB", kb)
        val mb = kb / 1024.0
        return String.format(Locale.US, "%.1f MB", mb)
    }

    private fun color(id: Int): Int = getColor(id)

    private fun dp(value: Int): Int = TypedValue.applyDimension(
        TypedValue.COMPLEX_UNIT_DIP,
        value.toFloat(),
        resources.displayMetrics
    ).toInt()

    companion object {
        const val EXTRA_MODE = "mode"
        const val EXTRA_START = "start"
        const val EXTRA_NAME = "name"
        const val EXTRA_EXTENSIONS = "extensions"

        const val MODE_FOLDER = "folder"
        const val MODE_FILE = "file"
        const val MODE_SAVE = "save"
        const val MODE_REVEAL = "reveal"

        fun intent(activity: Activity, mode: String, start: String?, name: String?, extensions: Array<String>?): Intent =
            Intent(activity, PathBrowserActivity::class.java).apply {
                putExtra(EXTRA_MODE, mode)
                putExtra(EXTRA_START, start)
                putExtra(EXTRA_NAME, name)
                putExtra(EXTRA_EXTENSIONS, extensions)
            }
    }
}
