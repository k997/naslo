/*
 * NAS credential vault (naslo-awk seams ④③) - the ONLY tenant of the
 * secure store: per-instance session cookie snapshots. architecture.md
 * §11.2: 「NAS 会话凭据放系统安全存储」; the session cookie IS the
 * credential of this client (bearer-by-cookie), so after an app restart
 * the jar is rehydrated from here - and from nowhere else. Values in
 * plain storage would be a secret leak; the tests pin that the registry
 * (plain storage) never sees cookie material.
 */
import 'dart:convert';

import '../api/cookie_jar.dart';
import 'secure_store.dart';

/// The secret-backed session record for one NAS instance. Cookie
/// material serializes through StoredCookie's own JSON (single shape,
/// no duplicate projection).
class SessionCredentialRecord {
  const SessionCredentialRecord({
    required this.cookies,
    required this.savedAt,
  });

  factory SessionCredentialRecord.fromJson(Map<String, Object?> j) =>
      SessionCredentialRecord(
        cookies: (j['cookies']! as List<Object?>)
            .cast<Map<String, Object?>>()
            .map(StoredCookie.fromJson)
            .toList(),
        savedAt: DateTime.parse(j['savedAt']! as String),
      );

  final List<StoredCookie> cookies;
  final DateTime savedAt;

  /// Captures the CURRENT cookie material of [jar]. Expired/dead cookies
  /// are dropped here - a dead snapshot must not resurrect as a login.
  factory SessionCredentialRecord.capture(CookieJar jar, DateTime now) =>
      SessionCredentialRecord(
        cookies: jar.snapshot().where((c) => !c.isExpired).toList(),
        savedAt: now,
      );

  Map<String, Object?> toJson() => <String, Object?>{
        'cookies': cookies.map((c) => c.toJson()).toList(),
        'savedAt': savedAt.toIso8601String(),
      };
}

class NasCredentialVault {
  NasCredentialVault(this._secure);

  /// Vault namespace: one key per instance id. The instance id IS the
  /// isolation boundary (seam ③) - instance A can never read instance
  /// B's record because the key derivation is injective.
  static String keyFor(String instanceId) => 'nas.session.v1.$instanceId';

  final SecureStore _secure;

  Future<SessionCredentialRecord?> load(String instanceId) async {
    final raw = await _secure.read(keyFor(instanceId));
    if (raw == null || raw.isEmpty) return null;
    try {
      return SessionCredentialRecord.fromJson(
        const JsonDecoder().convert(raw) as Map<String, Object?>,
      );
    } on FormatException {
      // A corrupt record is dead evidence, not a login - honest absence
      // beats resurrecting garbage into a session.
      return null;
    }
  }

  Future<void> save(String instanceId, SessionCredentialRecord record) =>
      _secure.write(
        keyFor(instanceId),
        const JsonEncoder().convert(record.toJson()),
      );

  /// Convenience: snapshot a live jar into the vault.
  Future<void> saveJar(String instanceId, CookieJar jar) => save(
      instanceId,
      SessionCredentialRecord.capture(jar, DateTime.now().toUtc()));

  Future<void> clear(String instanceId) => _secure.delete(keyFor(instanceId));
}
