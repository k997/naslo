/*
 * Biometric unlock gate pins (naslo-awk seam ⑤): the gate ONLY unlocks
 * this device's stored credentials; the enabled flag itself lives in the
 * secure store; no enrolled hardware -> the gate cannot be armed and a
 * disarmed gate never blocks local access.
 */
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/bio/local_unlock.dart';
import 'package:naslo_mobile/src/secure/secure_store.dart';

import '../helpers/fake_unlock.dart';

void main() {
  test('disabled gate grants access without prompting', () async {
    final unlock = FakeUnlock();
    final gate = UnlockGate(unlock: unlock, secure: InMemorySecureStore());
    await expectLater(gate.grantLocalAccess(reason: 'r'), completion(isTrue));
    expect(unlock.prompts, 0);
  });

  test('arming requires enrolled biometrics (honest capability check)',
      () async {
    final gate = UnlockGate(
        unlock: FakeUnlock(available: false), secure: InMemorySecureStore());
    await expectLater(gate.setEnabled(true), throwsStateError);
    // Failed arm left the flag false: the gate stays open (never armed).
    await expectLater(gate.isEnabled(), completion(isFalse));
  });

  test('enabled gate prompts and passes only a successful local auth',
      () async {
    final unlock = FakeUnlock();
    final gate = UnlockGate(unlock: unlock, secure: InMemorySecureStore());
    await gate.setEnabled(true);

    unlock.grants = false;
    await expectLater(gate.grantLocalAccess(reason: 'vault'), completion(isFalse));
    expect(unlock.prompts, 1);
    expect(unlock.lastReason, 'vault');

    unlock.grants = true;
    await expectLater(gate.grantLocalAccess(reason: 'vault'), completion(isTrue));
  });

  test('the enabled flag lives in the SECURE store, not plain storage',
      () async {
    final secure = InMemorySecureStore();
    final gate = UnlockGate(unlock: FakeUnlock(), secure: secure);
    await gate.setEnabled(true);
    expect(secure.contains(kUnlockEnabledKey), isTrue,
        reason: 'a gate over secret access must not be downgraded to plain '
            'storage');
  });
}
