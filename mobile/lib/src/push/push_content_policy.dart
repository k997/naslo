/*
 * Push / OS-notification content hygiene (naslo-0t4.5.8 acceptance 2).
 *
 * Product line (cut from this repo's semantics, architecture.md §11.3):
 *   - the in-app notification list is the AUTHENTICATED fact source and
 *     renders server rows verbatim (uty.6, notifications_screen.dart) -
 *     it is NOT governed here;
 *   - everything that becomes visible WITHOUT authentication (the OS
 *     notification surface: lock screen, notification shade, watch
 *     mirrors) is the thin "尽力送达提示" channel and must carry ONLY
 *     generic text plus opaque routing ids. This file is the single gate
 *     that surface passes through.
 *
 * The explicit sensitive list (钉测清单, one class per acceptance concern):
 *
 *   1. credentialMaterial  - session/CSRF cookie material, Authorization
 *      or Set-Cookie headers, bearer tokens. The session cookie IS this
 *      client's credential (nas_credential_vault.dart); it has no
 *      business on a lock screen, ever.
 *   2. observationToken    - the server's "tok:<path>:<gen>" object
 *      observations (files wire). An observation is not an authorization,
 *      but it names an object and a generation: routing data, not copy.
 *   3. filePath            - filesystem paths and file names (name plus a
 *      known extension, or an absolute NAS path prefix). File names are
 *      the user's private metadata - a notification says WHAT HAPPENED,
 *      never WHICH FILE.
 *
 * subjectRef (which may be a path), lastError (which may quote server
 * internals) and every other fact-source column are structurally excluded
 * from the draft builder: it never reads them, so they cannot leak.
 *
 * The payload allowlist mirrors what the future NAS->FCM/APNs relay is
 * allowed to put on the wire (see README T7 evaluation): uid/kind/
 * severity/title/body only. The client-side encoder + detector pin that
 * contract locally so it cannot drift when the relay lands.
 */
import 'package:nasd_api/api.dart' as gen;

/// The sensitive-content classes (the pinned list, in full).
enum SensitiveContentClass { credentialMaterial, observationToken, filePath }

/// Typed refusal to render/forward text on the unauthenticated surface.
class PushContentRefusal implements Exception {
  PushContentRefusal(this.clazz, this.field);

  /// Which pinned class matched.
  final SensitiveContentClass clazz;

  /// The payload field the text came from ('title'/'body'/...).
  final String field;

  @override
  String toString() =>
      'push content: $field refused ($clazz) - sensitive content never '
      'renders on the notification surface';
}

/// One OS-notification draft: exactly what may reach the lock screen.
class LocalNotificationDraft {
  const LocalNotificationDraft({
    required this.uid,
    required this.title,
    required this.body,
  });

  /// Opaque routing id (deep-link anchor for the tap->re-auth flow).
  final String uid;
  final String title;
  final String body;
}

class PushContentPolicy {
  PushContentPolicy._();

  /// The push payload allowlist, verbatim: nothing else may be added.
  static Map<String, Object?> encodePayload({
    required String uid,
    required String kind,
    required String severity,
    required String title,
    required String body,
  }) {
    _requireClean('title', title);
    _requireClean('body', body);
    return <String, Object?>{
      'uid': uid,
      'kind': kind,
      'severity': severity,
      'title': title,
      'body': body,
    };
  }

  /// The OS-notification draft from a fact-source row. [fallbackTitle]/
  /// [fallbackBody] (localized generic copy) replace ANY field that trips
  /// the detector: the notification still arrives (best-effort channel),
  /// its content does not.
  static LocalNotificationDraft draftFromRecord(
    gen.NotificationRecord record, {
    required String fallbackTitle,
    required String fallbackBody,
  }) {
    final title = inspect(record.title) == null ? record.title : fallbackTitle;
    final body = _bodyFor(record, fallbackBody);
    return LocalNotificationDraft(uid: record.uid, title: title, body: body);
  }

  /// The detector. null = clean; non-null = the pinned class that matched.
  static SensitiveContentClass? inspect(String text) {
    for (final p in _credentialPatterns) {
      if (p.hasMatch(text)) return SensitiveContentClass.credentialMaterial;
    }
    if (_observationTokenPattern.hasMatch(text)) {
      return SensitiveContentClass.observationToken;
    }
    if (_fileExtensionPattern.hasMatch(text) ||
        _absolutePathPattern.hasMatch(text)) {
      return SensitiveContentClass.filePath;
    }
    return null;
  }

  static String _bodyFor(
    gen.NotificationRecord record,
    String fallbackBody,
  ) {
    // lastError is a delivery fact for the AUTHENTICATED screen (uty.6);
    // it never joins the notification surface even when clean.
    var body = record.body;
    if (inspect(body) != null) body = fallbackBody;
    return body;
  }

  static void _requireClean(String field, String text) {
    final clazz = inspect(text);
    if (clazz != null) throw PushContentRefusal(clazz, field);
  }

  /// (1) Credential material: cookie names this client lives by, auth
  /// headers, bearer shapes.
  static final List<RegExp> _credentialPatterns = <RegExp>[
    RegExp(r'naslo_session', caseSensitive: false),
    RegExp(r'naslo_csrf', caseSensitive: false),
    RegExp(r'authorization\s*:', caseSensitive: false),
    RegExp(r'set-cookie\s*:', caseSensitive: false),
    RegExp(r'\bcookie\s*:', caseSensitive: false),
    RegExp(r'\bbearer\s+[A-Za-z0-9._~+/=-]+', caseSensitive: false),
  ];

  /// (2) The files-wire observation token shape (`tok:<path>:<gen>`).
  static final RegExp _observationTokenPattern =
      RegExp(r'\btok:[^:\s]+:\d+\b');

  /// (3a) A known file extension = a file name. The list is the product
  /// cut (NAS media/archive/document formats); "word.word" prose without
  /// a listed extension is not pinned as sensitive.
  static final RegExp _fileExtensionPattern = RegExp(
    r'\.(jpg|jpeg|png|gif|webp|bmp|heic|heif|tif|tiff|pdf|docx?|xlsx?|pptx?'
    r'|odt|ods|odp|zip|7z|rar|tar|gz|tgz|bz2|xz|zst|mp3|flac|ogg|wav|m4a'
    r'|mp4|mkv|avi|mov|webm|iso|img|dmg|apk|deb|rpm|sqlite3?|db|log|ya?ml'
    r'|json|xml|csv|md|txt|bak|conf)(?![A-Za-z0-9])',
    caseSensitive: false,
  );

  /// (3b) Absolute POSIX path prefixes a NAS realistically owns (wire
  /// paths and mount points; "and/or" style prose does not match).
  static final RegExp _absolutePathPattern = RegExp(
    r'(?:^|[\s(\[「【])/(?:data|mnt|home|srv|var|etc|opt|tmp|dev|proc|users'
    r'|volume[0-9]*)/',
    caseSensitive: false,
  );
}
