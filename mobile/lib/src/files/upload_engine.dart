/*
 * Upload orchestration over tus (naslo-y9rm; wire contract:
 * internal/api/upload_tus.go, mobile twin of web transferRunner.ts).
 *
 * The five steps, in order, each with its typed failure surface:
 *
 *   1. digest pass   - streaming SHA-256 of the ACTUAL bytes in
 *                      [chunkSize] slices (two-pass discipline: the server
 *                      digests the received bytes and compares; the file is
 *                      never buffered whole into memory).
 *   2. create        - tus creation POST declares Upload-Length and the
 *                      rootId/path/sha256 Upload-Metadata. The resource id
 *                      comes from Location.
 *   3. transfer      - file ranges stream through tus PATCH. HEAD's
 *                      Upload-Offset and PATCH's acknowledged Upload-Offset
 *                      are the only progress/resume authorities. A 409 or
 *                      a lost PATCH response gets at most one HEAD-based
 *                      correction; no blind retry is made.
 *   4. publish       - the server publishes inside the final PATCH (or the
 *                      zero-length creation). OPERATION_UNCERTAIN / a lost
 *                      final acknowledgement remains UNCERTAIN. HEAD at
 *                      Upload-Length cannot distinguish COMMITTED from
 *                      COMMIT_UNCERTAIN, so restart recovery stays UNCERTAIN
 *                      and only explicit user adjudication can resolve it.
 *
 * Offline is a typed local refusal BEFORE any server call when the local
 * file is gone (uploads are online operations; there is no fabricated
 * queue - the persistent queue is T5's photo backup scope).
 *
 * T5 (naslo-0t4.5.6) adds the cross-process resume leg: [resume] re-opens
 * an EXISTING server resource (the uid a queue row persisted), takes HEAD
 * as the authority, and continues from THE SERVER FRONTIER - creation is
 * never replayed against a live session. A session that refuses PATCH as
 * already decided is reported as [UploadSessionClosed], a proven condition
 * for one bounded re-create. [UploadStopMode.keep] lets a cooperative stop leave
 * the session intact at the frontier ([UploadPaused]) so a paused or
 * backgrounded leg resumes later instead of aborting.
 */
import 'dart:io' show File, FileSystemException, RandomAccessFile;

import 'package:crypto/crypto.dart' as crypto;
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';
import 'files_wire.dart';

/// One upload draft: a local file plus its destination (the RESOLVED
/// root id + the root-relative dir wire path, "" = that root's root; the
/// destination file name joins it). The root is a session-resolved fact
/// (files/roots enumeration, naslo-i6yt) - the backend refuses an
/// unnamed destination root typed (internal/api/upload.go).
class UploadDraft {
  UploadDraft({
    required this.rootId,
    required this.localPath,
    required this.fileName,
    required this.targetDirWire,
  });

  final String rootId;
  final String localPath;
  final String fileName;
  final String targetDirWire;
}

enum UploadPhase { digest, transferring, committing }

/// How a cooperative stop treats the server session.
enum UploadStopMode {
  /// Close the session on stop (quota released, staging cleaned) - the
  /// Files-sheet semantics: a stopped upload leaves nothing staged.
  abort,

  /// Leave the session PENDING/ACTIVE at the server frontier - the
  /// photo-queue semantics (T5): a paused or backgrounded leg resumes
  /// from the server's frontier later, cross-process included. An
  /// un-resumed session is the SERVER's idle GC window
  /// (DefaultUploadAbandonAfter, 24h) to close, not client bookkeeping.
  keep,
}

/// Progress snapshot. [sent] is the server-confirmed frontier (bytes the
/// server acknowledged durable), never a client-side estimate.
class UploadProgress {
  const UploadProgress({
    required this.phase,
    required this.sent,
    required this.totalSize,
  });

  final UploadPhase phase;
  final int sent;
  final int totalSize;
}

/// Terminal outcomes, tri-state per the lessons discipline: committed /
/// uncertain / failed - "uncertain" is never folded into either.
sealed class UploadResult {
  const UploadResult();
}

class UploadCommitted extends UploadResult {
  const UploadCommitted(this.result);

  final UploadCommitReceipt result;

  String get publishedPath => result.publishedPath;
}

/// Completion fact from a successful final PATCH or empty-file creation.
/// tus has no commit response body, so only the known destination and
/// acknowledged request outcome are represented here.
class UploadCommitReceipt {
  const UploadCommitReceipt({
    required this.uid,
    required this.state,
    required this.publishedPath,
  });

  final String uid;
  final String state;
  final String publishedPath;
}

/// The publish window: the effect may be visible but its outcome is not
/// proven. [uid] is null only when creation had no response Location. tus
/// HEAD carries no session state, so [session] remains null and must never
/// be inferred from Upload-Offset.
class UploadUncertain extends UploadResult {
  const UploadUncertain({
    required this.uid,
    required this.session,
    required this.fallbackCode,
    required this.fallbackMessage,
  });

  final String? uid;
  final gen.UploadSessionView? session;
  final String fallbackCode;
  final String fallbackMessage;

  /// The best-evidence code/message for verbatim presentation.
  String get code => session?.lastCode ?? fallbackCode;

  String get message => session?.lastReason ?? fallbackMessage;
}

class UploadFailed extends UploadResult {
  const UploadFailed(this.error);

  /// ApiError for a typed server refusal; the raw transport exception for
  /// "no envelope at all" (different facts, never reshaped).
  final Object error;
}

/// Observed on [resume] only: the server no longer holds an open session
/// under this uid - ABORTED (owner stop or the idle GC sweep) or NOT
/// FOUND. This is a PROVEN terminal fact (a read, never a guess) and a
/// provable recovery condition: the caller may re-create from scratch.
/// Never folded into committed/failed.
class UploadSessionClosed extends UploadResult {
  const UploadSessionClosed({
    required this.uid,
    required this.code,
    required this.message,
  });

  final String uid;

  /// Verbatim: the wire state ('ABORTED') or the refusal code (NOT_FOUND).
  final String code;
  final String message;
}

/// Local precondition failure (missing/invalid draft). Thrown before any
/// server call - a caller bug or a vanished file, not a server answer.
class UploadLocalError implements Exception {
  UploadLocalError(this.message, {this.code});

  final String message;

  /// Stable local-vocabulary code for queue drivers ('asset-gone',
  /// 'asset-changed', 'paused', ...); null for one-off local facts. The
  /// UI maps these codes to localized copy; server answers always render
  /// verbatim instead.
  final String? code;

  @override
  String toString() => 'UploadLocalError: $message';
}

/// A cooperative stop in [UploadStopMode.keep] mode: the leg stopped
/// cleanly and the SERVER session is INTACT at [frontier] - the resume
/// anchor (uid + digest + frontier) a queue row persists. Never a
/// success, never a failure: a pause with an address to continue from.
class UploadPaused extends UploadLocalError {
  UploadPaused({
    required this.uid,
    required this.frontier,
    required this.digest,
  }) : super('upload: paused with the session kept open', code: 'paused');

  final String uid;
  final int frontier;
  final String digest;
}

class UploadEngine {
  /// Fired once per leg when the session identity is server-confirmed:
  /// the create receipt (run) or the HEAD probe (resume). Queue drivers
  /// persist {uid, digest} HERE - that is the cross-process resume leg:
  /// a process death after this point reopens THE SAME session. Settable
  /// (not a constructor param) because a queue driver builds the engine
  /// per leg and binds the row-specific persistence callback.
  void Function(String uid, String digest)? onSessionOpened;

  UploadEngine({
    required this.client,
    this.chunkSize = FilesWire.maxChunkBytes,
  });

  final NasdClient client;

  /// Client chunk budget; the server refuses a body over its 8 MiB cap
  /// with 413 (FilesWire.maxChunkBytes pins equality).
  final int chunkSize;

  /// Runs the tus upload orchestration. [onProgress] fires on every
  /// server-confirmed fact; [shouldStop] is consulted between steps and
  /// between chunks; [stopMode] decides whether a stop aborts the server
  /// session (default) or leaves it at the frontier ([UploadPaused]).
  Future<UploadResult> run(
    UploadDraft draft, {
    void Function(UploadProgress progress)? onProgress,
    bool Function()? shouldStop,
    UploadStopMode stopMode = UploadStopMode.abort,
  }) async {
    if (!FilesWire.isValidFileName(draft.fileName)) {
      throw UploadLocalError('upload: invalid file name: "${draft.fileName}"');
    }
    final file = File(draft.localPath);
    final int totalSize;
    try {
      totalSize = await file.length();
    } on FileSystemException catch (e) {
      throw UploadLocalError(
        'upload: local file unreadable: ${e.message}',
        code: 'asset-gone',
      );
    }
    if (totalSize < 0) {
      throw UploadLocalError('upload: negative local file size');
    }

    // (1) digest pass over the actual bytes, sliced - no whole-file load.
    int digestSent = 0;
    final digest = await _digestFile(file, totalSize, (n) {
      digestSent = n;
      onProgress?.call(
        UploadProgress(
          phase: UploadPhase.digest,
          sent: digestSent,
          totalSize: totalSize,
        ),
      );
    });

    // (2) create. tus creation is not idempotent, so any response loss is
    // UNCERTAIN and is never replayed automatically. A 503 may carry the
    // resource Location so the user can adjudicate it explicitly.
    final wirePath = FilesWire.joinWirePath(
      draft.targetDirWire,
      draft.fileName,
    );
    final TusUploadResource created;
    try {
      created = await client.tusCreate(
        totalSize: totalSize,
        rootId: draft.rootId,
        path: wirePath,
        sha256: digest,
      );
    } on ApiError catch (e) {
      if (e.status >= 500 || e.code == gen.ApiErrorCode.OPERATION_UNCERTAIN) {
        return UploadUncertain(
          uid: null,
          session: null,
          fallbackCode: e.code.name,
          fallbackMessage: e.message,
        );
      }
      return UploadFailed(e);
    } on TusUploadError catch (e) {
      if (e.status >= 500 ||
          e.status == 201 ||
          e.code == 'OPERATION_UNCERTAIN') {
        return UploadUncertain(
          uid: e.locationUid,
          session: null,
          fallbackCode: e.code,
          fallbackMessage: e.message,
        );
      }
      return UploadFailed(e);
    } on Exception catch (e) {
      return UploadUncertain(
        uid: null,
        session: null,
        fallbackCode: 'UPLOAD_CREATION_UNCERTAIN',
        fallbackMessage:
            'upload: tus creation outcome is unobservable; no automatic retry was made ($e)',
      );
    }
    onSessionOpened?.call(created.uid, digest);

    // The server publishes zero-byte resources inside creation; there is
    // no empty PATCH. A successful creation response proves publication.
    if (totalSize == 0) {
      onProgress?.call(
        UploadProgress(phase: UploadPhase.committing, sent: 0, totalSize: 0),
      );
      return UploadCommitted(
        UploadCommitReceipt(
          uid: created.uid,
          state: 'COMMITTED',
          publishedPath: wirePath,
        ),
      );
    }

    // The creation response identifies a resource; HEAD confirms its
    // current frontier and length before the first byte is sent.
    final initial = await _headOrResult(created.uid);
    if (initial is UploadResult) return initial;
    final start = initial as TusUploadOffset;
    if (start.totalSize != totalSize) {
      return UploadFailed(
        TusUploadError(
          status: 200,
          code: 'TUS_PROTOCOL_ERROR',
          message:
              'upload: tus HEAD Upload-Length differs from the declared file size',
          body: '',
        ),
      );
    }
    if (start.offset == totalSize) {
      return _uncertainAtFinalOffset(created.uid, start.offset, totalSize);
    }
    return _transfer(
      draft,
      file,
      uid: created.uid,
      digest: digest,
      totalSize: totalSize,
      startOffset: start.offset,
      onProgress: onProgress,
      shouldStop: shouldStop,
      stopMode: stopMode,
    );
  }

  /// Re-opens an EXISTING server resource (the cross-process leg): HEAD's
  /// Upload-Offset is the authority and creation is never replayed against
  /// a live resource. A final offset is ambiguous between COMMITTED and
  /// COMMIT_UNCERTAIN, so it remains UNCERTAIN. Before any byte moves, the
  /// local file must still match the declared SHA-256.
  Future<UploadResult> resume(
    UploadDraft draft, {
    required String uid,
    required String expectedDigest,
    void Function(UploadProgress progress)? onProgress,
    bool Function()? shouldStop,
    UploadStopMode stopMode = UploadStopMode.abort,
  }) async {
    if (!FilesWire.isValidFileName(draft.fileName)) {
      throw UploadLocalError('upload: invalid file name: "${draft.fileName}"');
    }
    final file = File(draft.localPath);
    final int totalSize;
    try {
      totalSize = await file.length();
    } on FileSystemException catch (e) {
      throw UploadLocalError(
        'upload: local file unreadable: ${e.message}',
        code: 'asset-gone',
      );
    }

    // HEAD is the only automatic recovery probe; the old private GET
    // session-state route is deliberately not used by this client.
    final head = await _headOrResult(uid);
    if (head is UploadResult) return head;
    final view = head as TusUploadOffset;
    if (view.offset == view.totalSize) {
      return _uncertainAtFinalOffset(uid, view.offset, view.totalSize);
    }

    // Identity anchor before any byte moves: the local bytes must still
    // be the bytes this session was opened under.
    final digest = await _digestFile(file, totalSize, (n) {
      onProgress?.call(
        UploadProgress(
          phase: UploadPhase.digest,
          sent: n,
          totalSize: totalSize,
        ),
      );
    });
    if (digest != expectedDigest || view.totalSize != totalSize) {
      throw UploadLocalError(
        'upload: local asset bytes no longer match the digest this '
        'session was opened under',
        code: 'asset-changed',
      );
    }
    onSessionOpened?.call(uid, digest);
    return _transfer(
      draft,
      file,
      uid: uid,
      digest: digest,
      totalSize: totalSize,
      startOffset: view.offset,
      onProgress: onProgress,
      shouldStop: shouldStop,
      stopMode: stopMode,
    );
  }

  /// Streams ranges from [startOffset]. The final PATCH publishes; its 204
  /// response is the commit acknowledgement and its Upload-Offset is the
  /// progress fact. Shared by run() and resume().
  Future<UploadResult> _transfer(
    UploadDraft draft,
    File file, {
    required String uid,
    required String digest,
    required int totalSize,
    required int startOffset,
    void Function(UploadProgress progress)? onProgress,
    bool Function()? shouldStop,
    required UploadStopMode stopMode,
  }) async {
    var offset = startOffset;
    onProgress?.call(
      UploadProgress(
        phase: UploadPhase.transferring,
        sent: offset,
        totalSize: totalSize,
      ),
    );

    // One correction per leg. Both the tusd mismatch and a domain frontier
    // race are resolved only after HEAD confirms the current offset.
    var corrections = 1;
    while (offset < totalSize) {
      if (shouldStop?.call() ?? false) {
        await _stopLeg(uid, offset, digest, stopMode);
      }
      final remaining = totalSize - offset;
      final length = remaining < chunkSize ? remaining : chunkSize;
      final finalPatch = length == remaining;
      if (finalPatch) {
        onProgress?.call(
          UploadProgress(
            phase: UploadPhase.committing,
            sent: offset,
            totalSize: totalSize,
          ),
        );
      }
      try {
        final confirmed = await client.tusPatch(
          uid: uid,
          file: file,
          offset: offset,
          length: length,
        );
        if (confirmed <= offset || confirmed > totalSize) {
          return UploadFailed(
            TusUploadError(
              status: 204,
              code: 'TUS_PROTOCOL_ERROR',
              message:
                  'upload: tus PATCH returned an invalid or unchanged Upload-Offset',
              body: '',
            ),
          );
        }
        offset = confirmed;
        onProgress?.call(
          UploadProgress(
            phase: UploadPhase.transferring,
            sent: offset,
            totalSize: totalSize,
          ),
        );
        if (offset == totalSize) {
          return UploadCommitted(
            UploadCommitReceipt(
              uid: uid,
              state: 'COMMITTED',
              publishedPath: FilesWire.joinWirePath(
                draft.targetDirWire,
                draft.fileName,
              ),
            ),
          );
        }
      } on TusUploadError catch (e) {
        if (e.code == 'OPERATION_UNCERTAIN' ||
            e.message.contains('COMMIT_UNCERTAIN')) {
          return UploadUncertain(
            uid: uid,
            session: null,
            fallbackCode: e.code,
            fallbackMessage: e.message,
          );
        }
        if (e.status == 409 &&
            (e.code == 'CHUNK_OFFSET_CONFLICT' ||
                e.code == 'ERR_MISMATCHED_OFFSET') &&
            corrections > 0) {
          corrections--;
          final observed = await _headOrResult(uid);
          if (observed is UploadResult) return observed;
          final head = observed as TusUploadOffset;
          if (head.totalSize != totalSize) {
            return UploadFailed(e);
          }
          if (head.offset == totalSize) {
            return _uncertainAtFinalOffset(uid, head.offset, totalSize);
          }
          offset = head.offset;
          onProgress?.call(
            UploadProgress(
              phase: UploadPhase.transferring,
              sent: offset,
              totalSize: totalSize,
            ),
          );
          continue;
        }
        if (e.code == 'RESOURCE_VERSION_CONFLICT' &&
            e.message ==
                'upload: session is decided and accepts no more chunks') {
          return UploadSessionClosed(
            uid: uid,
            code: e.code,
            message: e.message,
          );
        }
        if (e.status >= 500) {
          final observed = await _headOrResult(uid);
          if (observed is TusUploadOffset &&
              observed.totalSize == totalSize &&
              observed.offset == totalSize) {
            return UploadUncertain(
              uid: uid,
              session: null,
              fallbackCode: e.code,
              fallbackMessage: e.message,
            );
          }
          if (finalPatch && observed is! TusUploadOffset) {
            return UploadUncertain(
              uid: uid,
              session: null,
              fallbackCode: e.code,
              fallbackMessage: e.message,
            );
          }
        }
        return UploadFailed(e);
      } on ApiError catch (e) {
        if (e.status >= 500) {
          final observed = await _headOrResult(uid);
          if (observed is TusUploadOffset &&
              observed.totalSize == totalSize &&
              observed.offset == totalSize) {
            return UploadUncertain(
              uid: uid,
              session: null,
              fallbackCode: e.code.name,
              fallbackMessage: e.message,
            );
          }
          if (finalPatch && observed is! TusUploadOffset) {
            return UploadUncertain(
              uid: uid,
              session: null,
              fallbackCode: e.code.name,
              fallbackMessage: e.message,
            );
          }
        }
        return UploadFailed(e);
      } on Exception catch (e) {
        // The request may have landed even though its response did not.
        // Read the authority before deciding whether the session can resume.
        final observed = await _headOrResult(uid);
        if (observed is TusUploadOffset) {
          if (observed.offset == totalSize) {
            return _uncertainAtFinalOffset(uid, observed.offset, totalSize);
          }
          if (observed.totalSize == totalSize && corrections > 0) {
            corrections--;
            offset = observed.offset;
            onProgress?.call(
              UploadProgress(
                phase: UploadPhase.transferring,
                sent: offset,
                totalSize: totalSize,
              ),
            );
            continue;
          }
          return UploadFailed(e);
        }
        if (finalPatch) {
          return UploadUncertain(
            uid: uid,
            session: null,
            fallbackCode: 'UPLOAD_OUTCOME_UNCERTAIN',
            fallbackMessage:
                'upload: final tus PATCH response was lost and HEAD could not resolve publication ($e)',
          );
        }
        return UploadFailed(e);
      }
    }
    return UploadFailed(
      TusUploadError(
        status: 200,
        code: 'TUS_PROTOCOL_ERROR',
        message: 'upload: tus transfer stopped before the declared length',
        body: '',
      ),
    );
  }

  /// Returns either a HEAD observation or a typed terminal/failure result.
  /// A missing resource before any new bytes is a proven closed session;
  /// all other failed probes preserve their original typed evidence.
  Future<Object> _headOrResult(String uid) async {
    try {
      return await client.tusHead(uid);
    } on TusUploadError catch (e) {
      if (e.status == 404) {
        return UploadSessionClosed(uid: uid, code: e.code, message: e.message);
      }
      return UploadFailed(e);
    } on ApiError catch (e) {
      if (e.status == 404) {
        return UploadSessionClosed(
          uid: uid,
          code: e.code.name,
          message: e.message,
        );
      }
      return UploadFailed(e);
    } on Exception catch (e) {
      return UploadFailed(e);
    }
  }

  UploadUncertain _uncertainAtFinalOffset(
    String uid,
    int offset,
    int totalSize,
  ) => UploadUncertain(
    uid: uid,
    session: null,
    fallbackCode: 'COMMIT_UNCERTAIN',
    fallbackMessage:
        'upload: tus HEAD confirmed Upload-Offset $offset/$totalSize; publication still requires explicit adjudication',
  );

  /// The cooperative-stop tail: abort-mode closes the session and reports
  /// an honest "stopped"; keep-mode throws [UploadPaused] with the resume
  /// anchor (session untouched at the server frontier).
  Future<Never> _stopLeg(
    String uid,
    int frontier,
    String digest,
    UploadStopMode stopMode,
  ) async {
    if (stopMode == UploadStopMode.keep) {
      throw UploadPaused(uid: uid, frontier: frontier, digest: digest);
    }
    await _abortQuietly(uid);
    throw UploadLocalError('upload: stopped by the user', code: 'stopped');
  }

  /// User adjudication of an UNCERTAIN session (the tus 503's named
  /// channel). CONFIRM or ABANDON is sent only after the user chooses it;
  /// this never probes state or retries a transfer.
  Future<gen.UploadSessionView> adjudicate(
    String uid, {
    required bool confirm,
  }) => client.uploadAdjudicate(uid, confirm ? 'CONFIRM' : 'ABANDON');

  /// Aborting a session that just went UNCERTAIN is refused by the server
  /// (abort never races the publish); the caller's stop still stands -
  /// the refusal is swallowed here, the typed answer would be noise on
  /// top of an already-uncertain surface. Called only on user-stop.
  Future<void> _abortQuietly(String uid) async {
    try {
      await client.tusTerminate(uid);
    } on Exception {
      // The session stays server-side; the user's stop is still reported
      // honestly (UploadLocalError above). No fabricated cleanup success.
    }
  }

  /// Streaming SHA-256 in [chunkSize] slices over ONE open handle; the
  /// chunked converter folds slices into the whole-file digest without
  /// ever holding the file (or more than one chunk) in memory.
  Future<String> _digestFile(
    File file,
    int totalSize,
    void Function(int bytesDone) onSlice,
  ) async {
    final collector = _DigestCollector();
    final byteSink = crypto.sha256.startChunkedConversion(collector);
    final raf = await file.open();
    try {
      for (var off = 0; off < totalSize; off += chunkSize) {
        final len = off + chunkSize < totalSize ? chunkSize : totalSize - off;
        byteSink.add(await _readSlice(raf, off, len));
        onSlice(off + len);
      }
    } finally {
      await raf.close();
    }
    byteSink.close();
    return collector.value!.toString();
  }

  static Future<List<int>> _readSlice(
    RandomAccessFile raf,
    int off,
    int len,
  ) async {
    // Explicit positioning: a frontier correction jumps the offset
    // backwards mid-run, so sequential-position reads are not safe.
    await raf.setPosition(off);
    return raf.read(len);
  }
}

/// Collects the single Digest the chunked SHA-256 conversion ends with.
class _DigestCollector implements Sink<crypto.Digest> {
  crypto.Digest? value;

  @override
  void add(crypto.Digest digest) => value = digest;

  @override
  void close() {}
}
