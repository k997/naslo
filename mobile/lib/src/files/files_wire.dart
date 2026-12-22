/*
 * Files/transfer wire constants and pure path helpers (naslo-0t4.5.4;
 * root resolution reworked by naslo-i6yt).
 *
 * Single source of truth for the mobile client's files-plane out-of-band
 * pins, each cited to the backend file that fixes the value:
 *
 *  - the view root id: NOT pinned here anymore. The spec ships the roots
 *    enumeration face (GET /api/v1/files/roots, docs/api/openapi.yaml;
 *    internal/api/files_roots.go) and the backend registers spc-* roots
 *    per assembly. Every wire request resolves its rootId at session
 *    time from that enumeration (single root -> direct selection,
 *    several -> presented by name); a pinned literal would go stale the
 *    moment the assembly's registration or the principal's effective
 *    authorization changes. The virtual aggregate root id is listed but
 *    NOT addressable (verbs refuse it typed) - see files_roots.dart.
 *
 *  - the chunk budget: 8 MiB, the transport-side cap of
 *    internal/api/upload.go MaxUploadChunkBytes; identical to web's
 *    MAX_UPLOAD_CHUNK_BYTES (web/src/api/upload.ts). A chunk at exactly
 *    the cap is legal ("> cap" is what 413s); the client never exceeds.
 *
 * Wire paths are ROOT-RELATIVE ("" addresses the root; a leading slash is
 * a 422 per normalizeReadPath, internal/api/files.go). The UI speaks
 * display paths ("/" = root); displayToWirePath/joinWirePath here are the
 * mobile twin of web filesApp paths.ts.
 */
abstract final class FilesWire {
  /// Client chunk budget == server transport cap (internal/api/upload.go
  /// MaxUploadChunkBytes; web MAX_UPLOAD_CHUNK_BYTES).
  static const int maxChunkBytes = 8 << 20;

  /// Download window: the Range leg size. Same budget as uploads - the
  /// server streams each section off the opened fd (internal/api/files.go
  /// handleRead), so window size is purely a client policy; 8 MiB keeps a
  /// failed leg's re-issue cheap and progress honest.
  static const int downloadWindowBytes = 8 << 20;

  /// Max bytes of a refusal body the client reads before decoding the
  /// envelope (the backend's JSON bodies are all bounded far below this;
  /// the cap only stops a hostile peer from streaming forever).
  static const int maxRefusalBodyBytes = 64 << 10;

  /// Root-relative join. "" (the root) + name -> name.
  static String joinWirePath(String dirWire, String name) =>
      dirWire.isEmpty ? name : '$dirWire/$name';

  /// Display path ("/" = root) -> wire path (root-relative, "" = root).
  /// Byte-exact passthrough beyond the slash strip, same as web
  /// displayToWirePath: no normalization, no folding.
  static String displayToWirePath(String display) {
    if (display == '/' || display.isEmpty) return '';
    assert(display.startsWith('/'), 'display paths are absolute');
    return display.substring(1);
  }

  /// Wire path -> display path.
  static String wireToDisplayPath(String wire) => '/$wire';

  /// Parent display path ('/a/b' -> '/a', '/a' -> '/', '/' -> '/').
  static String parentDisplayPath(String display) {
    if (display == '/') return '/';
    final idx = display.lastIndexOf('/');
    return idx <= 0 ? '/' : display.substring(0, idx);
  }

  /// The last segment of a display path ('/' -> '').
  static String displayNameOf(String display) {
    if (display == '/') return '';
    return display.substring(display.lastIndexOf('/') + 1);
  }

  /// A file name that may join a wire path: one plain segment, byte-exact
  /// (the fd-level datapath re-validates; this is the client-side shape
  /// gate so a bogus draft dies locally before any server call).
  static bool isValidFileName(String name) {
    if (name.isEmpty || name.length > 255) return false;
    if (name.contains('/') || name.contains('\\')) return false;
    if (name == '.' || name == '..') return false;
    if (name.contains('\x00')) return false;
    return true;
  }
}
