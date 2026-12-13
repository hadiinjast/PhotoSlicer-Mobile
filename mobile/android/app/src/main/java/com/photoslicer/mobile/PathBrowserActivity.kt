package com.photoslicer.mobile

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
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
    private var entries: List<File> = emptyList()
    private var delivered = false
    private var askedForStorage = false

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
        val children = directory.listFiles()
        entries = listEntries(children)
        adapter.notifyDataSetChanged()
        // A folder that holds nothing the browser shows leaves the adapter
        // empty, and ListView still asks it for row 0 while resetting the
        // scroll position.
        if (entries.isNotEmpty()) listView.setSelection(0)
        if (children == null) askForStorage()
    }

    override fun onResume() {
        super.onResume()
        // Coming back from the settings screen, the folder that could not be
        // listed before is readable now.
        if (entries.isEmpty()) navigate(current)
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

    private fun listEntries(children: Array<File>?): List<File> {
        if (children == null) return emptyList()
        val folders = ArrayList<File>()
        val files = ArrayList<File>()
        for (child in children) {
            if (child.name.startsWith(".")) continue
            if (child.isDirectory) {
                folders.add(child)
                continue
            }
            when (mode) {
                MODE_FILE -> {
                    if (extensions.isEmpty() || extensions.any { child.name.lowercase(Locale.ROOT).endsWith(".$it") }) {
                        files.add(child)
                    }
                }
                MODE_REVEAL -> files.add(child)
            }
        }
        folders.sortBy { it.name.lowercase(Locale.ROOT) }
        files.sortBy { it.name.lowercase(Locale.ROOT) }
        return folders + files
    }

    private fun shortPath(directory: File): String {
        val root = Environment.getExternalStorageDirectory().path
        val path = directory.path
        return if (path == root) "/" else if (path.startsWith(root)) path.removePrefix(root) else path
    }

    private inner class EntryAdapter : BaseAdapter() {
        private val dateFormat = SimpleDateFormat("d MMM yyyy", Locale.getDefault())

        override fun getCount(): Int = entries.size

        override fun getItem(position: Int): File = entries[position]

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

            val isFolder = entry.isDirectory
            icon.setImageResource(if (isFolder) R.drawable.ic_folder else R.drawable.ic_file)
            icon.imageTintList = android.content.res.ColorStateList.valueOf(
                color(if (isFolder) R.color.browser_accent else R.color.browser_text_dim)
            )
            name.text = entry.name
            name.setTextColor(color(R.color.browser_text))
            subtitle.text = if (isFolder) getString(R.string.browser_folder) else describeFile(entry)
            subtitle.setTextColor(color(R.color.browser_text_dim))
            subtitle.visibility = View.VISIBLE
            row.setOnClickListener { onEntry(entry) }
            return row
        }

        private fun describeFile(file: File): String = "${dateFormat.format(Date(file.lastModified()))} · ${readableSize(file.length())}"
    }

    private fun buildRow(): LinearLayout {
        val row = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(14), dp(10), dp(14), dp(10))
            isClickable = true
            setBackgroundResource(R.drawable.bg_touch_target)
        }
        row.addView(ImageView(this).apply {
            setPadding(0, 0, 0, 0)
        }, LinearLayout.LayoutParams(dp(24), dp(24)).apply { marginEnd = dp(14) })
        val texts = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        texts.addView(TextView(this).apply {
            textSize = 15f
            setSingleLine(true)
            ellipsize = android.text.TextUtils.TruncateAt.MIDDLE
            typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        })
        texts.addView(TextView(this).apply {
            textSize = 12f
            setSingleLine(true)
        })
        row.addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        return row
    }

    private fun onEntry(entry: File) {
        when {
            entry.isDirectory -> navigate(entry)
            mode == MODE_FILE -> finishWith(entry.path)
            mode == MODE_REVEAL -> Share.openFile(this, entry)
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
