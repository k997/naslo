package dev.naslo.naslo_mobile

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Service
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat

/**
 * Real background photo upload (naslo-qn3e): a user-initiated foreground
 * service of type dataSync that keeps the process alive while the
 * Flutter-side queue drains.
 *
 * The service is deliberately thin: the queue facts stay in the Dart
 * PhotoBackupStore (one queue, one engine - no parallel consumer), and
 * this service only supplies the OS-granted execution window (process
 * priority + a visible progress notification). The Dart coordinator
 * drives the drain and reports progress over the channel; when the queue
 * is empty (or the user stops) the service stops itself.
 *
 * Lifecycle discipline (Android 14+):
 *   - the run is USER-INITIATED: `start` is only accepted while the app
 *     holds a visible session (the channel refuses otherwise), so the
 *     dataSync FGS start exemption applies - never a BOOT_COMPLETED or
 *     other illegal start;
 *   - API 34+ declares FOREGROUND_SERVICE_TYPE_DATA_SYNC at start time;
 *   - stopping the service never deletes the queue: the rows and their
 *     server-side TUS anchors stay, and the next window resumes them.
 */
class BackupUploadService : Service() {
  private var done = 0
  private var total = 0

  override fun onCreate() {
    super.onCreate()
    createChannel()
    BackupUploadServiceHolder.attach(this)
  }

  override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
    when (intent?.action) {
      ACTION_STOP -> {
        stopSelf()
        return START_NOT_STICKY
      }
      else -> {
        done = intent?.getIntExtra(EXTRA_DONE, 0) ?: 0
        total = intent?.getIntExtra(EXTRA_TOTAL, 0) ?: 0
        startForeground()
      }
    }
    return START_NOT_STICKY
  }

  private fun startForeground() {
    val notification = buildNotification()
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
      startForeground(NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
    } else {
      startForeground(NOTIFICATION_ID, notification)
    }
  }

  /** The Dart coordinator's progress observation (the notification is the
   * user-visible truth of the run; the queue facts stay in Dart). */
  fun reportProgress(done: Int, total: Int) {
    this.done = done
    this.total = total
    val manager = getSystemService(NotificationManager::class.java) ?: return
    manager.notify(NOTIFICATION_ID, buildNotification())
  }

  private fun buildNotification(): Notification {
    val text = if (total > 0) "$done / $total" else "$done"
    return NotificationCompat.Builder(this, CHANNEL_ID)
      .setContentTitle(getString(R.string.backup_upload_title))
      .setContentText(text)
      .setSmallIcon(android.R.drawable.stat_sys_upload)
      .setOngoing(true)
      .setOnlyAlertOnce(true)
      .build()
  }

  private fun createChannel() {
    val manager = getSystemService(NotificationManager::class.java) ?: return
    val channel = NotificationChannel(
      CHANNEL_ID,
      getString(R.string.backup_upload_channel),
      NotificationManager.IMPORTANCE_LOW,
    )
    manager.createNotificationChannel(channel)
  }

  override fun onDestroy() {
    BackupUploadServiceHolder.detach(this)
    super.onDestroy()
  }

  override fun onBind(intent: Intent?): IBinder? = null

  companion object {
    const val CHANNEL_ID = "naslo-photo-backup"
    const val NOTIFICATION_ID = 4721
    const val ACTION_STOP = "dev.naslo.photos-backup.STOP"
    const val EXTRA_DONE = "done"
    const val EXTRA_TOTAL = "total"
  }
}
