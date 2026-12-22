package dev.naslo.naslo_mobile

import android.app.ForegroundServiceStartNotAllowedException
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.content.ContextCompat
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel

/**
 * The background photo-upload control channel (naslo-qn3e), channel
 * `dev.naslo/photos-backup`: arms/observes the REAL background mechanism
 * (the dataSync foreground service) and carries the progress observation
 * between the platform and the Dart coordinator.
 *
 * The channel never carries queue facts or credentials: the Dart side
 * owns the queue (one store, one engine) and the session (rehydrated
 * from the vault, probed alive before any leg). What crosses the channel
 * is the execution-window fact (accepted/refused) and the progress
 * observation (done/total for the notification).
 *
 * `start` is user-initiated by construction: the Dart coordinator only
 * asks for it while a live session exists (the user armed the run), and
 * the platform's own exemptions cover a dataSync FGS started from a
 * visible app. A platform refusal (Android 14+ start restriction, missing
 * permission, missing plugin) is the typed answer - never a fabricated
 * acceptance.
 */
class PhotoBackupChannel(private val activity: MainActivity) {
  private var channel: MethodChannel? = null
  private var running = false

  fun configure(flutterEngine: FlutterEngine) {
    val ch = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dev.naslo/photos-backup")
    channel = ch
    ch.setMethodCallHandler { call, result -> handle(call, result) }
  }

  private fun handle(call: MethodCall, result: MethodChannel.Result) {
    when (call.method) {
      "start" -> start(result)
      "stop" -> {
        stop()
        result.success(null)
      }
      "progress" -> {
        val done = (call.argument<Number>("done") ?: 0).toInt()
        val total = (call.argument<Number>("total") ?: 0).toInt()
        if (running) {
          ContextCompat.getSystemService(activity, android.app.NotificationManager::class.java)
          BackupUploadServiceHolder.report(done, total)
        }
        result.success(null)
      }
      else -> result.notImplemented()
    }
  }

  private fun start(result: MethodChannel.Result) {
    if (running) {
      result.success(true)
      return
    }
    val permission = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
      android.Manifest.permission.POST_NOTIFICATIONS
    } else {
      null
    }
    if (permission != null &&
      ContextCompat.checkSelfPermission(activity, permission) != PackageManager.PERMISSION_GRANTED
    ) {
      // The progress notification is the FGS's user-visible contract: a
      // run without it would be invisible work - refuse typed instead.
      result.error(
        "BACKUP_NOTIFICATION_DENIED",
        "photo backup in the background needs the notification permission",
        null,
      )
      return
    }
    val intent = Intent(activity, BackupUploadService::class.java)
    try {
      ContextCompat.startForegroundService(activity, intent)
      running = true
      result.success(true)
    } catch (e: Exception) {
      // Android 14+ start restrictions and any other platform refusal are
      // the typed answer - the queue stays foreground-only, honestly.
      val code = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S &&
        e is ForegroundServiceStartNotAllowedException
      ) {
        "BACKUP_START_NOT_ALLOWED"
      } else {
        "BACKUP_START_FAILED"
      }
      result.error(code, e.message ?: "the platform refused the background run", null)
    }
  }

  private fun stop() {
    if (!running) return
    activity.stopService(Intent(activity, BackupUploadService::class.java))
    running = false
  }

  /** The service's own stop (task removed / queue drained) clears the
   * local fact so a later `backgroundMode` answer is honest. */
  fun onServiceStopped() {
    running = false
  }

  /** The real background fact for the conditions probe: the mechanism is
   * accepted only while the service actually runs. */
  fun backgroundRunning(): Boolean = running

  fun dispose() {
    channel?.setMethodCallHandler(null)
    channel = null
  }
}

/** The live service handle for progress reports (the service registers
 * itself while running; the channel reports through it). */
object BackupUploadServiceHolder {
  private var service: BackupUploadService? = null

  fun attach(service: BackupUploadService) {
    this.service = service
  }

  fun detach(service: BackupUploadService) {
    if (this.service === service) this.service = null
  }

  fun report(done: Int, total: Int) {
    service?.reportProgress(done, total)
  }
}
