/*
 * Secure storage seam ④ platform implementation - flutter_secure_storage
 * (iOS Keychain / Android Keystore-backed EncryptedSharedPreferences &
 * Tink; per the plugin's documented platform stores). This is the only
 * class in the app that hands secret bytes to a persistence backend,
 * and it implements SecureStore - the interface the vault requires.
 *
 * Keychain accessibility is first_unlock_this_device: available after
 * the first unlock following a restart, never migrates to a new device
 * (session credentials are device-local by construction).
 */
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import 'secure_store.dart';

class FlutterSecureStore implements SecureStore {
  FlutterSecureStore({FlutterSecureStorage? storage})
      : _storage = storage ??
            const FlutterSecureStorage(
              aOptions: AndroidOptions(encryptedSharedPreferences: true),
              iOptions: IOSOptions(
                accessibility: KeychainAccessibility.first_unlock_this_device,
              ),
            );

  final FlutterSecureStorage _storage;

  @override
  Future<String?> read(String key) => _storage.read(key: key);

  @override
  Future<void> write(String key, String value) async {
    await _storage.write(key: key, value: value);
    // Write-after-observe: a keychain write that silently failed would
    // otherwise resurrect as "no session" much later, unattributable.
    final written = await _storage.read(key: key);
    if (written != value) {
      throw StateError('secure store: write of $key did not persist');
    }
  }

  @override
  Future<void> delete(String key) async {
    await _storage.delete(key: key);
    if (await _storage.read(key: key) != null) {
      throw StateError('secure store: delete of $key did not stick');
    }
  }
}
