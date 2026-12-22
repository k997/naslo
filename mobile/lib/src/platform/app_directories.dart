/*
 * Per-instance directory resolution (naslo-awk seam ③ glue; naslo-0t4.5.4
 * adds the DOCUMENTS resolver for offline retention + downloads).
 *
 * Two tiers, honest about durability:
 *  - cache dir (<cache>/<instanceId>/): OS-purgeable scratch. Nothing the
 *    user chose to keep may live here.
 *  - documents dir (<docs>/naslo/<instanceId>/): app-documents storage.
 *    Offline-retained file bytes and the retention index live here -
 *    "user-chosen offline retention survives OS cache purges" is a
 *    product fact only documents storage can back.
 * Both are per-instance subdirectories: the on-disk half of multi-NAS
 * isolation. Resolvers stay injectable so tests pin isolation without
 * the plugin.
 */
import 'dart:io' show Directory;

import 'package:path_provider/path_provider.dart';

import '../nas/nas_registry.dart';

Future<String?> resolveInstanceCacheDir(NasInstance instance) async {
  final base = await getApplicationCacheDirectory();
  final dir = Directory('${base.path}/${instance.id}');
  await dir.create(recursive: true);
  return dir.path;
}

/// Removal-facing variant: NEVER creates the directory (creating it
/// would resurrect the very orphan a removal is sweeping, naslo-u20c).
/// Null when nothing exists.
Future<String?> resolveInstanceCacheDirNoCreate(NasInstance instance) async {
  final base = await getApplicationCacheDirectory();
  final dir = Directory('${base.path}/${instance.id}');
  return dir.existsSync() ? dir.path : null;
}

/// Per-instance DOCUMENTS directory (offline retention tier - see header).
typedef DocumentsDirResolver = Future<String?> Function(NasInstance instance);

Future<String?> resolveInstanceDocumentsDir(NasInstance instance) async {
  final base = await getApplicationDocumentsDirectory();
  final dir = Directory('${base.path}/naslo/${instance.id}');
  await dir.create(recursive: true);
  return dir.path;
}

/// Removal-facing variant (see resolveInstanceCacheDirNoCreate): never
/// creates; null when nothing exists.
Future<String?> resolveInstanceDocumentsDirNoCreate(
    NasInstance instance) async {
  final base = await getApplicationDocumentsDirectory();
  final dir = Directory('${base.path}/naslo/${instance.id}');
  return dir.existsSync() ? dir.path : null;
}
