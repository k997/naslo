/*
 * Secure storage seam (naslo-awk seam ④) - the interface every secret
 * MUST flow through. Implementations: FlutterSecureStore
 * (secure_store_flutter.dart: Keychain/Keystore via
 * flutter_secure_storage) and InMemorySecureStore (tests only). Plain
 * storage (shared_preferences/files) is BY CONSTRUCTION unable to hold
 * secrets: nothing that handles secret values ever receives a plain
 * store (pinned by the vault tests).
 */
abstract class SecureStore {
  Future<String?> read(String key);

  Future<void> write(String key, String value);

  Future<void> delete(String key);
}

/// Test/double implementation. NOT a persistence backend: values die
/// with the process, exactly like an empty keychain.
class InMemorySecureStore implements SecureStore {
  final Map<String, String> _values = <String, String>{};

  /// Test observation hook: the raw key set (secret hygiene pins assert
  /// WHAT KIND of key ever landed here).
  Map<String, String> get values => Map.unmodifiable(_values);

  @override
  Future<String?> read(String key) async => _values[key];

  @override
  Future<void> write(String key, String value) async => _values[key] = value;

  @override
  Future<void> delete(String key) async => _values.remove(key);

  bool contains(String key) => _values.containsKey(key);
}
