package dev.naslo.naslo_mobile

import android.content.Context
import android.os.PowerManager
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel

/**
 * The OS execution-condition observations (naslo-sbzz), channel
 * `dev.naslo/conditions`: what the platform ACTUALLY allows right now,
 * reported as typed facts - never a promise of unlimited background
 * execution (mobile-scope.md §3).
 *
 *  - powerState: PowerManager.isPowerSaveMode, the system's own answer
 *    (true/false). The queue pauses while this is observed on.
 *  - backgroundMode: the REAL background fact (naslo-qn3e): the
 *    user-initiated dataSync foreground service holds the execution
 *    window while it runs, so `budgetedBackground` is answered only
 *    while that service is actually running; every other moment is
 *    `foregroundOnly`. A registration is never claimed as an ability.
 */
class ExecutionConditionChannel(
  private val context: Context,
  private val backup: PhotoBackupChannel? = null,
) {
  fun configure(flutterEngine: FlutterEngine) {
    val channel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dev.naslo/conditions")
    channel.setMethodCallHandler { call, result -> handle(call, result) }
  }

  private fun handle(call: MethodCall, result: MethodChannel.Result) {
    when (call.method) {
      "powerState" -> {
        val power = context.getSystemService(Context.POWER_SERVICE) as? PowerManager
        result.success(mapOf(
          "powerSaveMode" to (power?.isPowerSaveMode ?: false),
          "unbound" to false,
        ))
      }
      "backgroundMode" -> result.success(mapOf("mode" to backgroundMode()))
      else -> result.notImplemented()
    }
  }

  /** The service-running fact is the only background claim this build
   * makes; everything else is foreground-only. */
  private fun backgroundMode(): String =
    if (backup?.backgroundRunning() == true) "budgetedBackground" else "foregroundOnly"
}
