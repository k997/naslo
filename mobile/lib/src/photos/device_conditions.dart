/*
 * Execution-condition seams (naslo-0t4.5.6, T5) - the honest-presentation
 * half of the queue: WHAT THE OS ACTUALLY ALLOWS, reported as typed
 * facts, never a promise of unlimited background execution
 * (mobile-scope.md §3: "平台能力仍受 iOS/Android 生命周期与权限约束,
 * 不能承诺后台无限运行").
 *
 *   BackgroundExecutionProbe - what the platform offers for the backup
 *     work right now. unbound  = this build integrates no platform
 *     background machinery (the shipped composition; Android foreground
 *     service / WorkManager and iOS BGTaskScheduler are the README
 *     real-device legs). foregroundOnly = bound, but the OS caps the work
 *     at foreground/runtime-budget execution. budgetedBackground = a
 *     real (budget-limited) background window exists - STILL not
 *     unlimited; the UI words it exactly that way.
 *
 *   PowerStateProbe - the OS power-save state, tri-state: true (on),
 *     false (off), null (UNKNOWN - binding absent). The queue PAUSES
 *     while power save is observed on, and the pause renders as such;
 *     an unbound probe keeps the queue running but renders "unknown",
 *     never a fabricated "normal".
 *
 * Both ship unbound by default (typed facts, zero platform calls); the
 * production bindings are the real-device legs (README).
 */
import 'package:flutter/foundation.dart';

enum BackgroundExecutionMode {
  /// No platform binding in this build: foreground work only, a process
  /// death or backgrounding suspends the queue (rows persist and resume).
  unbound,

  /// Bound, but the OS restricts execution to the foreground / runtime
  /// budget (e.g. iOS BGAppRefresh-quota world, Android without a
  /// foreground service).
  foregroundOnly,

  /// A real background window exists (Android foreground service /
  /// WorkManager, iOS BGProcessingTask) - budget-limited, never
  /// unlimited.
  budgetedBackground,
}

abstract class BackgroundExecutionProbe {
  Future<BackgroundExecutionMode> inspect();
}

class UnboundBackgroundExecutionProbe implements BackgroundExecutionProbe {
  const UnboundBackgroundExecutionProbe();

  @override
  Future<BackgroundExecutionMode> inspect() async =>
      BackgroundExecutionMode.unbound;
}

/// The OS power-save observation. [powerSaveMode] true/false/null
/// (null = unknown, binding absent); [unbound] marks the absent binding
/// so the UI can say WHICH absence it is presenting.
class PowerState {
  const PowerState({required this.powerSaveMode, this.unbound = false});

  final bool? powerSaveMode;
  final bool unbound;
}

abstract class PowerStateProbe {
  Future<PowerState> inspect();
}

class UnboundPowerStateProbe implements PowerStateProbe {
  const UnboundPowerStateProbe();

  @override
  Future<PowerState> inspect() async =>
      const PowerState(powerSaveMode: null, unbound: true);
}

/// Test/host fake with settable facts.
class FakePowerStateProbe implements PowerStateProbe {
  FakePowerStateProbe({this.state = const PowerState(powerSaveMode: false)});

  PowerState state;

  @override
  Future<PowerState> inspect() async => state;
}

/// Test/host fake with settable facts.
class FakeBackgroundExecutionProbe implements BackgroundExecutionProbe {
  FakeBackgroundExecutionProbe({this.mode = BackgroundExecutionMode.unbound});

  BackgroundExecutionMode mode;

  @override
  Future<BackgroundExecutionMode> inspect() async => mode;
}

/// The runner's pause vocabulary (what the UI renders, verbatim reasons).
enum PhotoQueuePause {
  none,

  /// The user paused; only the user resumes.
  user,

  /// The OS power-save state is OBSERVED on; clears by re-observation.
  powerSaver,

  /// The app left the foreground: the leg stopped at the server frontier
  /// (keep mode) and the rows stay queued with their anchors. Clears on
  /// the next foreground drain.
  backgrounded,
}

/// ChangeNotifier so the screen can render the pause reason live.
class ExecutionConditions extends ChangeNotifier {
  ExecutionConditions({
    required this.background,
    required this.power,
  });

  BackgroundExecutionMode background;
  PowerState power;

  /// true while the OS power-save state is OBSERVED on (not unknown).
  bool get powerSaveObserved => power.powerSaveMode == true;

  void update({BackgroundExecutionMode? background, PowerState? power}) {
    if (background != null) this.background = background;
    if (power != null) this.power = power;
    notifyListeners();
  }
}
