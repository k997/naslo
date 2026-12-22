/*
 * Offline retention + browsed-metadata cache (naslo-0t4.5.4).
 *
 * PRODUCT BOUNDARY (honest, no fabricated offline capability):
 *
 *   Offline-visible (bytes or snapshot ON THIS DEVICE):
 *     - retained file content: the user pinned a file; its bytes live in
 *       this store's blob directory and open without the NAS;
 *     - browsed directory listings: every successful listing page is
 *       snapshotted here; when the NAS is unreachable the browser renders
 *       the snapshot under an explicit stale banner (capturedAt shown) -
 *       it never claims to be fresh.
 *
 *   Online-only (typed refusal, never faked):
 *     - fresh listings beyond a snapshot, stat, read, preview, upload;
 *     - anything requiring an objectToken: tokens are server-signed
 *       OBSERVATIONS with a TTL (internal/api/files.go, 10 min default) -
 *       an offline client holds observations, not grants, and acts on
 *       them only after a live re-stat.
 *
 * CONFLICT SEMANTICS (acceptance: "离线冲突保留副本或交用户选择"):
 *   The retained snapshot is immutable until the user decides. A refresh
 *   re-stats with the captured token; OBJECT_DRIFTED / OBJECT_GONE /
 *   OBJECT_TOKEN_EXPIRED / NOT_FOUND mark the record drifted (kept!). The
 *   user then chooses: replace the local copy from the server, keep the
 *   local copy as-is, or release. No path silently overwrites or deletes
 *   the local copy.
 *
 * PERSISTENCE: plain JSON under the instance's app-documents directory -
 * NON-secret by construction (paths, sizes, tokens-are-observations, not
 * credentials; the pin test asserts no cookie material ever lands here).
 * Blob + index live under ONE per-instance directory, so multi-NAS
 * isolation is the directory boundary (seam ③ precedent).
 *
 * 写后必观察: save() writes tmp -> rename -> re-read and compares, so a
 * "saved" index is one that was read back.
 */
import 'dart:convert' show JsonEncoder, JsonDecoder;
import 'dart:io' show Directory, File;

import 'files_wire.dart';

/// One cached listing entry (field-for-field with the wire FileEntry).
class OfflineListEntry {
  OfflineListEntry({
    required this.name,
    required this.isDir,
    required this.size,
    required this.modTime,
    required this.objectToken,
  });

  factory OfflineListEntry.fromJson(Map<String, Object?> j) => OfflineListEntry(
        name: j['name']! as String,
        isDir: j['isDir']! as bool,
        size: j['size']! as int,
        modTime: j['modTime']! as String,
        objectToken: j['objectToken'] as String? ?? '',
      );

  final String name;
  final bool isDir;
  final int size;
  final String modTime;
  final String objectToken;

  Map<String, Object?> toJson() => <String, Object?>{
        'name': name,
        'isDir': isDir,
        'size': size,
        'modTime': modTime,
        'objectToken': objectToken,
      };
}

/// A directory listing snapshot captured while online.
class OfflineListing {
  OfflineListing({
    required this.rootId,
    required this.path,
    required this.capturedAt,
    required this.complete,
    required this.entries,
  });

  factory OfflineListing.fromJson(Map<String, Object?> j) => OfflineListing(
        rootId: j['rootId']! as String,
        path: j['path'] as String? ?? '',
        capturedAt: j['capturedAt']! as String,
        complete: j['complete']! as bool,
        entries: (j['entries']! as List<Object?>)
            .cast<Map<String, Object?>>()
            .map(OfflineListEntry.fromJson)
            .toList(),
      );

  final String rootId;

  /// Wire path (root-relative, "" = root).
  final String path;
  final String capturedAt; // RFC3339/ISO8601
  final bool complete;
  final List<OfflineListEntry> entries;

  String get key => listingKey(rootId, path);

  Map<String, Object?> toJson() => <String, Object?>{
        'rootId': rootId,
        'path': path,
        'capturedAt': capturedAt,
        'complete': complete,
        'entries': [for (final e in entries) e.toJson()],
      };
}

/// A user-retained file: immutable local copy + the observation it was
/// captured under (for the drift check on refresh).
class OfflineRetained {
  OfflineRetained({
    required this.rootId,
    required this.path,
    required this.name,
    required this.size,
    required this.modTime,
    required this.objectTokenAtCapture,
    required this.retainedAt,
    required this.blobFile,
    required this.bytesOnDisk,
    this.driftCode,
  });

  factory OfflineRetained.fromJson(Map<String, Object?> j) => OfflineRetained(
        rootId: j['rootId']! as String,
        path: j['path']! as String,
        name: j['name']! as String,
        size: j['size']! as int,
        modTime: j['modTime']! as String,
        objectTokenAtCapture: j['objectTokenAtCapture'] as String? ?? '',
        retainedAt: j['retainedAt']! as String,
        blobFile: j['blobFile']! as String,
        bytesOnDisk: j['bytesOnDisk']! as int,
        driftCode: j['driftCode'] as String?,
      );

  final String rootId;

  /// Full wire path including the file name.
  final String path;
  final String name;
  final int size;
  final String modTime;

  /// The objectToken the capture was made under - an OBSERVATION (TTL
  /// bounded), used only to ask the server "is this still the same
  /// object"; never treated as a grant.
  final String objectTokenAtCapture;
  final String retainedAt;

  /// File name inside the store's blob directory.
  final String blobFile;
  final int bytesOnDisk;

  /// Set when a refresh observed drift (the wire code, verbatim); the
  /// record itself stays until the user releases/replaces it.
  String? driftCode;

  String get key => retainedKey(rootId, path);

  Map<String, Object?> toJson() => <String, Object?>{
        'rootId': rootId,
        'path': path,
        'name': name,
        'size': size,
        'modTime': modTime,
        'objectTokenAtCapture': objectTokenAtCapture,
        'retainedAt': retainedAt,
        'blobFile': blobFile,
        'bytesOnDisk': bytesOnDisk,
        if (driftCode != null) 'driftCode': driftCode,
      };
}

String listingKey(String rootId, String path) => '$rootId\x1f$path';
String retainedKey(String rootId, String path) => '$rootId\x1f$path';

/// Persistence seam (plain storage; per-instance directory owned by the
/// composition root - tests use throwaway dirs).
abstract class OfflinePersist {
  Future<String?> load();

  Future<void> save(String json);
}

/// File-backed persist with write-after-observe: tmp file -> rename ->
/// re-read -> compare. A save() that did not stick THROWS.
class FileOfflinePersist implements OfflinePersist {
  FileOfflinePersist(this.indexFile);

  final File indexFile;

  @override
  Future<String?> load() async {
    if (!await indexFile.exists()) return null;
    return indexFile.readAsString();
  }

  @override
  Future<void> save(String json) async {
    final tmpPath = '${indexFile.path}.tmp';
    await indexFile.parent.create(recursive: true);
    final f = File(tmpPath);
    await f.writeAsString(json, flush: true);
    await f.rename(indexFile.path);
    // 写后必观察: the rename ACK is not the evidence; the re-read is.
    final written = await indexFile.readAsString();
    if (written != json) {
      throw StateError('offline store: index write did not stick');
    }
  }
}

class OfflineStore {
  OfflineStore({required this.persist, required String blobDir})
      : blobDir = Directory(blobDir);

  /// Where retained file bytes live (same instance directory as the
  /// index - the isolation boundary).
  final Directory blobDir;
  final OfflinePersist persist;

  final Map<String, OfflineListing> _listings = {};
  final Map<String, OfflineRetained> _retained = {};
  bool _loaded = false;

  List<OfflineListing> get listings => List.unmodifiable(_listings.values);
  List<OfflineRetained> get retained => List.unmodifiable(_retained.values);

  Future<void> load() async {
    if (_loaded) return;
    final raw = await persist.load();
    if (raw != null && raw.isNotEmpty) {
      final j = const JsonDecoder().convert(raw) as Map<String, Object?>;
      for (final l in (j['listings'] as List<Object?>? ?? const <Object?>[])
          .cast<Map<String, Object?>>()
          .map(OfflineListing.fromJson)) {
        _listings[l.key] = l;
      }
      for (final r in (j['retained'] as List<Object?>? ?? const <Object?>[])
          .cast<Map<String, Object?>>()
          .map(OfflineRetained.fromJson)) {
        _retained[r.key] = r;
      }
    }
    _loaded = true;
  }

  OfflineListing? cachedListing(String rootId, String path) =>
      _listings[listingKey(rootId, path)];

  OfflineRetained? retainedFor(String rootId, String path) =>
      _retained[retainedKey(rootId, path)];

  /// Snapshots one listing page (browsed-metadata retention). The latest
  /// capture replaces the previous snapshot for the same directory -
  /// freshness of the CACHE, never a claim about the server.
  Future<void> cacheListing({
    required String rootId,
    required String path,
    required bool complete,
    required String capturedAt,
    required List<OfflineListEntry> entries,
  }) async {
    _listings[listingKey(rootId, path)] = OfflineListing(
      rootId: rootId,
      path: path,
      capturedAt: capturedAt,
      complete: complete,
      entries: entries,
    );
    await _persist();
  }

  /// The local path a download writes to before being promoted to a
  /// retained blob (blob dir + blobFile + '.part').
  Future<String> partPathFor(String blobFile) async {
    await blobDir.create(recursive: true);
    return '${blobDir.path}/$blobFile.part';
  }

  /// Promotes a downloaded .part to the retained blob and records it.
  /// [bytesOnDisk] is the OBSERVED length after rename (never trusted
  /// from the caller's arithmetic).
  Future<OfflineRetained> retainDownloaded({
    required String rootId,
    required String path,
    required String name,
    required String modTime,
    required String objectToken,
    required String retainedAt,
    required String partPath,
  }) async {
    await blobDir.create(recursive: true);
    final blobFile = 'blob-${DateTime.now().microsecondsSinceEpoch}';
    final blob = File('${blobDir.path}/$blobFile');
    final part = File(partPath);
    if (!await part.exists()) {
      throw StateError('offline store: nothing downloaded to retain');
    }
    await part.rename(blob.path);
    final bytesOnDisk = await blob.length();
    final record = OfflineRetained(
      rootId: rootId,
      path: path,
      name: name,
      size: bytesOnDisk,
      modTime: modTime,
      objectTokenAtCapture: objectToken,
      retainedAt: retainedAt,
      blobFile: blobFile,
      bytesOnDisk: bytesOnDisk,
    );
    _retained[record.key] = record;
    await _persist();
    return record;
  }

  /// Releases a retention: blob bytes GONE, record gone. "停止保留" is a
  /// destruction of the LOCAL copy - it never touches the server object.
  Future<void> release(String rootId, String path) async {
    final record = _retained.remove(retainedKey(rootId, path));
    if (record != null) {
      final blob = File('${blobDir.path}/${record.blobFile}');
      if (await blob.exists()) {
        await blob.delete();
      }
    }
    await _persist();
  }

  /// Marks a refreshed record drifted (kept, user decides) or clears the
  /// marker after a successful replacement.
  Future<void> markDrift(String rootId, String path, String? wireCode) async {
    final record = _retained[retainedKey(rootId, path)];
    if (record == null) return;
    record.driftCode = wireCode;
    await _persist();
  }

  /// Replaces the local copy from a fresh download (the user's explicit
  /// choice after drift): new blob in, old blob deleted, observation
  /// updated. The old copy exists only up to the rename - if the fresh
  /// download failed, the caller never calls this and the old copy stays.
  Future<OfflineRetained> replaceCopy({
    required String rootId,
    required String path,
    required String objectToken,
    required String partPath,
    required String replacedAt,
  }) async {
    final old = _retained[retainedKey(rootId, path)];
    if (old == null) {
      throw StateError('offline store: replace without a retained record');
    }
    final updated = await retainDownloaded(
      rootId: rootId,
      path: path,
      name: old.name,
      modTime: old.modTime,
      objectToken: objectToken,
      retainedAt: replacedAt,
      partPath: partPath,
    );
    updated.driftCode = null;
    _retained[updated.key] = updated;
    final oldBlob = File('${blobDir.path}/${old.blobFile}');
    if (old.blobFile != updated.blobFile && await oldBlob.exists()) {
      await oldBlob.delete();
    }
    await _persist();
    return updated;
  }

  Future<void> _persist() async {
    final j = <String, Object?>{
      'version': 1,
      'listings': [for (final l in _listings.values) l.toJson()],
      'retained': [for (final r in _retained.values) r.toJson()],
    };
    await persist.save(const JsonEncoder().convert(j));
  }
}

/// Composes the per-instance store over a directory (an 'offline.json'
/// index plus a 'blobs/' subdirectory). The CALLER owns making the
/// directory per-instance (main.dart: app documents dir + instance id;
/// tests: throwaway dirs) - isolation by directory boundary.
OfflineStore offlineStoreInDir(String instanceDir) => OfflineStore(
      persist: FileOfflinePersist(File('$instanceDir/offline.json')),
      blobDir: '$instanceDir/blobs',
    );

/// Re-export so UI/tests reach the validator without importing two files.
bool isValidFileName(String name) => FilesWire.isValidFileName(name);
