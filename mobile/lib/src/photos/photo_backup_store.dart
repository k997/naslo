/*
 * The photo backup persistent queue (naslo-0t4.5.6, T5).
 *
 * SHAPE (ticket: 队列行 = 资产标识 + 上传状态锚):
 *   identity    - assetId (the platform's opaque id, the dedup key),
 *                 fileName/byteSize/modifiedAtMs (the asset anchors the
 *                 resume identity check judges against);
 *   destination - targetRootId (the session-resolved Storage root,
 *                 naslo-i6yt) + targetDirWire (the user-chosen shared
 *                 folder, root-relative);
 *   anchor      - sessionUid (the server upload session - the
 *                 cross-process resume leg: persisted the moment the
 *                 engine confirms the session identity), digest (the
 *                 create-time whole-file digest the session stages
 *                 against), frontier (last SERVER-CONFIRMED bytes - the
 *                 progress anchor; the server frontier stays the only
 *                 authority, this row is a display/anchor copy);
 *   outcome     - tri-state, never folded: committed (with the verbatim
 *                 publishedPath) / uncertain (server evidence kept,
 *                 user adjudicates) / failed (verbatim server refusal
 *                 OR a typed local code: asset-gone / asset-changed).
 *
 * PERSISTENCE: one JSON index per INSTANCE under the instance's
 * documents directory - the same directory-boundary isolation as the T4
 * offline store, reusing its write-after-observe persist seam (tmp ->
 * rename -> re-read -> compare; a save that did not stick THROWS).
 * Every mutation persists BEFORE the next queue step runs, so a process
 * death at any point leaves a row that resumes by the server's facts.
 *
 * HYGIENE (T7 vocabulary): rows carry display metadata only - no
 * credential material ever has a field here, pinned by re-using
 * PushContentPolicy's credential detector on the serialized index.
 * The display name/paths stay INSIDE the authenticated app surface:
 * this feature produces no OS notification in v1, and the pinned
 * detector proves a row's text could not render there if it ever did
 * (filePath class).
 *
 * REMOVAL SEMANTICS (lessons: 删除资源 ≠ 删除数据): removing a row drops
 * the LOCAL queue record only - a committed row's server object is never
 * touched, a pending session is left to the server's idle GC (or the
 * user's explicit abandon).
 */
import 'dart:convert' show JsonDecoder, JsonEncoder;
import 'dart:io' show File;

import 'package:flutter/foundation.dart';

import '../files/offline_store.dart' show OfflinePersist, FileOfflinePersist;

enum PhotoBackupStatus { queued, active, committed, uncertain, failed }

/// Typed local failure codes (OUR vocabulary, localized by the UI; server
/// refusals ride errorCode/errorMessage verbatim instead).
abstract final class PhotoQueueLocalCodes {
  static const assetGone = 'asset-gone';
  static const assetChanged = 'asset-changed';
  static const unreadable = 'unreadable';

  /// The row predates root resolution (naslo-i6yt) and has no session to
  /// resume: its create leg refuses typed instead of guessing a root.
  static const rootUnresolved = 'root-unresolved';

  /// The destination folder could not be ensured before the upload leg
  /// (naslo-jjmh): creation refused or unreachable. The server never
  /// auto-creates directories and fail-closes a publish into an absent
  /// parent, so the row refuses with actionable copy instead of riding a
  /// blind leg into a verbatim 422.
  static const targetDirUnavailable = 'target-dir-unavailable';
}

class PhotoBackupTask {
  PhotoBackupTask({
    required this.assetId,
    required this.fileName,
    required this.byteSize,
    required this.modifiedAtMs,
    required this.targetDirWire,
    required this.enqueuedAt,
    this.targetRootId,
    this.status = PhotoBackupStatus.queued,
    this.sessionUid,
    this.digest,
    this.frontier = 0,
    this.revision = 0,
    this.errorCode,
    this.errorMessage,
    this.localCode,
    this.publishedPath,
  });

  factory PhotoBackupTask.fromJson(Map<String, Object?> j) => PhotoBackupTask(
        assetId: j['assetId']! as String,
        fileName: j['fileName']! as String,
        byteSize: j['byteSize']! as int,
        modifiedAtMs: j['modifiedAtMs']! as int,
        targetDirWire: j['targetDirWire']! as String,
        enqueuedAt: j['enqueuedAt']! as String,
        // Legacy rows (pre-naslo-i6yt) have no target root: their create
        // leg typed-fails with rootUnresolved instead of guessing a root.
        targetRootId: j['targetRootId'] as String?,
        status: PhotoBackupStatus.values.firstWhere(
            (s) => s.name == (j['status'] as String? ?? 'queued')),
        sessionUid: j['sessionUid'] as String?,
        digest: j['digest'] as String?,
        frontier: (j['frontier'] as num?)?.toInt() ?? 0,
        revision: (j['revision'] as num?)?.toInt() ?? 0,
        errorCode: j['errorCode'] as String?,
        errorMessage: j['errorMessage'] as String?,
        localCode: j['localCode'] as String?,
        publishedPath: j['publishedPath'] as String?,
      );

  final String assetId;
  final String fileName;
  final int byteSize;
  final int modifiedAtMs;
  final String targetDirWire;

  /// The RESOLVED destination Storage root (naslo-i6yt): enumerated from
  /// GET /api/v1/files/roots when the user picked the destination, and
  /// persisted with the row (the create leg needs the root; the resume
  /// leg does not - the server session carries it). Null only on rows
  /// persisted by an older build; the runner refuses those typed.
  final String? targetRootId;

  final String enqueuedAt; // ISO8601 (display only)

  PhotoBackupStatus status;

  /// The server upload session (cross-process resume leg).
  String? sessionUid;

  /// The create-time whole-file digest - the resume identity anchor.
  String? digest;

  /// Last server-confirmed frontier (a display/anchor copy; the server
  /// view stays the only progress authority).
  int frontier;

  /// Last observed session revision.
  int revision;

  /// Verbatim server refusal (code + message) when failed/uncertain.
  String? errorCode;
  String? errorMessage;

  /// Typed LOCAL failure (PhotoQueueLocalCodes) when failed locally.
  String? localCode;

  /// The verbatim publishedPath once committed.
  String? publishedPath;

  Map<String, Object?> toJson() => <String, Object?>{
        'assetId': assetId,
        'fileName': fileName,
        'byteSize': byteSize,
        'modifiedAtMs': modifiedAtMs,
        'targetDirWire': targetDirWire,
        if (targetRootId != null) 'targetRootId': targetRootId,
        'enqueuedAt': enqueuedAt,
        'status': status.name,
        if (sessionUid != null) 'sessionUid': sessionUid,
        if (digest != null) 'digest': digest,
        'frontier': frontier,
        'revision': revision,
        if (errorCode != null) 'errorCode': errorCode,
        if (errorMessage != null) 'errorMessage': errorMessage,
        if (localCode != null) 'localCode': localCode,
        if (publishedPath != null) 'publishedPath': publishedPath,
      };
}

class PhotoBackupStore extends ChangeNotifier {
  PhotoBackupStore({required this.persist});

  /// Persistence seam (per-instance directory owned by the composition
  /// root; tests use throwaway dirs).
  final OfflinePersist persist;

  final Map<String, PhotoBackupTask> _tasks = {};
  bool _loaded = false;

  List<PhotoBackupTask> get tasks => List.unmodifiable(_tasks.values);

  int get pendingCount => _tasks.values
      .where((t) => t.status == PhotoBackupStatus.queued || t.status == PhotoBackupStatus.active)
      .length;

  PhotoBackupTask? taskFor(String assetId) => _tasks[assetId];

  bool get loaded => _loaded;

  Future<void> load() async {
    if (_loaded) return;
    final raw = await persist.load();
    if (raw != null && raw.isNotEmpty) {
      final j = const JsonDecoder().convert(raw) as Map<String, Object?>;
      for (final t in (j['tasks'] as List<Object?>? ?? const <Object?>[])
          .cast<Map<String, Object?>>()
          .map(PhotoBackupTask.fromJson)) {
        _tasks[t.assetId] = t;
      }
    }
    _loaded = true;
  }

  /// Enqueues one asset. Dedup key = assetId: an already-known asset
  /// returns its EXISTING row unchanged (committed rows included - a
  /// committed backup is not re-queued by re-selection; the UI says so).
  Future<PhotoBackupTask> enqueue({
    required String assetId,
    required String fileName,
    required int byteSize,
    required int modifiedAtMs,
    required String targetRootId,
    required String targetDirWire,
  }) async {
    final existing = _tasks[assetId];
    if (existing != null) return existing;
    final task = PhotoBackupTask(
      assetId: assetId,
      fileName: fileName,
      byteSize: byteSize,
      modifiedAtMs: modifiedAtMs,
      targetDirWire: targetDirWire,
      targetRootId: targetRootId,
      enqueuedAt: DateTime.now().toUtc().toIso8601String(),
    );
    _tasks[assetId] = task;
    await _persist();
    notifyListeners();
    return task;
  }

  /// Patches a row and persists BEFORE returning - the queue driver
  /// patches at every server-confirmed fact, so a process death at any
  /// point leaves the last observed truth on disk. Patches are
  /// serialized internally (a mid-upload onSessionOpened patch and a
  /// settle patch never interleave on disk).
  Future<void> patch(
    String assetId, {
    PhotoBackupStatus? status,
    String? sessionUid,
    bool clearSession = false,
    String? digest,
    int? frontier,
    int? revision,
    String? errorCode,
    String? errorMessage,
    bool clearError = false,
    String? localCode,
    bool clearLocal = false,
    String? publishedPath,
    bool clearPublished = false,
  }) async {
    final task = _tasks[assetId];
    if (task == null) return;
    if (status != null) task.status = status;
    if (sessionUid != null) task.sessionUid = sessionUid;
    if (clearSession) task.sessionUid = null;
    if (digest != null) task.digest = digest;
    if (frontier != null) task.frontier = frontier;
    if (revision != null) task.revision = revision;
    if (errorCode != null) task.errorCode = errorCode;
    if (errorMessage != null) task.errorMessage = errorMessage;
    if (clearError) {
      task.errorCode = null;
      task.errorMessage = null;
    }
    if (localCode != null) task.localCode = localCode;
    if (clearLocal) task.localCode = null;
    if (publishedPath != null) task.publishedPath = publishedPath;
    if (clearPublished) task.publishedPath = null;
    await _persist();
    notifyListeners();
  }

  /// Drops the LOCAL record only - never the server object (a committed
  /// backup stays backed up; an open session is left to the server's
  /// idle GC or the user's abandon).
  Future<void> remove(String assetId) async {
    _tasks.remove(assetId);
    await _persist();
    notifyListeners();
  }

  /// Serialized write chain: patches can fire from an in-flight engine
  /// callback AND a settle path; the write-after-observe sequence (tmp ->
  /// rename -> re-read) must never interleave with itself.
  Future<void> _chain = Future.value();

  Future<void> _persist() {
    final run = _chain.then((_) async {
      final j = <String, Object?>{
        'version': 1,
        'tasks': [for (final t in _tasks.values) t.toJson()],
      };
      await persist.save(const JsonEncoder().convert(j));
    });
    _chain = run.then<void>((_) {}, onError: (Object _) {});
    return run;
  }
}

/// Composes the per-instance store over a directory (photo_backup.json
/// index). The CALLER owns making the directory per-instance
/// (main.dart: documents dir + instance id; tests: throwaway dirs) -
/// the offline-store isolation precedent.
PhotoBackupStore photoBackupStoreInDir(String instanceDir) =>
    PhotoBackupStore(
        persist: FileOfflinePersist(File('$instanceDir/photo_backup.json')));
