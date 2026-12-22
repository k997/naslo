/*
 * Biometric local-unlock seam (naslo-awk seam ⑤; architecture.md §11.2
 * 「生物识别只是本机解锁,不替代服务端认证」).
 *
 * Semantics, pinned by the gate tests:
 *   - unlocking grants access to THIS device's stored credentials (the
 *     secure vault) and nothing else;
 *   - the server never learns about it - every API call still carries
 *     its session cookie and every server refusal stays authoritative
 *     (an unlocked device with a revoked session still gets 401);
 *   - when the gate is disabled or no biometric hardware is enrolled,
 *     local access is NOT blocked (fail-open on LOCAL convenience is
 *     the product decision; fail-closed on SERVER authz is untouched).
 */
import '../secure/secure_store.dart';

/// Platform biometric prompt. Implementation: local_auth (see
/// local_unlock_local_auth.dart); tests use fakes.
abstract class LocalUnlock {
  /// True when the device has enrolled biometrics available.
  Future<bool> isAvailable();

  /// Shows the system biometric prompt; resolves true ONLY on a
  /// successful local authentication.
  Future<bool> authenticate(String reason);
}

/// Where the enabled flag lives (secure store - it gates secret access,
/// so it must not sit in plain storage either).
const String kUnlockEnabledKey = 'nas.unlock.enabled.v1';

/// The policy seam the app calls before touching the credential vault.
class UnlockGate {
  UnlockGate({required LocalUnlock unlock, required SecureStore secure})
      : _unlock = unlock,
        _secure = secure;

  final LocalUnlock _unlock;
  final SecureStore _secure;

  Future<bool> isEnabled() async =>
      await _secure.read(kUnlockEnabledKey) == 'true';

  Future<void> setEnabled(bool enabled) async {
    if (enabled && !await _unlock.isAvailable()) {
      throw StateError('biometric unlock: no enrolled biometrics');
    }
    await _secure.write(kUnlockEnabledKey, enabled ? 'true' : 'false');
  }

  /// Returns true when local credential access is granted. A disabled
  /// gate grants access; an enabled gate requires a successful local
  /// authentication (unavailable hardware grants access - the user
  /// could not have enabled the gate without hardware in the first
  /// place; defensive consistency, not a new decision).
  Future<bool> grantLocalAccess({required String reason}) async {
    if (!await isEnabled()) return true;
    if (!await _unlock.isAvailable()) return true;
    return _unlock.authenticate(reason);
  }
}
