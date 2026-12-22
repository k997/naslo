/*
 * Files root resolution (naslo-i6yt): every files-plane wire request
 * addresses a registered Storage root (spc-*), enumerated per session
 * from GET /api/v1/files/roots (contract: internal/api/files_roots.go).
 * No root id is pinned client-side: the registered set and the
 * principal's effective authorization both change, and a stale literal
 * would be a typed refusal at best and silent misdirection at worst.
 *
 * The outcome is TRI-STATE plus the honest empty state (the server's
 * empty roots array is an answer, not an error - internal/api/
 * files_roots.go handleRoots):
 *
 *   ready       - at least one addressable root; the UI selects (single
 *                 root direct, several by name). The virtual aggregate
 *                 root (virtualRootId, 'vroot:aggregate') is NOT
 *                 addressable - every read/write verb refuses it typed -
 *                 so it is filtered OUT here, structurally, before any
 *                 caller can offer it as a destination.
 *   refused     - the server ANSWERED with a typed refusal envelope
 *                 (ApiError): rendered verbatim by the caller, never
 *                 reshaped, never retried blind.
 *   unreachable - transport-level failure ("no envelope at all"): a
 *                 different fact from a refusal, kept a different type.
 *                 There is NO fabricated default root to fall back to -
 *                 entry refuses instead (honest degradation).
 *   empty       - the session covers no Storage. Honest empty answer;
 *                 the UI presents it as such, never an error.
 */

import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';

sealed class FilesRootsOutcome {
  const FilesRootsOutcome();
}

/// At least one addressable root, server order preserved (the client
/// never re-sorts server answers).
class FilesRootsReady extends FilesRootsOutcome {
  const FilesRootsReady(this.roots, this.virtualRootId);

  final List<gen.FilesRoot> roots;

  /// The aggregate-view marker echoed by the server ('vroot:aggregate');
  /// listed for vocabulary only - it is not in [roots] and never
  /// addressable.
  final String virtualRootId;
}

/// The server refused the enumeration (typed envelope, verbatim below).
class FilesRootsRefused extends FilesRootsOutcome {
  const FilesRootsRefused(this.error);

  final ApiError error;
}

/// The enumeration never got an envelope (DNS/refused/TLS/timeout).
class FilesRootsUnreachable extends FilesRootsOutcome {
  const FilesRootsUnreachable(this.error);

  final Object error;
}

/// The session covers no Storage: the server's honest empty answer.
class FilesRootsEmpty extends FilesRootsOutcome {
  const FilesRootsEmpty();
}

/// Enumerates the session's addressable roots. Transport failures are
/// caught here so every caller gets the same typed triage; a typed
/// server refusal is caught too (it is an ANSWER) - anything else
/// propagates (a client bug must surface).
Future<FilesRootsOutcome> resolveFilesRoots(NasdClient client) async {
  final gen.FilesRootsView view;
  try {
    view = await client.filesRoots();
  } on ApiError catch (e) {
    return FilesRootsRefused(e);
  } on Exception catch (e) {
    return FilesRootsUnreachable(e);
  }
  final addressable =
      view.roots.where((r) => r.id != view.virtualRootId).toList();
  if (addressable.isEmpty) {
    return const FilesRootsEmpty();
  }
  return FilesRootsReady(addressable, view.virtualRootId);
}
