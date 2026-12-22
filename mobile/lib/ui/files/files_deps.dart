/*
 * Per-session Files composition (naslo-0t4.5.4): everything the Files
 * screens need behind constructors, built when a NAS opens. The offline
 * store is the per-instance documents-directory store (isolation by
 * directory boundary); the transfer hub is session-scoped memory.
 */
import 'package:nasd_api/api.dart' as gen;

import '../../src/api/nasd_client.dart';
import '../../src/files/edit_draft_store.dart';
import '../../src/files/incoming_files.dart';
import '../../src/files/offline_store.dart';
import '../../src/files/transfer_hub.dart';
import '../../src/nas/nas_registry.dart';

/// Resolves the per-instance offline storage (documents dir + store).
/// Injectable so tests pin isolation with throwaway dirs; null = storage
/// unavailable (the UI refuses file retention with a local message,
/// never fakes it).
typedef OfflineStoreResolver = Future<FilesStorage?> Function(NasInstance instance);

/// The per-instance storage bundle: the offline store AND its directory
/// (downloads land in documentsDir + '/downloads'), plus this instance's
/// cache directory (preview scratch — PDF renders etc.; OS-purgeable by
/// contract, nothing user-chosen lives here).
class FilesStorage {
  FilesStorage({
    required this.offline,
    required this.documentsDir,
    required this.drafts,
    this.cacheDir,
  });

  final OfflineStore offline;
  final String documentsDir;

  /// Per-instance cache directory (may be null when the platform cannot
  /// resolve one: PDF preview then refuses honestly instead of caching).
  final String? cacheDir;

  /// Per-instance edit-draft store (naslo-sykx; same directory-isolation
  /// boundary as the offline store).
  final EditDraftStore drafts;
}

class FilesDependencies {
  FilesDependencies({
    required this.instance,
    required this.client,
    required this.rootId,
    required this.offline,
    required this.hub,
    required this.incoming,
    required this.documentsDir,
    required this.drafts,
    this.cacheDir,
  });

  final NasInstance instance;
  final NasdClient client;

  /// The RESOLVED view root every files-plane request of this Files
  /// session addresses (naslo-i6yt): enumerated from
  /// GET /api/v1/files/roots when the session opened - single root is
  /// selected directly, several are presented by name. Never a pinned
  /// literal: the registered set and the principal's effective
  /// authorization both change server-side.
  final String rootId;

  final OfflineStore offline;
  final TransferHub hub;
  final IncomingFiles incoming;

  /// This instance's documents directory (the system seam downloads land
  /// in: documentsDir + '/downloads/' + name; retained blobs live under
  /// the offline store's own directory). Downloads are files - the only
  /// things allowed in plain storage; credentials never leave the vault.
  final String documentsDir;

  /// This instance's cache directory (preview scratch, e.g. the PDF
  /// render copy; keyed by version so a stale entry can never render).
  final String? cacheDir;

  /// This instance's edit-draft store (unsaved text-edit work, isolated
  /// by the same per-instance directory boundary).
  final EditDraftStore drafts;
}

/// Formats one server refusal for in-place rendering: localized prefix +
/// wire code + wire message, byte for byte - the mobile twin of web's
/// formatRefusal (UIP: the UI never rewrites a server answer).
String formatRefusal(String prefix, String code, String message) =>
    '$prefix $code — $message';

/// Compact byte rendering (no intl dependency).
String formatBytes(int n) {
  if (n < 1024) return '$n B';
  final kb = n / 1024;
  if (kb < 1024) return '${kb.toStringAsFixed(1)} KB';
  final mb = kb / 1024;
  if (mb < 1024) return '${mb.toStringAsFixed(1)} MB';
  return '${(mb / 1024).toStringAsFixed(1)} GB';
}

/// Renders an RFC 3339 wire timestamp as a local-time string without
/// pulling in intl. Malformed input is shown verbatim (never guessed).
/// (Moved here from home_screen in naslo-0t4.5.7 - the status screens
/// share it.)
String formatTimestamp(String wire) {
  final t = DateTime.tryParse(wire);
  if (t == null) return wire;
  final l = t.toLocal();
  String two(int n) => n.toString().padLeft(2, '0');
  return '${l.year}-${two(l.month)}-${two(l.day)} '
      '${two(l.hour)}:${two(l.minute)}';
}

/// Wire FileEntry -> offline snapshot entry (field-for-field).
OfflineListEntry offlineEntryOf(gen.FileEntry e) => OfflineListEntry(
      name: e.name,
      isDir: e.isDir,
      size: e.size,
      modTime: e.modTime,
      objectToken: e.objectToken,
    );
