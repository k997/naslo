/*
 * The production execution-condition probes (naslo-sbzz): the OS's own
 * answers over the platform channel `dev.naslo/conditions`
 * (android/.../ExecutionConditionChannel.kt, ios/Runner/
 * ExecutionConditionBridge.swift).
 *
 * WHAT THE OS ACTUALLY ALLOWS, reported as typed facts - never a promise
 * of unlimited background execution (mobile-scope.md §3):
 *
 *  - [NativePowerStateProbe]: the system power-save observation
 *    (PowerManager.isPowerSaveMode on Android, ProcessInfo
 *    .isLowPowerModeEnabled on iOS). Observed ON pauses the queue; the
 *    pause renders as such and clears only by re-observation.
 *  - [NativeBackgroundExecutionProbe]: what THIS build can run while
 *    backgrounded. Both platforms answer `foregroundOnly`: the drain is
 *    screen-scoped (T5), no foreground service / WorkManager /
 *    BGTaskScheduler wiring ships in this build, and claiming a
 *    background window without the machinery would be a lie the queue
 *    would act on. The UI words it exactly that way.
 *
 * A MISSING channel (a graph without the platform binding) reports the
 * unbound seams - the honest absence, never a fabricated "normal".
 */
import 'package:flutter/services.dart'
    show MethodChannel, MissingPluginException, PlatformException;

import 'device_conditions.dart';

const _conditionChannel = MethodChannel('dev.naslo/conditions');

class NativePowerStateProbe implements PowerStateProbe {
  NativePowerStateProbe({MethodChannel? channel})
      : _channel = channel ?? _conditionChannel;

  final MethodChannel _channel;
  bool _unbound = false;

  @override
  Future<PowerState> inspect() async {
    if (_unbound) return const PowerState(powerSaveMode: null, unbound: true);
    try {
      final result = await _channel.invokeMapMethod<String, Object>('powerState');
      final mode = result?['powerSaveMode'] as bool?;
      if (mode == null) {
        return const PowerState(powerSaveMode: null, unbound: true);
      }
      return PowerState(powerSaveMode: mode);
    } on PlatformException {
      // A probe failure is not a power fact: the answer is `unknown`
      // (never a fabricated normal), and the binding is NOT absent - the
      // seam's `unbound` flag marks the missing platform binding only.
      return const PowerState(powerSaveMode: null, unbound: false);
    } on MissingPluginException {
      _unbound = true;
      return const PowerState(powerSaveMode: null, unbound: true);
    }
  }
}

class NativeBackgroundExecutionProbe implements BackgroundExecutionProbe {
  NativeBackgroundExecutionProbe({MethodChannel? channel})
      : _channel = channel ?? _conditionChannel;

  final MethodChannel _channel;
  bool _unbound = false;

  @override
  Future<BackgroundExecutionMode> inspect() async {
    if (_unbound) return BackgroundExecutionMode.unbound;
    try {
      final result = await _channel.invokeMapMethod<String, Object>('backgroundMode');
      final mode = switch (result?['mode']) {
        'foregroundOnly' => BackgroundExecutionMode.foregroundOnly,
        'budgetedBackground' => BackgroundExecutionMode.budgetedBackground,
        _ => BackgroundExecutionMode.foregroundOnly,
      };
      return mode;
    } on PlatformException {
      // A failed probe answers the conservative truth (foreground only);
      // the binding itself is present, so this is not `unbound`.
      return BackgroundExecutionMode.foregroundOnly;
    } on MissingPluginException {
      _unbound = true;
      return BackgroundExecutionMode.unbound;
    }
  }
}
