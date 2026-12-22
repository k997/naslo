/*
 * Biometric seam ⑤ platform implementation over local_auth
 * (Keychain-baked Face ID / Touch ID on iOS, BiometricPrompt on
 * Android). Deliberately thin: only the [LocalUnlock] surface crosses
 * into app code, so tests never need the plugin and the platform
 * capability check stays honest (canCheckBiometrics + device auth
 * enrolled - a device with the sensor but nothing enrolled is NOT
 * available, the gate would prompt into a dead end otherwise).
 */
import 'package:local_auth/local_auth.dart';
import 'local_unlock.dart';

class LocalAuthUnlock implements LocalUnlock {
  LocalAuthUnlock({LocalAuthentication? localAuthentication})
      : _la = localAuthentication ?? LocalAuthentication();

  final LocalAuthentication _la;

  @override
  Future<bool> isAvailable() async {
    final supported = await _la.isDeviceSupported();
    if (!supported) return false;
    return _la.canCheckBiometrics;
  }

  @override
  Future<bool> authenticate(String reason) => _la.authenticate(
        localizedReason: reason,
        options: const AuthenticationOptions(
          biometricOnly: true,
          stickyAuth: true,
          useErrorDialogs: true,
        ),
      );
}
