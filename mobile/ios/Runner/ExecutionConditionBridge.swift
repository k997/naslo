import Flutter
import Foundation

/// The OS execution-condition observations (naslo-sbzz), channel
/// `dev.naslo/conditions`: what the platform ACTUALLY allows right now,
/// reported as typed facts - never a promise of unlimited background
/// execution (mobile-scope.md §3).
///
///  - powerState: ProcessInfo.isLowPowerModeEnabled, the system's own
///    answer. The queue pauses while this is observed on.
///  - backgroundMode: the REAL background fact (naslo-qn3e): the pinned
///    background URLSession carries queued local photos inside the
///    system-granted window, so `budgetedBackground` is answered only
///    while that session actually holds in-flight tasks; every other
///    moment is `foregroundOnly`. A registration is never claimed as an
///    ability.
final class ExecutionConditionBridge: NSObject {
  private let channel: FlutterMethodChannel
  private weak var uploader: TusBackgroundUploader?

  init(controller: FlutterViewController, uploader: TusBackgroundUploader? = nil) {
    channel = FlutterMethodChannel(name: "dev.naslo/conditions", binaryMessenger: controller.binaryMessenger)
    self.uploader = uploader
    super.init()
    channel.setMethodCallHandler { [weak self] call, result in
      self?.handle(call, result: result)
    }
  }

  private func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "powerState":
      result([
        "powerSaveMode": ProcessInfo.processInfo.isLowPowerModeEnabled,
        "unbound": false,
      ])
    case "backgroundMode":
      result(["mode": backgroundMode()])
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  /// The in-flight-task fact is the only background claim this build
  /// makes; everything else is foreground-only.
  private func backgroundMode() -> String {
    guard let uploader = uploader else { return "foregroundOnly" }
    return uploader.hasInFlightTasks() ? "budgetedBackground" : "foregroundOnly"
  }
}
