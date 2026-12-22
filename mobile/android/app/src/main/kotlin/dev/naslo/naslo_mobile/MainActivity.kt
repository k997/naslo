package dev.naslo.naslo_mobile

import android.app.Activity
import android.content.ClipData
import android.content.Intent
import android.net.Uri
import android.content.pm.PackageManager
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.webkit.MimeTypeMap
import androidx.core.content.FileProvider
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.io.File
import java.util.UUID
import java.util.concurrent.Executors

class NasloFileProvider : FileProvider()

class MainActivity : FlutterActivity() {
    private lateinit var channel: MethodChannel
    private lateinit var photos: PhotoLibraryChannel
    private val worker = Executors.newSingleThreadExecutor()
    private val pending = mutableListOf<Map<String, String>>()
    private var failure: String? = null
    private var selection: MethodChannel.Result? = null
    private var cameraFile: File? = null

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        channel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dev.naslo/files")
        // naslo-vkff: the photo-library binding (MediaStore over the seam).
        photos = PhotoLibraryChannel(this)
        photos.configure(flutterEngine)
        // naslo-qn3e: the background photo-upload control channel (the
        // dataSync foreground service the conditions probe reports on).
        val backupChannel = PhotoBackupChannel(this)
        backupChannel.configure(flutterEngine)
        // naslo-sbzz: the OS execution-condition observations (power save;
        // naslo-qn3e: the background fact rides the real service state).
        ExecutionConditionChannel(this, backupChannel).configure(flutterEngine)
        channel.setMethodCallHandler { call, result ->
            when (call.method) {
                "drain" -> {
                    val error = failure
                    if (error != null) {
                        failure = null
                        result.error("FILES_IMPORT_FAILED", error, null)
                        channel.invokeMethod("incomingChanged", null)
                    } else {
                        result.success(pending.toList())
                        pending.clear()
                    }
                }
                "pick", "capture" -> select(call.method == "capture", result)
                "open", "share" -> {
                    try {
                        val path = call.argument<String>("path") ?: error("missing path")
                        val file = File(path).canonicalFile
                        // Expose only completed downloads, never vault/cache/index files.
                        val docs = File(filesDir, "../app_flutter/naslo").canonicalFile
                        val relative = file.relativeTo(docs).invariantSeparatorsPath.split('/')
                        require(relative.size == 3 && relative[0] != ".." &&
                            relative[1] == "downloads" && !relative[2].endsWith(".part") && file.isFile)
                        val uri = FileProvider.getUriForFile(this, "$packageName.files", file)
                        val type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(
                            file.extension.lowercase()) ?: "application/octet-stream"
                        val share = call.method == "share"
                        val intent = Intent(if (share) Intent.ACTION_SEND else Intent.ACTION_VIEW)
                        if (share) {
                            intent.type = type
                            intent.putExtra(Intent.EXTRA_STREAM, uri)
                        } else intent.setDataAndType(uri, type)
                        intent.clipData = ClipData.newRawUri("Naslo file", uri)
                        intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                        startActivity(Intent.createChooser(intent, null))
                        result.success(null)
                    } catch (e: Exception) {
                        result.error("FILES_PRESENT_FAILED", e.message, null)
                    }
                }
                else -> result.notImplemented()
            }
        }
        receive(intent)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        receive(intent)
    }

    /** The photo-library permission dialog's answer (naslo-vkff): the
     * channel re-reads the OS state - the answer itself is never cached. */
    override fun onRequestPermissionsResult(
        requestCode: Int,
        permissions: Array<out String>,
        grantResults: IntArray,
    ) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode != PhotoLibraryChannel.PERMISSION_REQUEST) return
        photos.onPermissionAnswer(
            permissions.indices.associate { i ->
                permissions[i] to (grantResults.getOrNull(i) ==
                    PackageManager.PERMISSION_GRANTED)
            },
        )
    }

    @Suppress("DEPRECATION")
    private fun receive(intent: Intent?) {
        if (intent?.action != Intent.ACTION_SEND) return
        val uri = try {
            intent.getParcelableExtra<android.os.Parcelable>(Intent.EXTRA_STREAM) as? Uri
        } catch (_: Exception) { null }
        // Consume the activity intent once; returning from a picker cannot replay it.
        intent.action = null
        if (uri == null || uri.scheme != "content" || uri.authority == "$packageName.files") {
            failure = "shared stream must be a readable content URI"
            channel.invokeMethod("incomingChanged", null)
            return
        }
        materialize(uri, null)
    }

    private fun materialize(uri: Uri, result: MethodChannel.Result?) {
        worker.execute {
            var dest: File? = null
            try {
                val display = contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME),
                    null, null, null)?.use { cursor ->
                    if (cursor.moveToFirst()) cursor.getString(0) else null
                } ?: "shared-file"
                val directory = File(filesDir, "incoming/${UUID.randomUUID()}")
                check(directory.mkdirs())
                val copied = File(directory, "payload")
                dest = copied
                contentResolver.openInputStream(uri)?.use { input ->
                    val bytes = copied.outputStream().use { input.copyTo(it) }
                    check(copied.length() == bytes) { "file copy was not observed" }
                } ?: error("stream is unreadable")
                val item = mapOf("path" to copied.absolutePath, "displayName" to display)
                runOnUiThread {
                    if (result != null) result.success(item) else {
                        pending.add(item)
                        channel.invokeMethod("incomingChanged", null)
                    }
                }
            } catch (e: Exception) {
                dest?.delete()
                runOnUiThread {
                    if (result != null) result.error("FILES_IMPORT_FAILED", e.message, null)
                    else {
                        failure = e.message ?: "stream import failed"
                        channel.invokeMethod("incomingChanged", null)
                    }
                }
            }
        }
    }

    private fun select(camera: Boolean, result: MethodChannel.Result) {
        if (selection != null) {
            result.error("FILES_BUSY", "another picker is open", null)
            return
        }
        selection = result
        try {
            val intent = if (camera) {
                val directory = File(filesDir, "incoming/${UUID.randomUUID()}")
                check(directory.mkdirs())
                val file = File(directory, "camera.jpg")
                cameraFile = file
                val uri = FileProvider.getUriForFile(this, "$packageName.files", file)
                Intent(MediaStore.ACTION_IMAGE_CAPTURE).apply {
                    putExtra(MediaStore.EXTRA_OUTPUT, uri)
                    clipData = ClipData.newRawUri("Naslo camera", uri)
                    addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION)
                }
            } else Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                addCategory(Intent.CATEGORY_OPENABLE)
                type = "*/*"
            }
            startActivityForResult(intent, if (camera) 4102 else 4101)
        } catch (e: Exception) {
            selection = null
            result.error("FILES_PICKER_UNAVAILABLE", e.message, null)
        }
    }

    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != 4101 && requestCode != 4102) return
        val result = selection ?: return
        selection = null
        if (resultCode != Activity.RESULT_OK) {
            cameraFile?.delete()
            cameraFile = null
            result.success(null)
        } else if (requestCode == 4102) {
            val file = cameraFile
            cameraFile = null
            if (file != null && file.isFile && file.length() > 0)
                result.success(mapOf("path" to file.absolutePath, "displayName" to "camera.jpg"))
            else result.error("FILES_CAPTURE_FAILED", "camera returned no readable image", null)
        } else {
            val uri = data?.data
            if (uri != null && uri.scheme == "content") materialize(uri, result)
            else result.error("FILES_IMPORT_FAILED", "picker returned no readable stream", null)
        }
    }
}
