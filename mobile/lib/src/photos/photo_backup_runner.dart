/*
 * The photo backup queue driver (naslo-0t4.5.6, T5).
 *
 * Runs the persisted queue (PhotoBackupStore) through the REUSED T4
 * upload engine, one row at a time (sequential; no fabricated
 * parallelism), and persists the anchor at every server-confirmed fact:
 *
 *   fresh row            - engine.run; the moment create confirms the
 *                          session (onSessionOpened) the row persists
 *                          {sessionUid, digest} - from then on a process
 *                          death reopens THE SAME session.
 *   row with a session   - engine.resume: HEAD's Upload-Offset is the
 *                          authority, chunking continues from THE SERVER
 *                          FRONTIER. A final offset stays UNCERTAIN because
 *                          tus does not expose the session state there.
 *                          CLOSED (ABORTED/404) is a PROVEN fact and a
 *                          provable recovery condition: the row reverts
 *                          to queued (anchor cleared) and the pass
 *                          re-creates ONCE (bounded - a second close in
 *                          the same pass stops the pass; failures land
 *                          as verbatim failed rows). Never a blind loop.
 *   commit 503/UNCERTAIN - the row parks at `uncertain` with the server
 *                          evidence; only the user's CONFIRM/ABANDON
 *                          moves it (CONFIRM -> committed; ABANDON ->
 *                          re-queued fresh: the staged copy is gone, the
 *                          backup intent is not).
 *   typed server refusal - the row fails VERBATIM. No auto-retry: the
 *                          user re-decides (retry = a fresh leg).
 *   local typed failures - asset-gone / asset-changed: the row fails
 *                          locally; nothing was sent.
 *
 * PAUSE IS COOPERATIVE AND KEEPS SESSIONS (UploadStopMode.keep): a user
 * pause, a power-save observation, or the app leaving the foreground
 * stops the CURRENT leg at the frontier (UploadPaused) - the server
 * session stays PENDING/ACTIVE and the next drain resumes from the
 * server's facts. Nothing here promises background execution: the
 * conditions card renders what the OS actually allows
 * (BackgroundExecutionProbe), and this build answers foregroundOnly on
 * both platforms (no foreground service / WorkManager / BGTaskScheduler
 * wiring), stated as such.
 */
import 'dart:async' show Completer, unawaited;

import 'package:flutter/foundation.dart';
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';
import '../files/files_wire.dart' show FilesWire;
import '../files/upload_engine.dart';
import 'device_conditions.dart';
import 'photo_backup_store.dart';
import 'photo_source.dart';

class PhotoBackupRunner extends ChangeNotifier {
  PhotoBackupRunner({
    required this.store,
    required this.client,
    required this.source,
    required this.conditions,
    required this.powerProbe,
    required this.scratchDir,
    this.chunkSize,
  });

  final PhotoBackupStore store;
  final NasdClient client;
  final PhotoSource source;

  /// Live execution-condition facts (background mode + power state) the
  /// screen renders; the runner refreshes power observations here.
  final ExecutionConditions conditions;
  final PowerStateProbe powerProbe;

  /// Where materialized asset copies land (per-instance cache scratch).
  final String scratchDir;

  /// Test override for the engine chunk budget (production default =
  /// FilesWire.maxChunkBytes).
  final int? chunkSize;

  PhotoQueuePause _pause = PhotoQueuePause.none;
  bool _draining = false;
  Completer<void>? _passDone;

  /// naslo-21cc3: cross-owner drain gate. The coordinator hands the drain
  /// right to exactly ONE owner; while this answers false the runner must
  /// not start (or continue) a leg - the in-flight leg stops at the next
  /// chunk boundary in keep mode, exactly like a pause. Null (a
  /// screen-scoped build) = this runner is the only consumer.
  bool Function()? drainPermitted;

  /// Rows another consumer already owns (the iOS native uploader's handed-
  /// over set). The pass never selects them - their tus legs are walked
  /// natively, and their row state stays the native receipt's fact.
  Set<String> Function()? skipAssets;

  /// Fired once per settled row inside a pass (naslo-hqiy0: the platform
  /// notification's row counter). The queue facts stay in the store; this
  /// is an observation only.
  void Function()? onQueueStep;

  /// Why the queue is (or was last) paused - rendered verbatim.
  PhotoQueuePause get pauseReason => _pause;

  bool get draining => _draining;

  /// Completes when the CURRENT pass yields (no in-flight leg). A no-op
  /// when nothing is running. The owner handoff awaits this before it
  /// hands queued rows to the other consumer (naslo-21cc3).
  Future<void> get settled => _passDone?.future ?? Future<void>.value();

  bool get _permitted => drainPermitted?.call() ?? true;

  void pause(PhotoQueuePause reason) {
    if (reason == PhotoQueuePause.none) return;
    _pause = reason;
    notifyListeners();
  }

  /// Clears a USER pause (power-save pauses clear only by re-observation).
  void resumeByUser() {
    if (_pause == PhotoQueuePause.user) {
      _pause = PhotoQueuePause.none;
      notifyListeners();
    }
  }

  /// The app left the foreground: the current leg stops cooperatively at
  /// the server frontier (keep mode - the session and its frontier stay
  /// server-side facts) and the rows stay queued WITH their anchors. A
  /// user or power-save pause is never overridden by this.
  void pauseOnBackground() {
    if (_pause == PhotoQueuePause.none) {
      _pause = PhotoQueuePause.backgrounded;
      notifyListeners();
    }
  }

  /// The app is foreground again: a background pause clears (the drain
  /// entry re-observes power before the first leg). Nothing else moves.
  void resumeFromBackground() {
    if (_pause == PhotoQueuePause.backgrounded) {
      _pause = PhotoQueuePause.none;
      notifyListeners();
    }
  }

  /// Restores rows a process death left at `active`: nothing is running
  /// right now, so the honest state is queued - sessionUid/digest/
  /// frontier ride along untouched (the resume leg re-opens THE SAME
  /// session).
  Future<void> normalizeAfterRestart() async {
    for (final t in store.tasks) {
      if (t.status == PhotoBackupStatus.active) {
        await store.patch(t.assetId, status: PhotoBackupStatus.queued);
      }
    }
    notifyListeners();
  }

  /// Drains the queue until it is empty or a pause condition holds.
  /// Safe to call repeatedly (no re-entry). The gate re-observes power on
  /// EVERY entry: a power-save pause clears by re-observation (the next
  /// drain attempt IS the re-observation); a user pause is cleared only
  /// by [resumeByUser].
  Future<void> drain() async {
    if (_draining) return;
    if (!_permitted) return;
    _draining = true;
    final passDone = Completer<void>();
    _passDone = passDone;
    notifyListeners();
    // One automatic re-create per row per pass (the bounded recovery for
    // a CLOSED session observed on resume).
    final recreated = <String>{};
    try {
      while (true) {
        // The owner gate is re-read EVERY iteration (naslo-21cc3): an
        // explicit foreground/background handoff must not leave this pass
        // consuming queued rows the other owner already took.
        if (!_permitted) return;
        if (_pause == PhotoQueuePause.user ||
            _pause == PhotoQueuePause.backgrounded) {
          return;
        }
        if (!await observePower()) return;
        if (!_permitted) return;
        final skipped = skipAssets?.call() ?? const <String>{};
        final task = store.tasks
            .where((t) => t.status == PhotoBackupStatus.queued)
            .where((t) => !skipped.contains(t.assetId))
            .firstOrNull;
        if (task == null) return;
        await _runOne(task);
        onQueueStep?.call();
        if (task.status == PhotoBackupStatus.queued &&
            !recreated.add(task.assetId)) {
          // This row already got its one bounded re-create this pass and
          // closed AGAIN: stop; the row stays queued, the user decides.
          return;
        }
      }
    } finally {
      _draining = false;
      _passDone = null;
      passDone.complete();
      notifyListeners();
    }
  }

  /// Re-queues a failed/uncertain row (the user's explicit decision -
  /// the refusal stood, the user re-decides) and drains.
  Future<void> retry(String assetId) async {
    final t = store.taskFor(assetId);
    if (t == null) return;
    if (t.status == PhotoBackupStatus.committed) return;
    await store.patch(
      assetId,
      status: PhotoBackupStatus.queued,
      clearSession: true,
      clearError: true,
      clearLocal: true,
      clearPublished: true,
      frontier: 0,
    );
    await drain();
  }

  /// User adjudication of an UNCERTAIN row (the server-named channel):
  /// CONFIRM settles committed (the read proves the publish); ABANDON
  /// drops the staged copy and re-queues fresh (never re-commits).
  Future<void> adjudicate(String assetId, {required bool confirm}) async {
    final t = store.taskFor(assetId);
    final uid = t?.sessionUid;
    if (t == null || uid == null) return;
    final engine = UploadEngine(
      client: client,
      chunkSize: chunkSize ?? FilesWire.maxChunkBytes,
    );
    try {
      final view = await engine.adjudicate(uid, confirm: confirm);
      if (confirm) {
        await store.patch(
          assetId,
          status: PhotoBackupStatus.committed,
          revision: view.revision,
          clearError: true,
          publishedPath: view.targetPath ?? '',
        );
      } else {
        await store.patch(
          assetId,
          status: PhotoBackupStatus.queued,
          clearSession: true,
          clearError: true,
          clearLocal: true,
          clearPublished: true,
          frontier: 0,
        );
      }
    } on Exception {
      // The adjudicate call itself failed (transport): the row STAYS
      // uncertain - the evidence stands, nothing is folded.
    }
    notifyListeners();
  }

  /// The power-save observation (also the drain gate): observed ON = the
  /// queue pauses (rows untouched); unknown (unbound) = keep running,
  /// present "unknown". An observed OFF clears a power-save pause (a
  /// re-observation, never a user override). The screen calls this on
  /// open so the card is fresh without waiting for a drain.
  Future<bool> observePower() async {
    try {
      final state = await powerProbe.inspect();
      conditions.update(power: state);
    } on Exception {
      // A probe failure is not a power fact; keep the last observation.
    }
    if (conditions.power.powerSaveMode == true) {
      if (_pause == PhotoQueuePause.none) {
        _pause = PhotoQueuePause.powerSaver;
        notifyListeners();
      }
      return false;
    }
    if (_pause == PhotoQueuePause.powerSaver) {
      _pause = PhotoQueuePause.none;
      notifyListeners();
    }
    return true;
  }

  /// Keep-pauses the queue for a SESSION TEARDOWN (naslo-0cx7x ②) and
  /// marks the pass so a leg that dies from our own transport close is
  /// recorded as a pause (row queued WITH its anchor), never as a
  /// fabricated `failed` upload. The network being torn down is our fact,
  /// not the server's verdict.
  void pauseForTeardown() {
    _teardownPause = true;
    if (_pause == PhotoQueuePause.none) {
      _pause = PhotoQueuePause.user;
      notifyListeners();
    }
  }

  bool _teardownPause = false;

  /// The cooperative-stop predicate both engine legs consult. A pause, OR
  /// the drain right moving to another owner (naslo-21cc3), stops the leg
  /// at the next chunk boundary in keep mode. The engine turns this into
  /// [UploadPaused], so the row keeps its server anchor.
  bool _shouldStop() => _pause != PhotoQueuePause.none || !_permitted;

  Future<void> _runOne(PhotoBackupTask task) async {
    final asset = PhotoAsset(
      id: task.assetId,
      fileName: task.fileName,
      byteSize: task.byteSize,
      modifiedAtMs: task.modifiedAtMs,
    );
    final String localPath;
    try {
      localPath = await source.materialize(asset, scratchDir);
    } on PhotoSourceException catch (e) {
      await store.patch(
        task.assetId,
        status: PhotoBackupStatus.failed,
        clearError: true,
        localCode: e.code == 'asset-missing'
            ? PhotoQueueLocalCodes.assetGone
            : PhotoQueueLocalCodes.unreadable,
      );
      return;
    }
    // The create leg addresses a RESOLVED root (naslo-i6yt): the
    // enumeration face is the only legal source. A row persisted by an
    // older build carries no target root - refusing typed here is the
    // honest answer (no root may be guessed, and the server refuses any
    // unnamed destination). The resume leg does not need it: the server
    // session carries its own root, so a resumed legacy row still works.
    final String? rootId = task.targetRootId;
    if (rootId == null && (task.sessionUid == null || task.digest == null)) {
      await store.patch(
        task.assetId,
        status: PhotoBackupStatus.failed,
        clearError: true,
        localCode: PhotoQueueLocalCodes.rootUnresolved,
      );
      return;
    }
    // naslo-jjmh: the folder must exist before ANY leg publishes into it
    // (the server fail-closes on an absent destination parent and never
    // auto-creates). A refusal here fails the row typed - verbatim when
    // the server answered - and the user's retry re-ensures; nothing is
    // silently swallowed and no blind retry loop is entered.
    if (rootId != null && !await _ensureOrRefuse(task, rootId)) return;
    final draft = UploadDraft(
      // '' never reaches the wire: the create leg above is the only user
      // of draft.rootId, and it runs only with a resolved root.
      rootId: rootId ?? '',
      localPath: localPath,
      fileName: task.fileName,
      targetDirWire: task.targetDirWire,
    );
    final engine =
        UploadEngine(
            client: client,
            chunkSize: chunkSize ?? FilesWire.maxChunkBytes,
          )
          ..onSessionOpened = (uid, digest) {
            // The cross-process leg: persist the anchor THE MOMENT the
            // session identity is server-confirmed.
            unawaited(
              store.patch(
                task.assetId,
                status: PhotoBackupStatus.active,
                sessionUid: uid,
                digest: digest,
                clearError: true,
                clearLocal: true,
              ),
            );
          };
    try {
      final UploadResult result;
      if (task.sessionUid != null && task.digest != null) {
        // Resume leg: reopen THE SAME session, continue from the server
        // frontier (the engine re-proves the identity anchor first).
        result = await engine.resume(
          draft,
          uid: task.sessionUid!,
          expectedDigest: task.digest!,
          shouldStop: _shouldStop,
          stopMode: UploadStopMode.keep,
        );
      } else {
        result = await engine.run(
          draft,
          shouldStop: _shouldStop,
          stopMode: UploadStopMode.keep,
        );
      }
      if (result is UploadFailed && _teardownPause) {
        // naslo-0cx7x ②: the session's OWN transport close killed this leg
        // mid-flight. The engine reports the failure verbatim (its HEAD
        // probe cannot resolve either), but the honest row state is
        // queued WITH its anchor: a resume re-opens the same server
        // session. Our teardown is not the server's verdict.
        await store.patch(
          task.assetId,
          status: PhotoBackupStatus.queued,
          sessionUid: task.sessionUid,
          digest: task.digest,
          clearError: true,
          clearLocal: true,
        );
        return;
      }
      await _settle(task, result);
    } on UploadPaused catch (p) {
      // Cooperative stop in keep-mode: the session+frontier are intact -
      // the row stays queued WITH its anchor (resume re-opens it).
      await store.patch(
        task.assetId,
        status: PhotoBackupStatus.queued,
        sessionUid: p.uid,
        digest: p.digest,
        frontier: p.frontier,
      );
    } on UploadLocalError catch (e) {
      await store.patch(
        task.assetId,
        status: PhotoBackupStatus.failed,
        clearError: true,
        localCode: e.code ?? PhotoQueueLocalCodes.unreadable,
      );
    } on Object catch (e) {
      // naslo-0cx7x ②: a leg killed by the SESSION'S OWN transport close
      // (logout / 401 teardown) is our fact, not the server's verdict. Note
      // the engine's "Client is closed" is a StateError - an Error, not an
      // Exception - so `on Exception` alone never sees it. The honest row
      // state is queued WITH its anchor; a resume re-opens the same server
      // session. Without this the close was folded into a fabricated
      // failed(transport) row (or an uncaught error in the drain).
      if (!_teardownPause) rethrow;
      await store.patch(
        task.assetId,
        status: PhotoBackupStatus.queued,
        sessionUid: task.sessionUid,
        digest: task.digest,
      );
      // Diagnostic only: it is not a queue verdict.
      debugPrint('photo backup: leg stopped by the session teardown ($e)');
    } finally {
      await source.release(localPath);
    }
  }

  /// Runs the destination-folder ensure for one row; false = the row was
  /// failed typed (the caller stops this leg). A typed server refusal
  /// keeps its verbatim code/message ON the row next to the actionable
  /// local copy - the evidence is never folded away.
  Future<bool> _ensureOrRefuse(PhotoBackupTask task, String rootId) async {
    try {
      await ensureUploadTargetDir(
        client,
        rootId: rootId,
        wireDir: task.targetDirWire,
      );
    } on ApiError catch (e) {
      await store.patch(
        task.assetId,
        status: PhotoBackupStatus.failed,
        localCode: PhotoQueueLocalCodes.targetDirUnavailable,
        errorCode: e.code.name,
        errorMessage: e.message,
      );
      return false;
    } on Exception {
      // No envelope (transport) or a local shape fact: the localized copy
      // carries the row alone.
      await store.patch(
        task.assetId,
        status: PhotoBackupStatus.failed,
        clearError: true,
        localCode: PhotoQueueLocalCodes.targetDirUnavailable,
      );
      return false;
    }
    return true;
  }

  Future<void> _settle(PhotoBackupTask task, UploadResult result) async {
    switch (result) {
      case final UploadCommitted c:
        await store.patch(
          task.assetId,
          status: PhotoBackupStatus.committed,
          clearError: true,
          clearLocal: true,
          publishedPath: c.publishedPath,
          // No frontier write here: the commit proves the digest, not a
          // byte count, and task.byteSize is enqueue-time metadata - a
          // stale anchor must never be rewritten as a server fact.
        );
      case final UploadUncertain u:
        // First-class: the server evidence stays on the row.
        await store.patch(
          task.assetId,
          status: PhotoBackupStatus.uncertain,
          errorCode: u.code,
          errorMessage: u.message,
          sessionUid: u.uid,
          clearSession: u.uid == null,
        );
      case final UploadFailed f:
        await store.patch(
          task.assetId,
          status: PhotoBackupStatus.failed,
          errorCode: switch (f.error) {
            final ApiError e => e.code.name,
            final TusUploadError e => e.code,
            _ => 'transport',
          },
          errorMessage: switch (f.error) {
            final ApiError e => e.message,
            final TusUploadError e => e.message,
            _ => f.error.toString(),
          },
        );
      case UploadSessionClosed():
        // Proven terminal + provable recovery: revert to queued WITHOUT
        // the anchor; the pass re-creates ONCE (bounded, see drain()).
        await store.patch(
          task.assetId,
          status: PhotoBackupStatus.queued,
          clearSession: true,
          clearError: true,
          clearLocal: true,
          frontier: 0,
        );
    }
  }
}

/// naslo-jjmh: ensures the destination folder exists under [rootId]
/// before an upload leg runs. The server never auto-creates directories
/// and fail-closes a publish whose destination parent is absent
/// (internal/domain/files/upload_service.go rootDirProbe -> SCHEMA_INVALID
/// 422 on the final PATCH), so the queue closes BOTH timings client-side:
/// the prefilled folder missing at the first backup, and a folder deleted
/// between the enqueue and the run (the stat re-proves it on every leg,
/// resume included - no per-run cache that could outlive the fact).
///
/// Idempotent by construction: one stat short-circuits an existing folder
/// (the common retry/second-row case: zero writes); a missing folder is
/// created ONE LEVEL PER mkdir (the verb's own contract: single level,
/// parent must exist); a racing creator's ALREADY_EXISTS digests as
/// "exists" only after a stat proves the occupant IS a directory - a file
/// holding the destination path refuses typed instead (the publish would
/// fail there anyway).
///
/// Typed failures, never swallowed, never retried here:
///   - ApiError         - the server's refusal, verbatim;
///   - UploadLocalError - code PhotoQueueLocalCodes.targetDirUnavailable
///                        (a local shape fact: the destination path is a
///                        file, not a folder).
/// Transport failures (no envelope) ride untouched - a different fact.
Future<void> ensureUploadTargetDir(
  NasdClient client, {
  required String rootId,
  required String wireDir,
}) async {
  if (wireDir.isEmpty) return; // "" addresses the root: nothing to ensure.
  try {
    final stat = await client.filesStat(rootId: rootId, path: wireDir);
    if (stat.isDir) return;
    throw UploadLocalError(
      'upload: the destination path is occupied by a file, not a folder',
      code: PhotoQueueLocalCodes.targetDirUnavailable,
    );
  } on ApiError catch (e) {
    if (e.code != gen.ApiErrorCode.NOT_FOUND) rethrow;
  }
  var level = '';
  for (final seg in wireDir.split('/')) {
    level = level.isEmpty ? seg : '$level/$seg';
    try {
      await client.filesMkdir(rootId: rootId, path: level);
    } on ApiError catch (e) {
      if (e.code != gen.ApiErrorCode.ALREADY_EXISTS) rethrow;
      // A racing creator holds this level: only a directory digests.
      final occupant = await client.filesStat(rootId: rootId, path: level);
      if (!occupant.isDir) {
        throw UploadLocalError(
          'upload: the destination path is occupied by a file, not a folder',
          code: PhotoQueueLocalCodes.targetDirUnavailable,
        );
      }
    }
  }
}
