package dev.naslo.naslo_mobile

import android.Manifest
import android.app.Activity
import android.content.ContentResolver
import android.content.ContentUris
import android.content.ContentValues
import android.content.Intent
import android.content.pm.PackageManager
import android.database.Cursor
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.MediaStore
import androidx.core.content.ContextCompat
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.io.File
import java.io.FileOutputStream
import java.util.UUID

/**
 * The native photo-library binding (naslo-vkff), channel `dev.naslo/photos`.
 *
 * Speaks the seam's vocabulary only: an access observation, albums, one
 * page of assets per album (opaque MediaStore ids + display anchors), and
 * materialization of the ORIGINAL bytes into the caller's scratch
 * directory. Nothing here knows about NAS, sessions, or uploads.
 *
 * ACCESS IS REPORTED, NEVER ASSUMED:
 *  - API 34+ READ_MEDIA_VISUAL_USER_SELECTED granted without the full
 *    READ_MEDIA_IMAGES/VIDEO pair = `limited` (the "select photos"
 *    subset); the full pair = `granted`; both absent = `denied`;
 *  - API 33+ the image/video pair governs; API <=32 READ_EXTERNAL_STORAGE
 *    governs (no partial state exists there);
 *  - `prompt` = never requested: the Dart side calls requestAccess, which
 *    launches the system dialog; the answer is re-read from the OS (never
 *    cached across process death).
 *
 * Materialization copies through ContentResolver streams: the library
 * resource is NEVER treated as a directly readable file path (scoped
 * storage), so every upload materializes fresh and the copy is
 * scratch-grade.
 */
class PhotoLibraryChannel(private val activity: Activity) {
  private lateinit var channel: MethodChannel
  private var pendingResult: MethodChannel.Result? = null

  fun configure(flutterEngine: io.flutter.embedding.engine.FlutterEngine) {
    channel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dev.naslo/photos")
    channel.setMethodCallHandler { call, result -> handle(call, result) }
  }

  /// The permission dialog's answer lands here (MainActivity forwards
  /// onRequestPermissionsResult - FlutterActivity exposes no
  /// activityResultRegistry). The state is then re-read from the OS:
  /// the answer itself is never cached.
  fun onPermissionAnswer(grants: Map<String, Boolean>) {
    requestedOnce = true
    val result = pendingResult ?: return
    pendingResult = null
    result.success(mapOf("state" to observedAccess()))
  }

  private fun handle(call: MethodCall, result: MethodChannel.Result) {
    when (call.method) {
      "access" -> result.success(mapOf("state" to observedAccess()))
      "requestAccess" -> requestAccess(result)
      "albums" -> albums(result)
      "assets" -> assets(call, result)
      "materialize" -> materialize(call, result)
      "release" -> {
        val path = call.argument<String>("path")
        if (path != null) {
          val file = File(path)
          if (file.isFile) file.delete()
        }
        result.success(null)
      }
      else -> result.notImplemented()
    }
  }

  /* -------------------------------------------------------------- access */

  private val readPermissions: Array<String>
    get() = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
      arrayOf(
        Manifest.permission.READ_MEDIA_IMAGES,
        Manifest.permission.READ_MEDIA_VIDEO,
      )
    } else {
      arrayOf(Manifest.permission.READ_EXTERNAL_STORAGE)
    }

  private val partialPermission: String?
    get() = if (Build.VERSION.SDK_INT >= 34) {
      Manifest.permission.READ_MEDIA_VISUAL_USER_SELECTED
    } else {
      null
    }

  private fun granted(permission: String): Boolean? =
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) {
      // Pre-runtime-permission platforms grant at install time.
      true
    } else {
      ContextCompat.checkSelfPermission(activity, permission) ==
        PackageManager.PERMISSION_GRANTED
    }

  /** True once this process saw a permission dialog answered (a denial
   * that was never asked about is `prompt`, not `denied`). */
  private var requestedOnce = false

  /** The OS-observed access state, never a cached guess. */
  private fun observedAccess(): String {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
      val images = granted(Manifest.permission.READ_MEDIA_IMAGES) == true
      val video = granted(Manifest.permission.READ_MEDIA_VIDEO) == true
      if (images && video) return "granted"
      val partial = partialPermission
      if (partial != null && granted(partial) == true) return "limited"
      if (images || video) return "limited"
      return if (requestedOnce) "denied" else "prompt"
    }
    return when (granted(Manifest.permission.READ_EXTERNAL_STORAGE)) {
      true -> "granted"
      else -> if (requestedOnce) "denied" else "prompt"
    }
  }

  private fun requestAccess(result: MethodChannel.Result) {
    if (pendingResult != null) {
      result.error("PHOTO_BUSY", "another permission request is open", null)
      return
    }
    val needed = buildList {
      addAll(readPermissions)
      partialPermission?.let { add(it) }
    }.filter { granted(it) != true }
    if (needed.isEmpty() || Build.VERSION.SDK_INT < Build.VERSION_CODES.M) {
      requestedOnce = true
      result.success(mapOf("state" to observedAccess()))
      return
    }
    pendingResult = result
    try {
      activity.requestPermissions(needed.toTypedArray(), PERMISSION_REQUEST)
    } catch (e: Exception) {
      pendingResult = null
      result.error("PHOTO_PERMISSION_UNAVAILABLE", e.message, null)
    }
  }

  /* ------------------------------------------------------------- listing */

  private fun albums(result: MethodChannel.Result) {
    if (!ensureReadAccess(result)) return
    val albums = linkedMapOf<String, MutableList<Long>>() // bucket id -> asset ids
    val names = mutableMapOf<String, String>()
    queryAllAssets { id, bucketId, bucketName, _, _, _ ->
      if (bucketId != null && bucketName != null) {
        albums.getOrPut(bucketId) { mutableListOf() }.add(id)
        names[bucketId] = bucketName
      }
    }
    result.success(albums.entries.map { (bucketId, ids) ->
      mapOf(
        "id" to bucketId,
        "name" to (names[bucketId] ?: bucketId),
        "assetCount" to ids.size,
      )
    })
  }

  private fun assets(call: MethodCall, result: MethodChannel.Result) {
    if (!ensureReadAccess(result)) return
    val albumId = call.argument<String>("albumId") ?: run {
      result.error("PHOTO_BAD_ARGS", "albumId required", null)
      return
    }
    val offset = (call.argument<Number>("offset")?.toInt()) ?: 0
    val limit = (call.argument<Number>("limit")?.toInt()) ?: 0
    val rows = mutableListOf<Map<String, Any?>>()
    queryAllAssets(
      bucketId = if (albumId == ALL_ALBUMS) null else albumId,
      offset = offset,
      limit = limit,
    ) { id, _, _, fileName, size, modified ->
      rows.add(
        mapOf(
          "id" to id.toString(),
          "fileName" to (fileName ?: ""),
          "byteSize" to (size ?: 0L),
          "modifiedAtMs" to (modified ?: 0L) * 1000,
        ),
      )
    }
    result.success(rows)
  }

  private inline fun ensureReadAccess(result: MethodChannel.Result): Boolean {
    if (observedAccess() == "denied" || observedAccess() == "prompt") {
      result.error("ACCESS_DENIED", "photo library access not granted", null)
      return false
    }
    return true
  }

  /** Newest-first walk over the external image+video store, optionally
   * filtered to one bucket, with SQL-level paging (a library of tens of
   * thousands must never load whole). Paging rides the documented
   * QUERY_ARG_LIMIT/QUERY_ARG_OFFSET bundle: a raw "LIMIT n OFFSET m"
   * clause in sortOrder is rejected by newer MediaProviders ("Invalid
   * token LIMIT", naslo-x4ug-类实机竖切) — the bundle form is the
   * provider-honored contract. */
  private inline fun queryAllAssets(
    bucketId: String? = null,
    offset: Int = 0,
    limit: Int = 0,
    crossinline onRow: (
      id: Long,
      bucketId: String?,
      bucketName: String?,
      fileName: String?,
      size: Long?,
      dateModified: Long?,
    ) -> Unit,
  ) {
    val projection = arrayOf(
      MediaStore.MediaColumns._ID,
      MediaStore.MediaColumns.BUCKET_ID,
      MediaStore.MediaColumns.BUCKET_DISPLAY_NAME,
      MediaStore.MediaColumns.DISPLAY_NAME,
      MediaStore.MediaColumns.SIZE,
      MediaStore.MediaColumns.DATE_MODIFIED,
    )
    val selection = buildString {
      append("${MediaStore.Files.FileColumns.MEDIA_TYPE} IN (?, ?)")
      if (bucketId != null) append(" AND ${MediaStore.Files.FileColumns.BUCKET_ID} = ?")
    }
    val args = buildList {
      add(MediaStore.Files.FileColumns.MEDIA_TYPE_IMAGE.toString())
      add(MediaStore.Files.FileColumns.MEDIA_TYPE_VIDEO.toString())
      if (bucketId != null) add(bucketId)
    }.toTypedArray()
    val query = Bundle().apply {
      putString(
        ContentResolver.QUERY_ARG_SQL_SELECTION,
        selection,
      )
      putStringArray(ContentResolver.QUERY_ARG_SQL_SELECTION_ARGS, args)
      putString(
        ContentResolver.QUERY_ARG_SQL_SORT_ORDER,
        "${MediaStore.MediaColumns.DATE_MODIFIED} DESC",
      )
      if (limit > 0) {
        putInt(ContentResolver.QUERY_ARG_LIMIT, limit)
        putInt(ContentResolver.QUERY_ARG_OFFSET, offset)
      }
    }
    val cursor: Cursor? = activity.contentResolver.query(
      MediaStore.Files.getContentUri(MediaStore.VOLUME_EXTERNAL),
      projection,
      query,
      null,
    )
    cursor?.use {
      val idCol = it.getColumnIndexOrThrow(MediaStore.MediaColumns._ID)
      val bucketCol = it.getColumnIndex(MediaStore.MediaColumns.BUCKET_ID)
      val bucketNameCol = it.getColumnIndex(MediaStore.MediaColumns.BUCKET_DISPLAY_NAME)
      val nameCol = it.getColumnIndex(MediaStore.MediaColumns.DISPLAY_NAME)
      val sizeCol = it.getColumnIndex(MediaStore.MediaColumns.SIZE)
      val dateCol = it.getColumnIndex(MediaStore.MediaColumns.DATE_MODIFIED)
      while (it.moveToNext()) {
        onRow(
          it.getLong(idCol),
          if (bucketCol >= 0) it.getString(bucketCol) else null,
          if (bucketNameCol >= 0) it.getString(bucketNameCol) else null,
          if (nameCol >= 0) it.getString(nameCol) else null,
          if (sizeCol >= 0 && !it.isNull(sizeCol)) it.getLong(sizeCol) else null,
          if (dateCol >= 0 && !it.isNull(dateCol)) it.getLong(dateCol) else null,
        )
      }
    }
  }

  /* --------------------------------------------------------- materialize */

  private fun materialize(call: MethodCall, result: MethodChannel.Result) {
    val assetId = call.argument<String>("assetId") ?: run {
      result.error("PHOTO_BAD_ARGS", "assetId required", null)
      return
    }
    val scratchDir = call.argument<String>("scratchDir") ?: run {
      result.error("PHOTO_BAD_ARGS", "scratchDir required", null)
      return
    }
    val id = assetId.toLongOrNull() ?: run {
      result.error("ASSET_MISSING", "not a media store id", null)
      return
    }
    if (observedAccess() == "denied" || observedAccess() == "prompt") {
      result.error("ACCESS_DENIED", "photo library access not granted", null)
      return
    }
    val uri = resolveUri(id) ?: run {
      result.error("ASSET_MISSING", "the library no longer resolves this asset", null)
      return
    }
    val displayName = queryDisplayName(uri) ?: "photo-$id"
    val directory = File(scratchDir).apply { mkdirs() }
    val dest = File(directory, "$id-$displayName")
    try {
      activity.contentResolver.openInputStream(uri)?.use { input ->
        FileOutputStream(dest).use { output -> input.copyTo(output) }
      } ?: error("stream unreadable")
      if (dest.length() == 0L) error("materialized copy is empty")
      result.success(mapOf("path" to dest.absolutePath))
    } catch (e: Exception) {
      dest.delete()
      result.error("ASSET_MISSING", e.message ?: "materialization failed", null)
    }
  }

  /** MediaStore dispatches by collection: the same id can live in images
   * or video, so both are probed (the listing face records the type but
   * the seam's asset id stays opaque by design). */
  private fun resolveUri(id: Long): Uri? {
    val candidates = listOf(
      MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
      MediaStore.Video.Media.EXTERNAL_CONTENT_URI,
    )
    for (base in candidates) {
      val uri = ContentUris.withAppendedId(base, id)
      try {
        activity.contentResolver.openAssetFileDescriptor(uri, "r")?.use { return uri }
      } catch (_: Exception) {
        // Not in this collection (or unreadable): probe the next one.
      }
    }
    return null
  }

  private fun queryDisplayName(uri: Uri): String? =
    activity.contentResolver.query(uri, arrayOf(MediaStore.MediaColumns.DISPLAY_NAME), null, null, null)
      ?.use { cursor -> if (cursor.moveToFirst()) cursor.getString(0) else null }

  companion object {
    /** The synthetic "every album" selector value the Dart face offers. */
    const val ALL_ALBUMS = "__all__"

    /** The permission dialog's request code (MainActivity forwards the
     * answer back here). */
    const val PERMISSION_REQUEST = 7301
  }
}
