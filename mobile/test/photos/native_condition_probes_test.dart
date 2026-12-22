/*
 * The execution-condition probes' wire contract (naslo-sbzz) over a
 * mocked `dev.naslo/conditions` channel - WHAT THE OS ACTUALLY ALLOWS,
 * as typed facts:
 *
 *  - power save true/false is the system's own answer; a probe failure
 *    or a missing channel is `unknown` (never a fabricated normal);
 *  - the background mode maps to the seam vocabulary; a missing channel
 *    is `unbound` (the honest absence);
 *  - neither probe ever throws - a probe failure is not a capability
 *    fact.
 */
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/photos/device_conditions.dart';
import 'package:naslo_mobile/src/photos/native_condition_probes.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const channel = MethodChannel('test/naslo/conditions');
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  tearDown(() => messenger.setMockMethodCallHandler(channel, null));

  void bind(Future<Object?> Function(MethodCall call) handler) {
    messenger.setMockMethodCallHandler(channel, handler);
  }

  test('power save is the system answer, tri-state', () async {
    bind((call) async =>
        call.method == 'powerState' ? {'powerSaveMode': true} : null);
    final probe = NativePowerStateProbe(channel: channel);
    final state = await probe.inspect();
    expect(state.powerSaveMode, isTrue);
    expect(state.unbound, isFalse);

    bind((call) async =>
        call.method == 'powerState' ? {'powerSaveMode': false} : null);
    expect((await probe.inspect()).powerSaveMode, isFalse);
  });

  test('a probe failure is not a power fact: unknown, never fabricated',
      () async {
    bind((call) async => throw PlatformException(
          code: 'CONDITIONS_UNAVAILABLE',
          message: 'power service gone',
        ));
    final state = await NativePowerStateProbe(channel: channel).inspect();
    expect(state.powerSaveMode, isNull);
    expect(state.unbound, isFalse);
  });

  test('a missing channel is the unbound seam', () async {
    final probe = NativePowerStateProbe(channel: channel);
    final state = await probe.inspect();
    expect(state.powerSaveMode, isNull);
    expect(state.unbound, isTrue);

    final background =
        await NativeBackgroundExecutionProbe(channel: channel).inspect();
    expect(background, BackgroundExecutionMode.unbound);
  });

  test('the background mode maps to the seam vocabulary', () async {
    bind((call) async =>
        call.method == 'backgroundMode' ? {'mode': 'foregroundOnly'} : null);
    expect(
      await NativeBackgroundExecutionProbe(channel: channel).inspect(),
      BackgroundExecutionMode.foregroundOnly,
    );

    bind((call) async =>
        call.method == 'backgroundMode' ? {'mode': 'budgetedBackground'} : null);
    expect(
      await NativeBackgroundExecutionProbe(channel: channel).inspect(),
      BackgroundExecutionMode.budgetedBackground,
    );
  });

  test('a background-mode probe failure answers foregroundOnly (never a '
      'background promise)', () async {
    bind((call) async => throw PlatformException(
          code: 'CONDITIONS_UNAVAILABLE',
          message: 'no answer',
        ));
    expect(
      await NativeBackgroundExecutionProbe(channel: channel).inspect(),
      BackgroundExecutionMode.foregroundOnly,
    );
  });
}
