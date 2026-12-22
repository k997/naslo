/*
 * Plain-storage registry persistence (naslo-awk seam ③ glue). The
 * payload is non-secret NAS metadata (id/name/base URL) by the
 * registry's construction - shared_preferences is therefore the right
 * home; the vault tests pin that cookie material can never reach here.
 */
import 'package:shared_preferences/shared_preferences.dart';

import '../nas/nas_registry.dart';

class PrefsNasRegistryStore implements NasRegistryStore {
  PrefsNasRegistryStore(this._prefs);

  static const String kRegistryKey = 'nas.registry.v1';

  final SharedPreferences _prefs;

  @override
  Future<String?> load() async => _prefs.getString(kRegistryKey);

  @override
  Future<void> save(String json) async {
    // Write-after-observe: re-read the actual store state instead of
    // trusting the future's boolean.
    await _prefs.setString(kRegistryKey, json);
    final written = _prefs.getString(kRegistryKey);
    if (written != json) {
      throw StateError('nas registry: plain-store write did not stick');
    }
  }
}
