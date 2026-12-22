/*
 * Download over the files read plane (naslo-0t4.5.4; wire contract:
 * internal/api/files.go handleRead, mobile twin of web transferRunner's
 * download leg - with one honest upgrade: the leg rides the read face's
 * single-section Range support instead of one unbounded stream).
 *
 * Why Range windows: the read endpoint answers "bytes start-end" with 206
 * + Content-Range streamed off the opened fd. Windowed legs mean a failed
 * or stopped download leaves the durable partial on disk and resume is a
 * server-anchored fact (the next window), not client optimism. The size
 * comes from filesStat FIRST - the documented stat->read observation
 * chain, and the same call that refreshes/validates the objectToken.
 *
 * Failure surface, no blind retries:
 *   - stat refusals are typed (404/403/410 OBJECT_*) and surface verbatim;
 *     a drifted token replans by re-stat, never by re-reading with a stale
 *     observation.
 *   - a failed window keeps the partial file and reports bytesDone; the
 *     CALLER decides to resume (re-invoke with startFrom = bytesDone) or
 *     drop - the runner never auto-retries.
 *   - RANGE_NOT_SATISFIABLE (416, object shrank server-side mid-download)
 *     surfaces verbatim; the replan is a fresh stat, not a retry.
 *
 * Memory: bytes flow window->sink in ~64 KiB stream chunks; nothing
 * file-sized is ever held in memory.
 */
import 'dart:io' show File, FileMode, IOSink;

import 'package:http/http.dart' as http;
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';
import 'files_wire.dart';

class DownloadDraft {
  DownloadDraft({
    required this.rootId,
    required this.dirWire,
    required this.fileName,
    required this.destPath,
    this.objectToken,
    this.startFrom = 0,
  });

  final String rootId;

  /// Root-relative directory ("" = root); [fileName] joins it.
  final String dirWire;
  final String fileName;

  /// Local destination. Resume appends to this file; callers hand a
  /// ".part" path and rename on success.
  final String destPath;

  /// Observation from the listing/detail the user acted on. Revalidated
  /// server-side; drift is a typed 410, never a silent wrong-bytes read.
  final String? objectToken;

  /// Resume anchor (bytes already durable on disk from prior legs).
  final int startFrom;
}

sealed class DownloadResult {
  const DownloadResult();
}

class DownloadCommitted extends DownloadResult {
  const DownloadCommitted({required this.bytesWritten, required this.size});

  final int bytesWritten;
  final int size;
}

class DownloadFailed extends DownloadResult {
  const DownloadFailed({required this.error, required this.bytesDone});

  /// ApiError for typed refusals; the transport exception for "no
  /// envelope at all" (never reshaped into a fake envelope).
  final Object error;

  /// Durable bytes on disk - the resume anchor for the caller.
  final int bytesDone;
}

/// Runner-scoped progress: [received] is bytes confirmed written to the
/// local sink; [total] is the stat-observed size (null until stat lands).
class DownloadProgress {
  const DownloadProgress({required this.received, required this.total});

  final int received;
  final int? total;
}

class DownloadRunner {
  DownloadRunner({required this.client, this.windowBytes = FilesWire.downloadWindowBytes});

  final NasdClient client;
  final int windowBytes;

  Future<DownloadResult> run(
    DownloadDraft draft, {
    void Function(DownloadProgress progress)? onProgress,
    bool Function()? shouldStop,
  }) async {
    if (!FilesWire.isValidFileName(draft.fileName)) {
      throw DownloadFailed(
        error: ArgumentError('download: invalid file name: "${draft.fileName}"'),
        bytesDone: draft.startFrom,
      );
    }
    final wirePath = FilesWire.joinWirePath(draft.dirWire, draft.fileName);

    // (1) stat: the authoritative size + a FRESH observation token. The
    // caller's listing token may be stale by minutes; stat is the replan
    // point and its token is what the reads quote.
    final gen.FilesStatResponse stat;
    try {
      stat = await client.filesStat(
        rootId: draft.rootId,
        path: wirePath,
        objectToken: draft.objectToken,
      );
    } on ApiError catch (e) {
      return DownloadFailed(error: e, bytesDone: draft.startFrom);
    } on Exception catch (e) {
      return DownloadFailed(error: e, bytesDone: draft.startFrom);
    }
    if (stat.isDir) {
      // Local fact, not a server answer: a directory has no byte stream.
      // Never dressed up as a fabricated envelope.
      return DownloadFailed(
        error: StateError('download: path is a directory'),
        bytesDone: draft.startFrom,
      );
    }
    final total = stat.size;
    onProgress?.call(DownloadProgress(received: draft.startFrom, total: total));

    // startFrom == 0 means a FRESH transfer: truncate any stale .part a
    // failed leg left behind (appending would stitch stale+fresh bytes and
    // still report committed, naslo-o3wr). A resume (startFrom > 0) is the
    // one case where appending is the intended semantics.
    final sink = File(draft.destPath).openWrite(
      mode: draft.startFrom > 0 ? FileMode.append : FileMode.write,
    );
    var written = draft.startFrom;
    try {
      // Zero-byte file: nothing to read; the .part IS the file.
      while (written < total) {
        if (shouldStop?.call() ?? false) {
          return DownloadFailed(
            error: StateError('download: stopped by the user'),
            bytesDone: written,
          );
        }
        final end =
            written + windowBytes < total ? written + windowBytes : total;
        // Range end is INCLUSIVE per the read face's contract
        // ("bytes start-end" -> Content-Range: bytes start-end/size).
        final err = await _runWindow(
          draft: draft,
          wirePath: wirePath,
          token: stat.objectToken,
          startInclusive: written,
          endInclusive: end - 1,
          sink: sink,
          onBytes: (n) {
            written = n;
            onProgress?.call(DownloadProgress(received: written, total: total));
          },
        );
        if (err != null) {
          return DownloadFailed(error: err, bytesDone: written);
        }
      }
      return DownloadCommitted(bytesWritten: written, size: total);
    } on Exception catch (e) {
      // Transport failure mid-window: the partial stays; the caller decides.
      return DownloadFailed(error: e, bytesDone: written);
    } finally {
      await sink.flush();
      await sink.close();
    }
  }

  /// One Range window. Returns null on success, or the typed/transport
  /// error to surface. Progress callback carries the running total.
  Future<Object?> _runWindow({
    required DownloadDraft draft,
    required String wirePath,
    required String token,
    required int startInclusive,
    required int endInclusive,
    required IOSink sink,
    required void Function(int bytesWritten) onBytes,
  }) async {
    final http.StreamedResponse res;
    try {
      res = await client.filesReadStream(gen.FilesReadRequest(
        rootId: draft.rootId,
        path: wirePath,
        objectToken: token,
        range: 'bytes=$startInclusive-$endInclusive',
      ));
    } on ApiError catch (e) {
      return e;
    } on Exception catch (e) {
      return e;
    }
    // 200 (server ignored the range and sent everything) is accepted as
    // the full tail ONLY when the window starts at 0; otherwise the
    // answer does not match the request - surfaced, never stitched.
    if (res.statusCode != 206 && !(res.statusCode == 200 && startInclusive == 0)) {
      try {
        final sub = res.stream.listen((_) {});
        await sub.cancel();
      } on Exception {
        // drain failure is irrelevant - the refusal is what surfaces
      }
      return StateError(
          'download: unexpected read status ${res.statusCode} for a ranged leg');
    }
    // Accumulate across the window's stream chunks: one frame is NOT the
    // whole window (a real server streams many small frames), so progress
    // must carry start + the running window total, never start + the last
    // frame's length (naslo-25vl).
    var windowWritten = 0;
    await for (final chunk in res.stream) {
      sink.add(chunk);
      windowWritten += chunk.length;
      onBytes(startInclusive + windowWritten);
    }
    return null;
  }
}
