/*
 * Plain-storage glue for the push seams (naslo-0t4.5.8). Both payloads
 * are non-secret BY CONSTRUCTION:
 *   - push registration records: {deviceId, token, label} per instance -
 *     the device token is an identifier, not a credential (§11.3);
 *   - the pending tap intent: {instanceId, notificationUid} - routing
 *     only, no content.
 * Session credentials never leave the secure vault (nas_credential_vault).
 * Write-after-observe mirrors PrefsNasRegistryStore: the write is re-read,
 * never trusted from the future's boolean.
 */
import 'package:shared_preferences/shared_preferences.dart';

import '../push/pending_tap.dart';
import '../push/push_devices.dart';

class PrefsPushRegistrationStore implements PushRegistrationStore {
  PrefsPushRegistrationStore(this._prefs);

  static const String kRegistryKey = 'nas.push.devices.v1';

  final SharedPreferences _prefs;

  @override
  Future<String?> load() async => _prefs.getString(kRegistryKey);

  @override
  Future<void> save(String json) async {
    await _prefs.setString(kRegistryKey, json);
    final written = _prefs.getString(kRegistryKey);
    if (written != json) {
      throw StateError('push registration store: write did not stick');
    }
  }
}

class PrefsPendingTapStore implements PendingTapStore {
  PrefsPendingTapStore(this._prefs);

  static const String kPendingTapKey = 'nas.push.pendingtap.v1';

  final SharedPreferences _prefs;

  @override
  Future<String?> load() async => _prefs.getString(kPendingTapKey);

  @override
  Future<void> save(String json) async {
    await _prefs.setString(kPendingTapKey, json);
    final written = _prefs.getString(kPendingTapKey);
    if (written != json) {
      throw StateError('pending tap store: write did not stick');
    }
  }
}
