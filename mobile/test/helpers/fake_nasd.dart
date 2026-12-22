/*
 * Contract-pinned fake nasd (loopback) for host-side tests.
 *
 * This is a TEST DOUBLE, not a mirror of the server implementation: it
 * replays the wire behaviour documented in docs/api/openapi.yaml and
 * internal/api/{setup,auth,csrf,account_sessions}.go exactly enough to
 * pin the mobile client's contract:
 *   - login 200 issues naslo_session (Path=/api, HttpOnly, Secure) +
 *     naslo_csrf (Path=/); 401 refusals share one shape; the TOTP-enabled
 *     account without a code answers the fixed second-factor message;
 *   - the CSRF gate: unsafe methods carrying a session cookie must echo
 *     X-CSRF-Token == naslo_csrf, else 403 PERMISSION_DENIED;
 *   - sessions list/revoke and logout (Max-Age=0 on both cookies);
 *   - login backoff: 503 SERVER_BUSY with details.retryAfterSeconds;
 *   - T4 (naslo-0t4.5.4) + naslo-y9rm: a tiny virtual FS behind the files
 *     read plane and tus creation/HEAD/PATCH/DELETE transfer plane, plus
 *     explicit adjudication. It pins metadata, server offsets, streaming
 *     request headers, frontier-conflict and publish-window (503 UNCERTAIN)
 *     behavior. Refusal shapes replay internal/api/{files,upload_tus}.go.
 *
 * Every request's method/path/headers are recorded for pins.
 */
import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math' show Random;

import 'package:crypto/crypto.dart' show sha256;

class FakeNasSession {
  FakeNasSession({
    required this.cookieValue,
    required this.csrf,
    required this.id,
    required this.issuedAt,
  });

  final String cookieValue;
  final String csrf;
  final String id; // 12-hex displayable prefix
  final DateTime issuedAt;
  bool revoked = false;
}

class RecordedRequest {
  RecordedRequest(
    this.method,
    this.path,
    this.headers,
    this.body, [
    this.rawBody = const <int>[],
  ]);

  final String method;
  final String path;
  final Map<String, String> headers;
  final String body;

  /// Raw bytes (chunk bodies are binary; utf8 decoding is lossy there).
  final List<int> rawBody;

  String? header(String name) => headers[name] ?? headers[name.toLowerCase()];
}

class FakeNasd {
  FakeNasd({
    this.loginName = 'admin',
    this.password = 'correct horse',
    this.totpEnrolled = false,
    this.totpSecret = 'JBSWY3DPEHPK3PXP',
    this.totpCode = '123456',
    this.backoffSeconds = 0,
  }) : totpActive = totpEnrolled;

  final String loginName;
  final String password;
  final bool totpEnrolled;
  final String totpSecret;
  final String totpCode;

  /// The LIVE second-factor state (starts at [totpEnrolled]; a successful
  /// enable flips it on, a successful disable flips it off) — the login
  /// gate and the reauth issue gate both consult THIS, not the frozen
  /// constructor flag, so the enrol→disable lifecycle stays honest.
  bool totpActive;

  /// >0 turns the next login attempt into a 503 SERVER_BUSY backoff
  /// refusal (consumed on use).
  int backoffSeconds;

  /// Reauth tickets issued by POST /api/v1/account/reauth (naslo-zzmh):
  /// ticket -> bound {'operation', 'target'}. The enable/disable verbs
  /// consume a ticket ONLY from this map (present, issued, unconsumed,
  /// verb- and uid-bound); anything else answers the server's typed 428
  /// (internal/api/reauth.go ReserveReauth + totp.go
  /// reserveSensitiveMutation, replayed narrowly — a test double, not a
  /// mirror).
  final Map<String, Map<String, String>> reauthTickets = {};

  /// Counter for minted reauth tickets (64-hex wire shape).
  int _reauthTicketCounter = 0;

  final Map<String, FakeNasSession> _byCookie = {};
  final List<RecordedRequest> log = [];
  HttpServer? _server;
  var _sessionCounter = 0;

  // --- Files read plane + transfer plane state (naslo-0t4.5.4) ---------
  //
  // A tiny virtual FS: files keyed by WIRE path (root-relative), dirs
  // implicit from file paths plus explicit seeds. Tokens quote
  // 'tok:<path>:<gen>'; every write bumps the path's generation, so a
  // stale token answers OBJECT_DRIFTED exactly like the identity-anchored
  // backend face. Upload sessions accumulate bytes server-side; a commit
  // publishes into the virtual FS so "upload then browse" composes.

  // naslo-i6yt: the read plane validates rootId against the REGISTERED
  // roots below (never one pinned id), the roots enumeration face is
  // served (GET /api/v1/files/roots, FilesRootsView shape), and upload
  // create requires rootId exactly like internal/api/upload.go.

  /// Registered Storage roots (internal/api/files_roots.go projection).
  /// The default deliberately does NOT reuse any historical client-pinned
  /// id ('data'): a client literal that survived the resolution rework
  /// would answer 404 instead of passing silently.
  final List<Map<String, Object?>> fileRootRows = [
    {'id': 'spc-fake-1', 'name': '数据盘'},
  ];

  /// Injected refusal for the NEXT GET /api/v1/files/roots call.
  Map<String, Object?>? nextRootsRefusal;

  /// The first registered root's id (test-side resolution shortcut; the
  /// CLIENT must go through the enumeration face, and the UI tests do).
  String get defaultFilesRootId => fileRootRows.first['id']! as String;

  final Map<String, List<int>> fsFiles = {};
  final Set<String> fsDirs = {};
  final Map<String, int> fsGen = {};
  final Map<String, FakeUpload> uploads = {};
  var _uploadCounter = 0;
  var fsTime = DateTime(2026, 1, 1, 12);

  /// Next list call carrying a cursor answers 410 RESCAN_REQUIRED (the
  /// "cannot honor the continuation" pin; the client's only legal move is
  /// a fresh listing from the head).
  bool refuseListCursorWithRescan = false;

  // --- naslo-sykx preview plane + conditional update state ---------------

  /// The POST /api/v1/files/preview/capabilities answer. Default mirrors
  /// the shipped build: image+text on, video off (无宿主能力探测缝),
  /// engine default budgets (internal/domain/content/preview.go).
  Map<String, Object?> previewCapabilitiesAnswer = const {
    'preview': {'image': true, 'text': true, 'video': false},
    'thumbnail': {'image': true},
    'limits': {
      'maxPreviewBytes': 67108864,
      'maxTextSampleBytes': 262144,
      'maxThumbnailSourceBytes': 33554432,
    },
  };

  /// Preview-face bytes by WIRE path with the sniffed Content-Type.
  /// Presence decides success; absence answers the typed 422 the real
  /// face gives content it cannot classify.
  final Map<String, ({String mime, List<int> bytes})> previewBytes = {};

  /// Overrides the DEFAULT sniffed answer for the NEXT preview call:
  /// a typed refusal envelope (e.g. 413 PAYLOAD_TOO_LARGE) replayed
  /// verbatim.
  Map<String, Object?>? nextPreviewRefusal;

  /// POST /api/v1/files/update pins.
  Map<String, Object?>? nextUpdateRefusal;

  /// While set, the next conditional update WITH a valid token answers
  /// 409 RESOURCE_VERSION_CONFLICT anyway (the concurrent-writer race).
  bool conflictNextUpdate = false;

  /// Content served for text samples / full reads by WIRE path; a text
  /// preview answers the head up to the sample budget (trimmed to a
  /// UTF-8 boundary exactly like the engine).
  List<int> _textSampleOf(String rel) {
    final bytes = fsFiles[rel] ?? const <int>[];
    const budget = 262144;
    if (bytes.length <= budget) return bytes;
    var cut = budget;
    while (cut > 0 && (bytes[cut] & 0xC0) == 0x80) {
      cut--;
    }
    return bytes.sublist(0, cut);
  }


  /// Injected refusal for the NEXT files/list call (typed-failure pins).
  Map<String, Object?>? nextListRefusal;

  /// EVERY chunk answers 409 CHUNK_OFFSET_CONFLICT while set (pins the
  /// "second conflict fails the leg" bound).
  bool conflictEveryChunk = false;

  /// Next chunk answers 409 CHUNK_OFFSET_CONFLICT EVEN IF the offset was
  /// correct (pins the re-read-the-frontier correction path without the
  /// client racing itself).
  bool failNextChunkWithConflict = false;

  /// The next PATCH races with another accepted write of this request's
  /// prefix before its Upload-Offset is checked. This pins tusd's
  /// ERR_MISMATCHED_OFFSET response and the client's HEAD correction.
  int advanceFrontierBeforeNextPatch = 0;

  // --- T5 (naslo-0t4.5.6) state: the deterministic mid-leg halt. --------
  //
  // armChunkHold(n) makes the Nth chunk request (1-based, counted across
  // all sessions since the arm) WAIT on chunkHoldGate before answering;
  // chunkHeld completes the moment the handler is actually waiting. The
  // queue tests pause the runner while the leg is PROVABLY mid-air (no
  // sleeps, no races), then release the gate.
  Completer<void>? chunkHoldGate;
  Completer<void>? chunkHeld;
  int? _chunkHoldAt;
  int _chunksSinceArm = 0;

  void armChunkHold(int nth) {
    chunkHoldGate = Completer<void>();
    chunkHeld = Completer<void>();
    _chunkHoldAt = nth;
    _chunksSinceArm = 0;
  }

  void releaseChunkHold() {
    chunkHoldGate?.complete();
    chunkHoldGate = null;
    chunkHeld = null;
    _chunkHoldAt = null;
  }

  // --- T6 (naslo-0t4.5.7) state: status / notifications / operations /
  //     backup / sync read planes + the SSE stream leg. -------------------

  /// GET /api/v1/status answer body (canonical shape per status.go).
  Map<String, Object?>? statusView;

  /// Module rows GET /api/v1/capabilities answers (naslo-l52m ②;
  /// capabilities.go wire shape). Default = a fully wired deployment -
  /// every module listed with all four axes true - so the content faces'
  /// happy paths are unchanged. A test needing the not-installed guidance
  /// clears an axis on the row it rides (that is exactly what the real
  /// face does: `available` is the registered-upstream-instance probe).
  List<Map<String, Object?>> capabilityModules = <Map<String, Object?>>[
    for (final id in const <String>[
      'files',
      'photos',
      'media',
      'sync',
      'backup',
      'snapshots',
      'external-backup',
      'search',
      'notify',
      'manager',
    ])
      <String, Object?>{
        'id': id,
        'installed': true,
        'enabled': true,
        'available': true,
        'permitted': true,
      },
  ];

  /// Injected refusal for the NEXT GET /api/v1/capabilities call.
  Map<String, Object?>? nextCapabilitiesRefusal;

  /// In-app notification rows (arrival order, newest first). readAt null
  /// = unread; occurrences/lastError ride through verbatim.
  final List<Map<String, Object?>> notificationRows = [];

  /// Injected refusal for the NEXT notifications face call.
  Map<String, Object?>? nextNotificationsRefusal;

  /// Operation rows (newest first).
  final List<Map<String, Object?>> operationRows = [];

  /// Injected refusal for the NEXT operations cancel call.
  Map<String, Object?>? nextCancelRefusal;

  /// When set, a successful cancel records the ledger but leaves the row
  /// in its CURRENT state (the hub's honest running-leg receipt: the
  /// request is delivered, the terminal state lands later).
  bool cancelReceiptStaysRunning = false;

  /// Cancel ledger: key -> recorded outcome (same key+uid replays; same
  /// key + other uid -> IDEMPOTENCY_KEY_REUSED, the wire contract).
  final Map<String, String> _cancelLedger = {};

  /// Backup task rows (read-only face).
  final List<Map<String, Object?>> backupTaskRows = [];

  /// Restore points keyed by task uid (naslo-zq7a).
  final Map<String, List<Map<String, Object?>>> backupPointRows = {};

  /// Sync conflicts keyed by job uid (naslo-zq7a).
  final Map<String, List<Map<String, Object?>>> syncConflictRows = {};

  /// Sync job rows (T2 read plane).
  final List<Map<String, Object?>> syncJobRows = [];

  // --- T7 (naslo-0t4.5.8) state: push device association face -----------
  //     (shapes replay internal/api/push_devices.go + the domain upsert:
  //     token UNIQUE, same-token re-register = ownership transfer with
  //     created_at preserved).

  /// Registered device rows (registration order).
  final List<Map<String, Object?>> pushDeviceRows = [];

  /// Injected refusal for the NEXT push-devices face call.
  Map<String, Object?>? nextPushRefusal;

  /// While set, DELETE answers 204 but the row survives - pins the
  /// client's 写后必观察 re-read (typed UNCERTAIN, record kept).
  bool pushDeregisterLeavesRow = false;

  var _pushDeviceCounter = 0;
  var pushDeviceClock = DateTime(2026, 1, 1, 9);

  // --- Phase 4 (naslo-3wkv) state: the content-plane faces the
  //     relocated app consumes. The apps face is GONE: contentd answers
  //     typed 404 on /api/v1/apps (routeprobe_test.go) and the fake
  //     mirrors that absence - any stray apps call lands in the default
  //     NOT_FOUND below.

  /// Photos timeline rows: {timeBucket, count, assets:[{id}]}.
  final List<Map<String, Object?>> photoBucketRows = [];

  /// Per-asset metadata views (PhotosAssetView shape).
  final Map<String, Map<String, Object?>> photoAssetViews = {};

  /// Render bytes by 'assetId|size' (thumbnail|preview); unlisted pairs
  /// answer a fixed 2x2 JPEG-ish byte marker.
  final Map<String, List<int>> photoRenderBytes = {};

  /// Injected refusal for the NEXT photos face call.
  Map<String, Object?>? nextPhotosRefusal;

  /// Album rows (PhotosAlbumView shape; naslo-zq7a).
  final List<Map<String, Object?>> photoAlbumRows = [];

  /// Album-scoped timeline rows keyed by album id (naslo-zq7a): the
  /// album face lists an album's assets through the timeline face with
  /// the albumId filter - the server's real contract.

  final Map<String, List<Map<String, Object?>>> photoAlbumBucketRows = {};

  /// Recorded single-asset writes: PUT id + json body (naslo-zq7a).
  final List<String> photoAssetUpdates = [];

  /// Recorded trash requests (asset ids, naslo-zq7a).
  final List<String> photoTrashRequests = [];

  /// Original/video bytes by asset id (naslo-zq7a).
  final Map<String, List<int>> photoOriginalBytes = {};

  /// The /api/media/home answer (canonical shape).
  Map<String, Object?>? mediaHomeView;

  /// Library rows (MediaLibraryView shape).
  final List<Map<String, Object?>> mediaLibraryRows = [];

  /// Item rows (MediaItemView shape, incl. isFolder/parentId/type).
  final List<Map<String, Object?>> mediaItemRows = [];

  /// Injected refusal for the NEXT media face call.
  Map<String, Object?>? nextMediaRefusal;

  /// The prepare answer (MediaPlaybackPlan shape); a computed DirectPlay
  /// plan is answered when unset.
  Map<String, Object?>? mediaPlaybackPlan;

  /// Recorded playback reports: 'verb:item:playSessionId:positionTicks'.
  final List<String> mediaPlaybackReports = [];

  /// Bytes served by the ticket resource route.
  List<int> mediaResourceBytes = tinyPng;

  /// A valid 1x1 PNG: render routes answer DECODABLE image bytes so the
  /// widget tests exercise the real render path (undecodable bytes would
  /// only exercise the error builder).
  static const List<int> tinyPng = [
    0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
    0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
    0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
    0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xf0, 0xff,
    0x3f, 0x00, 0x06, 0xfe, 0x02, 0xfe, 0x0c, 0x75, 0x89, 0xde, 0x00, 0x00,
    0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
  ];

  /// Poster bytes by poster URL path (the server-named ticket routes).
  final Map<String, List<int>> mediaImageBytesByUrl = {};

  // SSE stream leg state.
  final List<HttpRequest> _sseClients = [];
  final int _sseSeq = 100;

  /// Serialized SSE output queue: dart:io's IOSink marks itself "bound"
  /// while a flush is in flight, so writes and flushes must never
  /// interleave. Every server-side SSE action runs through this chain.
  Future<void> _sseQueue = Future.value();

  Future<void> _enqueueSse(Future<void> Function() task) {
    final run = _sseQueue.then((_) => task());
    _sseQueue = run.then<void>((_) {}, onError: (Object _) {});
    return run;
  }

  /// Injected refusal for the NEXT GET /api/v1/events connect.
  Map<String, Object?>? nextEventsRefusal;

  /// Set while the hub should answer events connects with a typed
  /// OBSERVATION_STALE (410) instead of a stream.
  bool eventsStale = false;

  /// Pushes one SSE frame to every open stream (id/event/data, exact wire
  /// shape: id:, event:, data: lines + blank line).
  void ssePush(String id, String event, String data) {
    unawaited(
      _enqueueSse(() async {
        for (final client in List.of(_sseClients)) {
          client.response.write('id: $id\nevent: $event\ndata: $data\n\n');
          await client.response.flush();
        }
      }),
    );
  }

  /// Writes an SSE comment heartbeat (": ping") - must dispatch nothing.
  void sseComment() {
    unawaited(
      _enqueueSse(() async {
        for (final client in List.of(_sseClients)) {
          client.response.write(': ping\n\n');
          await client.response.flush();
        }
      }),
    );
  }

  /// Closes every open SSE stream the way the hub does after a resync or
  /// on shutdown: the connection simply ends.
  Future<void> sseCloseAll() {
    return _enqueueSse(() async {
      for (final client in List.of(_sseClients)) {
        await client.response.close();
      }
      _sseClients.clear();
    });
  }

  int get sseClientCount => _sseClients.length;

  /// Commit target paths that answer 409 TARGET_OCCUPIED.
  final Set<String> occupiedTargets = {};

  /// Next successful commit enters the publish window instead: 503
  /// OPERATION_UNCERTAIN with the first-class result body, session state
  /// COMMIT_UNCERTAIN. Adjudication settles it (CONFIRM publishes,
  /// ABANDON aborts).
  bool failNextCommitWithUncertain = false;

  /// Accept the next creation, then drop its response before headers reach
  /// the client. The session is deliberately left server-side with no
  /// client-visible Location to model a lost POST response.
  bool dropNextTusCreateResponse = false;

  /// Seeds one file (wire path, e.g. 'docs/a.txt'); parent dirs implied.
  void seedFile(String wirePath, List<int> bytes) {
    fsFiles[wirePath] = List<int>.from(bytes);
    fsGen[wirePath] = (fsGen[wirePath] ?? 0) + 1;
    _seedParents(wirePath);
  }

  void seedDir(String wirePath) {
    if (wirePath.isNotEmpty) fsDirs.add(wirePath);
    _seedParents(wirePath);
  }

  void _seedParents(String wirePath) {
    var p = wirePath;
    while (true) {
      final idx = p.lastIndexOf('/');
      if (idx <= 0) break;
      p = p.substring(0, idx);
      fsDirs.add(p);
    }
  }

  String _token(String wirePath) => 'tok:$wirePath:${fsGen[wirePath] ?? 0}';

  /// Test-side knob: refuse the NEXT stat with a typed envelope.
  void refuseNextStatWith(int status, String code, String message) {
    nextStatRefusal = {'status': status, 'code': code, 'message': message};
  }

  /// Test-side observation accessor: the CURRENT token of a wire path
  /// (the wire shape the client would receive from list/stat).
  String tokenFor(String wirePath) => _token(wirePath);

  /// Test-side readback: the CURRENT bytes of a wire path (写后必观察
  /// anchors assert against the server state, never client arithmetic).
  List<int>? fileBytes(String wirePath) => fsFiles[wirePath];

  String _modTime(String wirePath) =>
      fsTime.add(Duration(hours: wirePath.length)).toIso8601String();

  Uri get url => Uri.parse('http://127.0.0.1:$_port');
  int _port = 0;

  Future<Uri> start() async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    _server = server;
    _port = server.port;
    server.listen(_handle);
    return url;
  }

  Future<void> stop() async {
    await _server?.close(force: true);
    _server = null;
  }

  int get liveSessionCount => _byCookie.values.where((s) => !s.revoked).length;

  /// Server-side mass revocation (credential epoch bump: password change,
  /// TOTP enable/disable, admin invalidation). Every live session answers
  /// 401 from now on; the clients learn it on their next call.
  void revokeAllSessions() {
    for (final s in _byCookie.values) {
      s.revoked = true;
    }
  }

  RecordedRequest? lastWhere(bool Function(RecordedRequest) test) {
    for (final r in log.reversed) {
      if (test(r)) return r;
    }
    return null;
  }

  Map<String, String> _headerMap(HttpHeaders headers) {
    final map = <String, String>{};
    headers.forEach((name, values) => map[name] = values.join(', '));
    return map;
  }

  Future<void> _handle(HttpRequest req) async {
    final raw = <int>[];
    await for (final chunk in req) {
      raw.addAll(chunk);
    }
    final body = utf8.decode(raw, allowMalformed: true);
    log.add(
      RecordedRequest(
        req.method,
        req.uri.path,
        _headerMap(req.headers),
        body,
        List<int>.from(raw),
      ),
    );

    final cookieHeader = req.headers.value('cookie') ?? '';
    final sessionCookie = _cookieValue(cookieHeader, 'naslo_session');
    final csrfCookie = _cookieValue(cookieHeader, 'naslo_csrf');
    final session = sessionCookie == null ? null : _byCookie[sessionCookie];
    final authenticated = session != null && !session.revoked;

    // CSRF gate (internal/api/csrf.go): unsafe + session cookie -> echo.
    if (authenticated &&
        const ['POST', 'PUT', 'PATCH', 'DELETE'].contains(req.method)) {
      final echoed = req.headers.value('x-csrf-token');
      if (echoed != csrfCookie || echoed == null) {
        await _json(req, 403, {
          'error': {
            'code': 'PERMISSION_DENIED',
            'message': 'api: CSRF validation failed',
          },
        });
        return;
      }
    }

    switch (('${req.method} ${req.uri.path}')) {
      case 'POST /api/v1/login':
        await _login(req, body);
        return;
      case 'GET /api/v1/account/sessions':
        if (!authenticated) return await _unauthorized(req);
        await _json(req, 200, {'sessions': _sessionViews(session)});
        return;
      case 'POST /api/v1/logout':
        if (!authenticated) return await _unauthorized(req);
        _byCookie.remove(sessionCookie);
        resExpireCookies(req);
        req.response.statusCode = 204;
        await req.response.close();
        return;
      case 'POST /api/v1/account/reauth':
        if (!authenticated) return await _unauthorized(req);
        await _reauthIssue(req, body);
        return;
      case 'POST /api/v1/account/totp/setup':
        if (!authenticated) return await _unauthorized(req);
        await _json(req, 200, {
          'secret': totpSecret,
          'otpauthUri': 'otpauth://totp/naslo:$loginName?secret=$totpSecret',
        });
        return;
      case 'POST /api/v1/account/totp/enable':
        if (!authenticated) return await _unauthorized(req);
        if (!_consumeReauthTicket(req, 'account.totp.enable')) {
          await _refuse(
            req,
            428,
            'PRECONDITION_REQUIRED',
            'reauth: a fresh operation-bound authorization is required',
          );
          return;
        }
        final code = (jsonDecode(body) as Map)['code'];
        if (code != totpCode) {
          await _json(req, 422, {
            'error': {
              'code': 'SCHEMA_INVALID',
              'message': 'totp: code mismatch',
            },
          });
          return;
        }
        totpActive = true;
        await _json(req, 200, {'enabled': true, 'credentialEpoch': 2});
        return;
      case 'POST /api/v1/account/totp/disable':
        if (!authenticated) return await _unauthorized(req);
        if (!_consumeReauthTicket(req, 'account.totp.disable')) {
          await _refuse(
            req,
            428,
            'PRECONDITION_REQUIRED',
            'reauth: a fresh operation-bound authorization is required',
          );
          return;
        }
        final code = (jsonDecode(body) as Map)['code'];
        if (code != totpCode) {
          await _json(req, 422, {
            'error': {
              'code': 'SCHEMA_INVALID',
              'message': 'totp: code mismatch',
            },
          });
          return;
        }
        totpActive = false;
        await _json(req, 200, {'enabled': false, 'credentialEpoch': 3});
        return;
    }

    if (await _handleFiles(req, body, raw, authenticated)) return;
    if (await _handleT6(req, body, authenticated)) return;
    if (await _handlePhotos(req, body, authenticated)) return;
    if (await _handleMedia(req, body, authenticated)) return;

    final revokeMatch = RegExp(
      r'^/api/v1/account/sessions/([0-9a-f]{12})$',
    ).firstMatch(req.uri.path);
    if (req.method == 'DELETE' && revokeMatch != null) {
      if (!authenticated) return await _unauthorized(req);
      final id = revokeMatch.group(1)!;
      final target = _byCookie.values
          .where((s) => s.id == id && !s.revoked)
          .toList();
      if (target.isEmpty) {
        await _json(req, 404, {
          'error': {'code': 'NOT_FOUND', 'message': 'session: not found'},
        });
        return;
      }
      target.first.revoked = true;
      if (identical(target.first, session)) {
        // Revoking the CURRENT session is that session's logout.
        _byCookie.remove(sessionCookie);
      }
      req.response.statusCode = 204;
      await req.response.close();
      return;
    }

    await _json(req, 404, {
      'error': {'code': 'NOT_FOUND', 'message': 'api: no such route'},
    });
  }

  Future<void> _login(HttpRequest req, String body) async {
    if (backoffSeconds > 0) {
      final wait = backoffSeconds;
      backoffSeconds = 0;
      await _json(req, 503, {
        'error': {
          'code': 'SERVER_BUSY',
          'message': 'login: too many attempts; retry later',
          'details': {'retryAfterSeconds': '$wait'},
        },
      });
      return;
    }
    final map = body.isEmpty
        ? <String, dynamic>{}
        : jsonDecode(body) as Map<String, dynamic>;
    if (map['loginName'] != loginName || map['password'] != password) {
      await _unauthorized(req, 'login: identity or password mismatch');
      return;
    }
    // The LIVE factor state: enable/disable flip it (the enrol lifecycle
    // is observable from login).
    if (totpActive) {
      final totp = map['totp'];
      if (totp == null || (totp as String).isEmpty) {
        await _unauthorized(req, 'login: second factor required');
        return;
      }
      if (totp != totpCode) {
        await _unauthorized(req, 'login: identity or password mismatch');
        return;
      }
    }
    _sessionCounter++;
    final value = 'fake-session-$_sessionCounter';
    final session = FakeNasSession(
      cookieValue: value,
      csrf: 'csrf-$_sessionCounter',
      id: _sessionCounter.toRadixString(16).padLeft(12, '0'),
      issuedAt: DateTime.now().toUtc(),
    );
    _byCookie[value] = session;
    req.response.cookies.add(
      Cookie('naslo_session', value)
        ..path = '/api'
        ..httpOnly = true
        ..secure = true
        ..maxAge = 43200,
    );
    req.response.cookies.add(
      Cookie('naslo_csrf', session.csrf)
        ..path = '/'
        ..secure = true,
    );
    await _json(req, 200, {
      'uid': 'u-00000001',
      'name': 'Administrator',
      'sessionExpiresAt': session.issuedAt
          .add(const Duration(hours: 12))
          .toIso8601String(),
    });
  }

  List<Map<String, Object?>> _sessionViews(FakeNasSession current) => [
    for (final s in _byCookie.values.where((s) => !s.revoked))
      {
        'id': s.id,
        'current': identical(s, current),
        'issuedAt': s.issuedAt.toIso8601String(),
        'idleExpiresAt': s.issuedAt
            .add(const Duration(hours: 2))
            .toIso8601String(),
        'absoluteExpiresAt': s.issuedAt
            .add(const Duration(hours: 12))
            .toIso8601String(),
      },
  ];

  Future<void> _unauthorized(
    HttpRequest req, [
    String message = 'api: unauthorized',
  ]) => _json(req, 401, {
    'error': {'code': 'UNAUTHORIZED', 'message': message},
  });

  /// POST /api/v1/account/reauth — the ticket-issuing leg (naslo-zzmh;
  /// internal/api/reauth.go handleIssue replayed narrowly): self-service
  /// vocabulary gate, target == the fake's principal uid, current
  /// password, and the CURRENT MFA policy (the live factor state decides
  /// whether the second factor is demanded at issue time). Answers the
  /// 200 {ticket, expiresAt} shape.
  Future<void> _reauthIssue(HttpRequest req, String body) async {
    final map = body.isEmpty
        ? <String, dynamic>{}
        : jsonDecode(body) as Map<String, dynamic>;
    const selfServiceVocab = {
      'account.totp.enable',
      'account.totp.disable',
      'account.passkey.setup',
      'account.passkey.remove',
    };
    if (!selfServiceVocab.contains(map['operation'])) {
      await _refuse(
        req,
        422,
        'SCHEMA_INVALID',
        'reauth: operation is not in the sensitive management vocabulary',
      );
      return;
    }
    if (map['target'] != 'u-00000001') {
      await _refuse(
        req,
        403,
        'PERMISSION_DENIED',
        "reauth: self-service authorization only covers the session's own account",
      );
      return;
    }
    if (map['password'] != password) {
      await _unauthorized(req, 'reauth: invalid credentials');
      return;
    }
    if (totpActive) {
      final totp = map['totp'] as String?;
      if (totp == null || totp.isEmpty) {
        await _unauthorized(req, 'reauth: second factor required');
        return;
      }
      if (totp != totpCode) {
        await _unauthorized(req, 'reauth: invalid credentials');
        return;
      }
    }
    _reauthTicketCounter += 1;
    final rng = Random(_reauthTicketCounter);
    final ticket = List<String>.generate(
      64,
      (_) => '0123456789abcdef'[rng.nextInt(16)],
    ).join();
    reauthTickets[ticket] = {
      'operation': map['operation']! as String,
      'target': map['target']! as String,
    };
    await _json(req, 200, {
      'ticket': ticket,
      'expiresAt': DateTime.now()
          .toUtc()
          .add(const Duration(minutes: 5))
          .toIso8601String(),
    });
  }

  /// The X-Naslo-Reauth consumption gate for the TOTP mutation verbs: the
  /// header must present a ticket THIS fake issued for exactly this
  /// operation and the fake's own principal uid; consumption is one-shot
  /// (removed from the map — a replay answers 428 again).
  bool _consumeReauthTicket(HttpRequest req, String operation) {
    final token = req.headers.value('x-naslo-reauth');
    if (token == null || token.isEmpty) return false;
    final bound = reauthTickets.remove(token);
    if (bound == null) return false;
    return bound['operation'] == operation && bound['target'] == 'u-00000001';
  }

  Future<void> _json(HttpRequest req, int status, Object? body) async {
    req.response.statusCode = status;
    req.response.headers.contentType = ContentType.json;
    req.response.write(jsonEncode(body));
    await req.response.close();
  }

  String? _cookieValue(String header, String name) {
    for (final part in header.split(';')) {
      final kv = part.trim();
      final eq = kv.indexOf('=');
      if (eq <= 0) continue;
      if (kv.substring(0, eq) == name) return kv.substring(eq + 1);
    }
    return null;
  }

  void resExpireCookies(HttpRequest req) {
    req.response.cookies.add(
      Cookie('naslo_session', '')
        ..path = '/api'
        ..maxAge = 0,
    );
    req.response.cookies.add(
      Cookie('naslo_csrf', '')
        ..path = '/'
        ..maxAge = 0,
    );
  }

  // ---------------------------------------------------------------------
  // Files read plane + tus transfer plane (T4 / naslo-y9rm contract pins). Wire shapes
  // replay internal/api/{files,upload}.go: typed envelope refusals with
  // the code's fixed status, opaque cursors, identity tokens, If-Match
  // commits and the first-class UNCERTAIN publish window.
  // ---------------------------------------------------------------------

  Future<bool> _handleFiles(
    HttpRequest req,
    String body,
    List<int> raw,
    bool authenticated,
  ) async {
    final method = req.method;
    final path = req.uri.path;
    const filesPrefix = '/api/v1/files';
    const uploadsPrefix = '/api/v1/uploads';

    if (path == '$filesPrefix/roots' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, "UNAUTHORIZED", "files: session required");
        return true;
      }
      if (nextRootsRefusal != null) {
        final refusal = nextRootsRefusal!;
        nextRootsRefusal = null;
        await _json(req, refusal['status']! as int, {
          'error': {'code': refusal['code'], 'message': refusal['message']},
        });
        return true;
      }
      await _json(req, 200, {
        'roots': fileRootRows,
        'virtualRootId': 'vroot:aggregate',
      });
      return true;
    }
    if (path == '$filesPrefix/list' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, "UNAUTHORIZED", "files: session required");
        return true;
      }
      await _filesList(req, body);
      return true;
    }
    if (path == '$filesPrefix/stat' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, "UNAUTHORIZED", "files: session required");
        return true;
      }
      await _filesStat(req, body);
      return true;
    }
    if (path == '$filesPrefix/read' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, "UNAUTHORIZED", "files: session required");
        return true;
      }
      await _filesRead(req, body);
      return true;
    }
    // naslo-tijz write plane (internal/api/files_write.go): synchronous
    // single-object verbs over the fake filesystem state.
    if (path == '$filesPrefix/mkdir' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, "UNAUTHORIZED", "files: session required");
        return true;
      }
      await _filesMkdir(req, body);
      return true;
    }
    if (path == '$filesPrefix/create' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, "UNAUTHORIZED", "files: session required");
        return true;
      }
      await _filesCreate(req, body);
      return true;
    }
    if (path == '$filesPrefix/rename' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, "UNAUTHORIZED", "files: session required");
        return true;
      }
      await _filesRename(req, body);
      return true;
    }
    if (path == '$filesPrefix/delete' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, "UNAUTHORIZED", "files: session required");
        return true;
      }
      await _filesDelete(req, body);
      return true;
    }
    // naslo-sykx preview plane (internal/api/files_preview.go) + the
    // conditional update verb (internal/api/files_update.go): contract
    // pins for the mobile preview/edit closure.
    if (path == '$filesPrefix/preview/capabilities' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'files: session required');
        return true;
      }
      await _json(req, 200, previewCapabilitiesAnswer);
      return true;
    }
    if (path == '$filesPrefix/preview' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'files: session required');
        return true;
      }
      await _filesPreview(req, body);
      return true;
    }
    if (path == '$filesPrefix/thumbnail' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'files: session required');
        return true;
      }
      await _filesThumbnail(req, body);
      return true;
    }
    if (path == '$filesPrefix/update' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'files: session required');
        return true;
      }
      await _filesUpdate(req, body);
      return true;
    }
    if (path == '$uploadsPrefix/' && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, "UNAUTHORIZED", "upload: session required");
        return true;
      }
      await _tusCreate(req);
      return true;
    }
    final adjudicateMatch = RegExp(
      r'^/api/v1/uploads/([A-Za-z0-9-]+)/adjudicate$',
    ).firstMatch(path);
    if (adjudicateMatch != null && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, "UNAUTHORIZED", "upload: session required");
        return true;
      }
      await _uploadAdjudicate(req, adjudicateMatch.group(1)!, body);
      return true;
    }
    final uploadMatch = RegExp(
      r'^/api/v1/uploads/([A-Za-z0-9-]+)$',
    ).firstMatch(path);
    if (uploadMatch != null) {
      if (!authenticated) {
        await _refuse(req, 401, "UNAUTHORIZED", "upload: session required");
        return true;
      }
      final uid = uploadMatch.group(1)!;
      if (method == 'HEAD') {
        await _tusHead(req, uid);
        return true;
      }
      if (method == 'PATCH') {
        await _tusPatch(req, uid, raw);
        return true;
      }
      if (method == 'DELETE') {
        await _tusTerminate(req, uid);
        return true;
      }
    }
    return false;
  }

  Map<String, Object?> _dirEntry(
    String name, {
    required bool isDir,
    String? wirePath,
  }) => {
    'name': name,
    'isDir': isDir,
    'size': isDir ? 0 : fsFiles[wirePath]!.length,
    'modTime': _modTime(wirePath ?? name),
    'objectToken': _token(wirePath ?? name),
  };

  /// The registered root id set every files-plane request is validated
  /// against (requireRoot's word-form gate, internal/api/files.go).
  Set<String> get _registeredRootIds => {
    for (final r in fileRootRows) r['id']! as String,
  };

  Future<void> _filesList(HttpRequest req, String body) async {
    if (nextListRefusal != null) {
      final refusal = nextListRefusal!;
      nextListRefusal = null;
      return _json(req, refusal['status']! as int, {
        'error': {'code': refusal['code'], 'message': refusal['message']},
      });
    }
    final map = body.isEmpty
        ? <String, dynamic>{}
        : jsonDecode(body) as Map<String, dynamic>;
    if (!_registeredRootIds.contains(map['rootId'])) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: root is not registered');
    }
    final rel = (map['path'] ?? '') as String;
    final limit = switch (map['limit']) {
      null => 100,
      int n => n,
      _ => -1,
    };
    if (limit < 1 || limit > 500) {
      return _refuse(
        req,
        422,
        'SCHEMA_INVALID',
        'files: limit must be between 1 and 500',
      );
    }
    var after = '';
    final cursor = map['cursor'] as String?;
    if (cursor != null && cursor.isNotEmpty) {
      if (refuseListCursorWithRescan) {
        return _refuse(
          req,
          410,
          'RESCAN_REQUIRED',
          'files: the pagination cursor cannot be honored for the current listing; restart from the first page',
        );
      }
      // Opaque cursor shape 'cur:<after>|<path>' - bound to the path it
      // was issued under (NX-0388 twin).
      final m = RegExp(r'^cur:(.*)\|(.*)$').firstMatch(cursor);
      if (m == null || m.group(2) != rel) {
        return _refuse(
          req,
          410,
          'RESCAN_REQUIRED',
          'files: the pagination cursor cannot be honored for the current listing; restart from the first page',
        );
      }
      after = m.group(1)!;
    }
    final names = <String, bool>{
      for (final d in fsDirs.where((d) => _parentOf(d) == rel))
        d.split('/').last: true,
      for (final f in fsFiles.keys.where((f) => _parentOf(f) == rel))
        f.split('/').last: false,
    };
    final sorted = names.keys.toList()..sort();
    final startIdx = after.isEmpty
        ? 0
        : sorted.indexWhere((n) => n == after) + 1;
    if (after.isNotEmpty && startIdx <= 0) {
      // The continuation name is gone from the listing: the same answer
      // as any other unhonorable cursor.
      return _refuse(
        req,
        410,
        'RESCAN_REQUIRED',
        'files: the pagination cursor cannot be honored for the current listing; restart from the first page',
      );
    }
    final page = sorted.sublist(
      startIdx.clamp(0, sorted.length),
      (startIdx + limit).clamp(0, sorted.length),
    );
    final complete = startIdx + page.length >= sorted.length;
    final out = <String, Object?>{
      'entries': [
        for (final n in page)
          names[n]!
              ? _dirEntry(n, isDir: true, wirePath: rel.isEmpty ? n : '$rel/$n')
              : _dirEntry(
                  n,
                  isDir: false,
                  wirePath: rel.isEmpty ? n : '$rel/$n',
                ),
      ],
      'complete': complete,
    };
    if (!complete && page.isNotEmpty) {
      out['nextCursor'] = 'cur:${page.last}|$rel';
    }
    await _json(req, 200, out);
  }

  String _parentOf(String wirePath) {
    final idx = wirePath.lastIndexOf('/');
    return idx <= 0 ? '' : wirePath.substring(0, idx);
  }

  /// Injected refusal for the NEXT files/stat call (typed-failure pins).
  Map<String, Object?>? nextStatRefusal;

  Future<void> _filesStat(HttpRequest req, String body) async {
    if (nextStatRefusal != null) {
      final refusal = nextStatRefusal!;
      nextStatRefusal = null;
      return _refuseRaw(req, refusal['status']! as int, {
        'error': {'code': refusal['code'], 'message': refusal['message']},
      });
    }
    final map = body.isEmpty
        ? <String, dynamic>{}
        : jsonDecode(body) as Map<String, dynamic>;
    if (!_registeredRootIds.contains(map['rootId'])) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: root is not registered');
    }
    final rel = (map['path'] ?? '') as String;
    final token = map['objectToken'] as String?;
    final isDir = fsDirs.contains(rel) && !fsFiles.containsKey(rel);
    final exists = isDir || fsFiles.containsKey(rel);
    if (!exists) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: no such object');
    }
    final tokenErr = _checkToken(token, rel);
    if (tokenErr != null) return _refuseRaw(req, 410, tokenErr);
    final name = rel.split('/').last;
    await _json(req, 200, {
      'name': name,
      'path': rel,
      'isDir': isDir,
      'size': isDir ? 0 : fsFiles[rel]!.length,
      'modTime': _modTime(rel),
      'objectToken': _token(rel),
    });
  }

  /// Token revalidation: malformed/expired -> OBJECT_TOKEN_EXPIRED,
  /// generation (identity) mismatch -> OBJECT_DRIFTED. null = OK.
  Map<String, Object?>? _checkToken(String? token, String rel) {
    if (token == null || token.isEmpty) return null;
    final m = RegExp(r'^tok:(.*):(\d+)$').firstMatch(token);
    if (m == null) {
      return {
        'error': {
          'code': 'OBJECT_TOKEN_EXPIRED',
          'message': 'files: the observation token is not valid',
        },
      };
    }
    if (m.group(1) != rel || int.parse(m.group(2)!) != (fsGen[rel] ?? 0)) {
      return {
        'error': {
          'code': 'OBJECT_DRIFTED',
          'message':
              'files: the object at this path is not the one the token observed',
        },
      };
    }
    return null;
  }

  Future<void> _filesRead(HttpRequest req, String body) async {
    final map = body.isEmpty
        ? <String, dynamic>{}
        : jsonDecode(body) as Map<String, dynamic>;
    if (!_registeredRootIds.contains(map['rootId'])) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: root is not registered');
    }
    final rel = map['path'] as String? ?? '';
    final token = map['objectToken'] as String?;
    final bytes = fsFiles[rel];
    if (bytes == null) {
      if (token != null && token.isNotEmpty) {
        return _refuse(
          req,
          410,
          'OBJECT_GONE',
          'files: the object the token observed no longer exists',
        );
      }
      return _refuse(req, 404, 'NOT_FOUND', 'files: no such object');
    }
    final tokenErr = _checkToken(token, rel);
    if (tokenErr != null) return _refuseRaw(req, 410, tokenErr);
    final range = map['range'] as String?;
    var start = 0;
    var end = bytes.length - 1;
    var ranged = false;
    if (range != null && range.isNotEmpty) {
      final m = RegExp(r'^bytes=(\d+)-(\d+)$').firstMatch(range);
      if (m == null) {
        return _refuse(req, 422, 'SCHEMA_INVALID', 'files: malformed range');
      }
      start = int.parse(m.group(1)!);
      end = int.parse(m.group(2)!);
      if (start > end) {
        return _refuse(req, 422, 'SCHEMA_INVALID', 'files: inverted range');
      }
      if (start >= bytes.length) {
        req.response.headers.set('Content-Range', 'bytes */${bytes.length}');
        return _refuse(
          req,
          416,
          'RANGE_NOT_SATISFIABLE',
          'files: range not satisfiable',
        );
      }
      end = end >= bytes.length ? bytes.length - 1 : end;
      ranged = true;
    }
    final section = bytes.sublist(start, end + 1);
    req.response.statusCode = ranged ? 206 : 200;
    req.response.headers.contentType = ContentType(
      'application',
      'octet-stream',
    );
    req.response.headers.set('Accept-Ranges', 'bytes');
    req.response.headers.set('Content-Length', '${section.length}');
    if (ranged) {
      req.response.headers.set(
        'Content-Range',
        'bytes $start-$end/${bytes.length}',
      );
    }
    if (readChunkBytes == null || readChunkBytes! >= section.length) {
      req.response.add(section);
    } else {
      // The delay makes the client consume each slice as its own stream
      // chunk (loopback RTT is far below it) — a deterministic multi-frame
      // body, the shape a real slow server produces.
      for (var i = 0; i < section.length; i += readChunkBytes!) {
        final sliceEnd = i + readChunkBytes! < section.length
            ? i + readChunkBytes!
            : section.length;
        req.response.add(section.sublist(i, sliceEnd));
        await req.response.flush();
        await Future<void>.delayed(const Duration(milliseconds: 3));
      }
    }
    await req.response.close();
  }
  /// naslo-y6b1: task-control verb call recorders (jobUid / uid:verb).
  final List<String> syncRunCalls = [];
  final List<String> syncPauseCalls = [];
  final List<String> backupRunCalls = [];

  /// Injected refusal for the NEXT write verb (mkdir/create/rename/delete).
  /// The typed-failure pins answer the server's verbatim envelope.
  Map<String, Object?>? nextWriteRefusal;

  /// When set, /api/v1/files/read delivers the section in slices of this
  /// many bytes (add+flush each) instead of one add — the shape a real
  /// server's streamed body takes. Window reassembly that counts per-chunk
  /// instead of accumulating only survives the default single-add mode.
  int? readChunkBytes;

  Future<void> _filesMkdir(HttpRequest req, String body) async {
    final map = body.isEmpty
        ? <String, dynamic>{}
        : jsonDecode(body) as Map<String, dynamic>;
    if (nextWriteRefusal != null) {
      _takeWriteRefusal(req);
      return;
    }
    if (!_registeredRootIds.contains(map['rootId'])) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: root is not registered');
    }
    final rel = (map['path'] ?? '') as String;
    if (rel.isEmpty) {
      return _refuse(req, 422, 'SCHEMA_INVALID', 'files: path must not be empty');
    }
    final parent = _parentOf(rel);
    if (parent.isNotEmpty && !fsDirs.contains(parent)) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: no such directory');
    }
    if (fsDirs.contains(rel) || fsFiles.containsKey(rel)) {
      return _refuse(req, 409, 'ALREADY_EXISTS', 'files: the target already exists: $rel');
    }
    fsDirs.add(rel);
    fsGen[rel] = (fsGen[rel] ?? 0) + 1;
    await _json(req, 200, {
      'rootId': map['rootId'],
      'path': rel,
      'isDir': true,
      'size': 0,
    });
  }

  Future<void> _filesCreate(HttpRequest req, String body) async {
    final map = body.isEmpty
        ? <String, dynamic>{}
        : jsonDecode(body) as Map<String, dynamic>;
    if (nextWriteRefusal != null) {
      _takeWriteRefusal(req);
      return;
    }
    if (!_registeredRootIds.contains(map['rootId'])) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: root is not registered');
    }
    final rel = (map['path'] ?? '') as String;
    if (rel.isEmpty) {
      return _refuse(req, 422, 'SCHEMA_INVALID', 'files: path must not be empty');
    }
    final parent = _parentOf(rel);
    if (parent.isNotEmpty && !fsDirs.contains(parent)) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: no such directory');
    }
    if (fsDirs.contains(rel) || fsFiles.containsKey(rel)) {
      return _refuse(req, 409, 'ALREADY_EXISTS', 'files: the target already exists: $rel');
    }
    fsFiles[rel] = <int>[];
    fsGen[rel] = (fsGen[rel] ?? 0) + 1;
    await _json(req, 200, {
      'rootId': map['rootId'],
      'path': rel,
      'isDir': false,
      'size': 0,
    });
  }

  Future<void> _filesRename(HttpRequest req, String body) async {
    final map = body.isEmpty
        ? <String, dynamic>{}
        : jsonDecode(body) as Map<String, dynamic>;
    if (nextWriteRefusal != null) {
      _takeWriteRefusal(req);
      return;
    }
    if (!_registeredRootIds.contains(map['rootId'])) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: root is not registered');
    }
    final src = (map['src'] ?? '') as String;
    final dst = (map['dst'] ?? '') as String;
    final tokenErr = _checkToken(map['objectToken'] as String?, src);
    if (tokenErr != null) return _refuseRaw(req, 410, tokenErr);
    if (!fsDirs.contains(src) && !fsFiles.containsKey(src)) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: no such object');
    }
    if (fsDirs.contains(dst) || fsFiles.containsKey(dst)) {
      return _refuse(req, 409, 'ALREADY_EXISTS', 'files: the destination already exists: $dst');
    }
    final parent = _parentOf(dst);
    if (parent.isNotEmpty && !fsDirs.contains(parent)) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: no such directory');
    }
    if (fsFiles.containsKey(src)) {
      fsFiles[dst] = fsFiles.remove(src)!;
    } else {
      fsDirs.remove(src);
      fsDirs.add(dst);
      for (final child in fsDirs.where((d) => d.startsWith('$src/')).toList()) {
        fsDirs.remove(child);
        fsDirs.add('$dst${child.substring(src.length)}');
      }
      for (final f in fsFiles.keys.where((f) => f.startsWith('$src/')).toList()) {
        fsFiles['$dst${f.substring(src.length)}'] = fsFiles.remove(f)!;
      }
    }
    fsGen[dst] = (fsGen[dst] ?? 0) + 1;
    await _json(req, 200, {
      'rootId': map['rootId'],
      'path': dst,
      'srcPath': src,
      'isDir': fsDirs.contains(dst),
      'size': 0,
    });
  }

  Future<void> _filesDelete(HttpRequest req, String body) async {
    final map = body.isEmpty
        ? <String, dynamic>{}
        : jsonDecode(body) as Map<String, dynamic>;
    if (nextWriteRefusal != null) {
      _takeWriteRefusal(req);
      return;
    }
    if (!_registeredRootIds.contains(map['rootId'])) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: root is not registered');
    }
    final rel = (map['path'] ?? '') as String;
    final tokenErr = _checkToken(map['objectToken'] as String?, rel);
    if (tokenErr != null) return _refuseRaw(req, 410, tokenErr);
    if (!fsDirs.contains(rel) && !fsFiles.containsKey(rel)) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: no such object');
    }
    fsFiles.remove(rel);
    fsDirs.removeWhere((d) => d == rel || d.startsWith('$rel/'));
    fsFiles.removeWhere((f, _) => f.startsWith('$rel/'));
    fsGen[rel] = (fsGen[rel] ?? 0) + 1;
    await _json(req, 200, {
      'rootId': map['rootId'],
      'path': rel,
      'isDir': false,
      'size': 0,
    });
  }

  void _takeWriteRefusal(HttpRequest req) {
    final refusal = nextWriteRefusal;
    if (refusal == null) return;
    nextWriteRefusal = null;
    _refuseRaw(req, refusal['status']! as int, {
      'error': {'code': refusal['code'], 'message': refusal['message']},
    });
  }

  /// The sniffed type the REAL face would answer for [rel]: preview bytes
  /// win (their mime rides the map entry), else text when the bytes are
  /// valid UTF-8 (the engine's honest text/plain classification), else
  /// none (422 UNSUPPORTED).
  String? _sniffedMime(String rel) {
    final p = previewBytes[rel];
    if (p != null) return p.mime;
    final bytes = fsFiles[rel];
    if (bytes == null) return null;
    try {
      utf8.decode(bytes);
      return 'text/plain; charset=utf-8';
    } on FormatException {
      return null;
    }
  }

  Future<void> _filesPreview(HttpRequest req, String body) async {
    final map = jsonDecode(body) as Map<String, dynamic>;
    final rel = map['path'] as String? ?? '';
    if (nextPreviewRefusal != null) {
      final refusal = nextPreviewRefusal!;
      nextPreviewRefusal = null;
      return _refuseRaw(req, refusal['status']! as int, {
        'error': {'code': refusal['code'], 'message': refusal['message']},
      });
    }
    if (!fsFiles.containsKey(rel)) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: no such object');
    }
    final tokenErr = _checkToken(map['objectToken'] as String?, rel);
    if (tokenErr != null) return _refuseRaw(req, 410, tokenErr);
    final mime = _sniffedMime(rel);
    if (mime == null) {
      return _refuse(req, 422, 'UNSUPPORTED',
          'files: this content type has no preview');
    }
    final bytes = mime.startsWith('text/')
        ? _textSampleOf(rel)
        : (previewBytes[rel]?.bytes ?? fsFiles[rel]!);
    req.response.statusCode = 200;
    req.response.headers.set('Content-Type', mime);
    req.response.headers.set('X-Content-Type-Options', 'nosniff');
    req.response.headers.set('Content-Disposition', 'inline');
    req.response.headers.set('Content-Length', '${bytes.length}');
    req.response.add(bytes);
    await req.response.close();
  }

  Future<void> _filesThumbnail(HttpRequest req, String body) async {
    final map = jsonDecode(body) as Map<String, dynamic>;
    final rel = map['path'] as String? ?? '';
    final marker = 'thumbnail:$rel';
    final bytes = previewBytes[marker]?.bytes ?? FakeNasd.tinyPng;
    req.response.statusCode = 200;
    req.response.headers.set('Content-Type', 'image/png');
    req.response.headers.set('X-Content-Type-Options', 'nosniff');
    req.response.headers.set('Content-Disposition', 'inline');
    req.response.headers.set('Content-Length', '${bytes.length}');
    req.response.add(bytes);
    await req.response.close();
  }

  /// The conditional overwrite verb (internal/api/files_update.go):
  /// a presented token is judged against the CURRENT generation exactly
  /// like every other token-checked verb (drift = typed 409
  /// RESOURCE_VERSION_CONFLICT here — the domain's pre-replace verdict);
  /// success replaces the bytes, bumps the generation, and answers the
  /// new version evidence (写后必观察).
  Future<void> _filesUpdate(HttpRequest req, String body) async {
    final map = jsonDecode(body) as Map<String, dynamic>;
    final rel = map['path'] as String? ?? '';
    if (nextUpdateRefusal != null) {
      final refusal = nextUpdateRefusal!;
      nextUpdateRefusal = null;
      return _refuseRaw(req, refusal['status']! as int, {
        'error': {'code': refusal['code'], 'message': refusal['message']},
      });
    }
    if (rel.isEmpty) {
      return _refuse(
        req,
        422,
        'SCHEMA_INVALID',
        'files: update requires a file path below the root',
      );
    }
    if (!fsFiles.containsKey(rel)) {
      return _refuse(req, 404, 'NOT_FOUND', 'files: no such object');
    }
    final contentField = map['content'];
    if (contentField == null) {
      return _refuse(
        req,
        422,
        'SCHEMA_INVALID',
        'files: update requires the content field',
      );
    }
    final token = map['objectToken'] as String? ?? '';
    if (token.isNotEmpty) {
      final m = RegExp(r'^tok:(.*):(\d+)$').firstMatch(token);
      if (m == null) {
        return _refuseRaw(req, 410, {
          'error': {
            'code': 'OBJECT_TOKEN_EXPIRED',
            'message': 'files: the observation token is not valid',
          },
        });
      }
      if (m.group(1) != rel || int.parse(m.group(2)!) != (fsGen[rel] ?? 0)) {
        return _refuse(
          req,
          409,
          'RESOURCE_VERSION_CONFLICT',
          'files: the file changed since it was loaded; reload before saving',
        );
      }
      if (conflictNextUpdate) {
        conflictNextUpdate = false;
        return _refuse(
          req,
          409,
          'RESOURCE_VERSION_CONFLICT',
          'files: the file changed since it was loaded; reload before saving',
        );
      }
    }
    final content = base64.decode(contentField as String);
    seedFile(rel, content);
    final bytes = fsFiles[rel]!;
    final etag = '"upd-${fsGen[rel]}-${bytes.length}"';
    await _json(req, 200, {
      'rootId': map['rootId'],
      'path': rel,
      'size': bytes.length,
      'objectToken': _token(rel),
      'etag': etag,
      'modTime': _modTime(rel),
    });
  }


  Map<String, Object?> _uploadView(FakeUpload u) => {
    'uid': u.uid,
    'path': u.path,
    'totalSize': u.totalSize,
    'state': u.state,
    'frontier': u.frontier,
    'revision': u.revision,
    if (u.targetPath != null) 'targetPath': u.targetPath,
    if (u.lastCode != null) 'lastCode': u.lastCode,
    if (u.lastReason != null) 'lastReason': u.lastReason,
  };

  Future<void> _tusCreate(HttpRequest req) async {
    if (req.headers.value('tus-resumable') != '1.0.0') {
      return _tusError(
        req,
        412,
        'ERR_TUS_VERSION',
        'unsupported or missing Tus-Resumable header',
      );
    }
    final totalSize = int.tryParse(req.headers.value('upload-length') ?? '');
    if (totalSize == null || totalSize < 0) {
      return _tusError(
        req,
        400,
        'ERR_INVALID_UPLOAD_LENGTH',
        'missing or invalid Upload-Length header',
      );
    }
    final metadata = <String, String>{};
    for (final item in (req.headers.value('upload-metadata') ?? '').split(
      ',',
    )) {
      if (item.isEmpty) continue;
      final pair = item.trim().split(RegExp(r'\s+'));
      try {
        metadata[pair.first] = pair.length == 1
            ? ''
            : utf8.decode(base64.decode(pair[1]));
      } on FormatException {
        return _tusError(
          req,
          400,
          'ERR_INVALID_METADATA',
          'invalid Upload-Metadata header',
        );
      }
    }
    final rootId = metadata['rootId'];
    final path = metadata['path'];
    final digest = metadata['sha256'];
    if (rootId == null || rootId.isEmpty) {
      return _tusError(
        req,
        422,
        'SCHEMA_INVALID',
        'upload: destination root is required',
      );
    }
    if (!_registeredRootIds.contains(rootId)) {
      return _tusError(req, 404, 'NOT_FOUND', 'upload: root is not registered');
    }
    if (path == null || path.isEmpty || digest == null || digest.isEmpty) {
      return _tusError(
        req,
        422,
        'SCHEMA_INVALID',
        'upload: path and sha256 metadata are required',
      );
    }
    _uploadCounter += 1;
    final upload = FakeUpload(
      uid: 'upl-$_uploadCounter',
      rootId: rootId,
      path: path,
      totalSize: totalSize,
      digest: digest,
    );
    uploads[upload.uid] = upload;
    req.response.headers.set('Tus-Resumable', '1.0.0');
    req.response.headers.set('Location', '/api/v1/uploads/${upload.uid}');

    if (totalSize == 0) {
      if (failNextCommitWithUncertain) {
        failNextCommitWithUncertain = false;
        upload.state = 'COMMIT_UNCERTAIN';
        upload.targetPath = path;
        upload.lastCode = 'OPERATION_UNCERTAIN';
        upload.lastReason =
            'COMMIT_UNCERTAIN: adjudicate via POST /api/v1/uploads/${upload.uid}/adjudicate';
        return _tusError(
          req,
          503,
          'OPERATION_UNCERTAIN',
          upload.lastReason!,
          location: '/api/v1/uploads/${upload.uid}',
        );
      }
      if (sha256.convert(const <int>[]).toString() != digest) {
        return _tusError(
          req,
          422,
          'SCHEMA_INVALID',
          'upload: staged content does not match the declared digest',
        );
      }
      if (occupiedTargets.contains(path)) {
        return _tusError(
          req,
          409,
          'TARGET_OCCUPIED',
          'upload: target path already holds an object',
        );
      }
      _publish(upload);
    }
    if (dropNextTusCreateResponse) {
      dropNextTusCreateResponse = false;
      final socket = await req.response.detachSocket(writeHeaders: false);
      socket.destroy();
      return;
    }
    req.response.statusCode = 201;
    await req.response.close();
  }

  Future<void> _tusHead(HttpRequest req, String uid) async {
    final u = uploads[uid];
    if (u == null || u.state == 'ABORTED') {
      return _tusError(
        req,
        404,
        'NOT_FOUND',
        'upload: transfer session does not exist',
      );
    }
    req.response.headers.set('Tus-Resumable', '1.0.0');
    req.response.headers.set('Upload-Offset', '${u.frontier}');
    req.response.headers.set('Upload-Length', '${u.totalSize}');
    req.response.statusCode = 200;
    await req.response.close();
  }

  Future<void> _tusPatch(HttpRequest req, String uid, List<int> raw) async {
    if (chunkHoldGate != null) {
      _chunksSinceArm += 1;
      if (_chunksSinceArm == _chunkHoldAt) {
        chunkHeld!.complete();
        await chunkHoldGate!.future;
      }
    }
    final u = uploads[uid];
    if (u == null) {
      return _tusError(
        req,
        404,
        'NOT_FOUND',
        'upload: transfer session does not exist',
      );
    }
    if (req.headers.value('tus-resumable') != '1.0.0' ||
        req.headers.value('content-type') !=
            'application/offset+octet-stream') {
      return _tusError(
        req,
        415,
        'ERR_INVALID_CONTENT_TYPE',
        'PATCH requires application/offset+octet-stream',
      );
    }
    final offsetHeader = req.headers.value('upload-offset');
    final offset = int.tryParse(offsetHeader ?? '');
    if (offset == null || offset < 0) {
      return _tusError(
        req,
        400,
        'ERR_INVALID_OFFSET',
        'missing or invalid Upload-Offset header',
      );
    }
    if (raw.length > 8 << 20) {
      return _tusError(
        req,
        413,
        'PAYLOAD_TOO_LARGE',
        'upload: chunk exceeds the 8 MiB limit',
      );
    }
    if (raw.isEmpty) {
      return _tusError(
        req,
        400,
        'ERR_INVALID_CONTENT_LENGTH',
        'PATCH body must not be empty',
      );
    }
    if (u.state == 'ABORTED') {
      return _tusError(
        req,
        404,
        'NOT_FOUND',
        'upload: transfer session does not exist',
      );
    }
    if (u.state == 'COMMITTED') {
      return _tusError(
        req,
        409,
        'RESOURCE_VERSION_CONFLICT',
        'upload: session already committed',
      );
    }
    if (advanceFrontierBeforeNextPatch > 0) {
      final advance = advanceFrontierBeforeNextPatch;
      advanceFrontierBeforeNextPatch = 0;
      if (advance > raw.length || u.frontier + advance > u.totalSize) {
        return _tusError(
          req,
          500,
          'FAKE_INVALID_RACE',
          'fake: configured frontier advance exceeds the patch range',
        );
      }
      u.bytes.addAll(raw.take(advance));
      u.frontier = u.bytes.length;
      u.revision += 1;
      u.state = 'ACTIVE';
    }
    if (offset != u.frontier) {
      return _tusError(
        req,
        409,
        'ERR_MISMATCHED_OFFSET',
        'upload: PATCH offset does not match the current resource offset',
      );
    }
    if (conflictEveryChunk || failNextChunkWithConflict) {
      failNextChunkWithConflict = false;
      return _tusError(
        req,
        409,
        'CHUNK_OFFSET_CONFLICT',
        'upload: expected offset does not match the durable frontier',
      );
    }
    if (offset + raw.length > u.totalSize) {
      return _tusError(
        req,
        413,
        'PAYLOAD_TOO_LARGE',
        'upload: chunk writes beyond the declared totalSize',
      );
    }
    u.bytes.addAll(raw);
    u.frontier = u.bytes.length;
    u.revision += 1;
    u.state = 'ACTIVE';
    if (u.frontier == u.totalSize) {
      if (sha256.convert(u.bytes).toString() != u.digest) {
        return _tusError(
          req,
          422,
          'SCHEMA_INVALID',
          'upload: staged content does not match the declared digest',
        );
      }
      if (occupiedTargets.contains(u.path)) {
        return _tusError(
          req,
          409,
          'TARGET_OCCUPIED',
          'upload: target path already holds an object',
        );
      }
      if (failNextCommitWithUncertain) {
        failNextCommitWithUncertain = false;
        u.state = 'COMMIT_UNCERTAIN';
        u.targetPath = u.path;
        u.lastCode = 'OPERATION_UNCERTAIN';
        u.lastReason =
            'COMMIT_UNCERTAIN: adjudicate via POST /api/v1/uploads/${u.uid}/adjudicate';
        return _tusError(req, 503, 'OPERATION_UNCERTAIN', u.lastReason!);
      }
      _publish(u);
    }
    req.response.headers.set('Tus-Resumable', '1.0.0');
    req.response.headers.set('Upload-Offset', '${u.frontier}');
    req.response.statusCode = 204;
    await req.response.close();
  }

  void _publish(FakeUpload u) {
    seedFile(u.path, u.bytes);
    u.state = 'COMMITTED';
    u.targetPath = u.path;
  }

  Future<void> _tusTerminate(HttpRequest req, String uid) async {
    final u = uploads[uid];
    if (u == null) {
      return _tusError(
        req,
        404,
        'NOT_FOUND',
        'upload: transfer session does not exist',
      );
    }
    if (u.state == 'COMMIT_UNCERTAIN') {
      // Abort never races the publish window (d1a #12).
      return _tusError(
        req,
        503,
        'OPERATION_UNCERTAIN',
        'upload: the session is inside the publish window',
      );
    }
    if (u.state == 'COMMITTED') {
      return _tusError(
        req,
        409,
        'RESOURCE_VERSION_CONFLICT',
        'upload: session already committed',
      );
    }
    u.state = 'ABORTED';
    req.response.headers.set('Tus-Resumable', '1.0.0');
    req.response.statusCode = 204;
    await req.response.close();
  }

  Future<void> _tusError(
    HttpRequest req,
    int status,
    String code,
    String message, {
    String? location,
  }) async {
    req.response.headers.contentType = ContentType(
      'text',
      'plain',
      charset: 'utf-8',
    );
    req.response.headers.set('Tus-Resumable', '1.0.0');
    if (location != null) req.response.headers.set('Location', location);
    req.response.statusCode = status;
    req.response.write('$code: $message\n');
    await req.response.close();
  }

  Future<void> _uploadAdjudicate(
    HttpRequest req,
    String uid,
    String body,
  ) async {
    final u = uploads[uid];
    if (u == null) {
      return _refuse(req, 404, 'NOT_FOUND', 'upload: no such session');
    }
    final map = body.isEmpty
        ? <String, dynamic>{}
        : jsonDecode(body) as Map<String, dynamic>;
    final decision = map['decision'] as String? ?? '';
    if (decision != 'CONFIRM' && decision != 'ABANDON') {
      return _refuse(
        req,
        422,
        'SCHEMA_INVALID',
        'upload: decision must be CONFIRM or ABANDON',
      );
    }
    if (u.state == 'COMMITTED' && decision == 'CONFIRM') {
      // A final tus offset cannot establish COMMITTED versus
      // COMMIT_UNCERTAIN. Explicit CONFIRM may read back an already
      // committed result idempotently; it never republishes or changes it.
      return _json(req, 200, _uploadView(u));
    }
    if (u.state != 'COMMIT_UNCERTAIN') {
      return _refuse(
        req,
        409,
        'RESOURCE_VERSION_CONFLICT',
        'upload: session does not need adjudication',
      );
    }
    if (decision == 'CONFIRM') {
      _publish(u);
    } else {
      u.state = 'ABORTED';
    }
    u.lastCode = null;
    u.lastReason = null;
    await _json(req, 200, _uploadView(u));
  }

  Future<void> _refuse(
    HttpRequest req,
    int status,
    String code,
    String message,
  ) async {
    await _json(req, status, {
      'error': {'code': code, 'message': message},
    });
  }

  // ---------------------------------------------------------------------
  // T6 planes (naslo-0t4.5.7 contract pins). Shapes replay
  // internal/api/{status,notify,operations,backup,sync,events}.go:
  // typed envelope refusals, keyset cursors (notifications seq decimal,
  // operations "createdAt|uid"), idempotent read-marking, the cancel
  // ledger and the SSE stream (hello + pushed frames, held open).
  // ---------------------------------------------------------------------

  Future<bool> _handleT6(
    HttpRequest req,
    String body,
    bool authenticated,
  ) async {
    final method = req.method;
    final path = req.uri.path;

    if (path == '/api/v1/status' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'status: session required');
        return true;
      }
      await _json(
        req,
        200,
        statusView ??
            {'collectedAt': '2026-01-01T12:00:00Z', 'temps': [], 'disks': []},
      );
      return true;
    }

    if (path == '/api/v1/capabilities' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'capabilities: session required');
        return true;
      }
      if (nextCapabilitiesRefusal != null) {
        final refusal = nextCapabilitiesRefusal!;
        nextCapabilitiesRefusal = null;
        await _json(req, refusal['status']! as int, {
          'error': {'code': refusal['code'], 'message': refusal['message']},
        });
        return true;
      }
      await _json(req, 200, {'modules': capabilityModules});
      return true;
    }

    if (path == '/api/v1/events' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'events: session required');
        return true;
      }
      if (nextEventsRefusal != null) {
        final refusal = nextEventsRefusal!;
        nextEventsRefusal = null;
        await _json(req, refusal['status']! as int, refusal['body']);
        return true;
      }
      if (eventsStale) {
        await _refuse(
          req,
          410,
          'OBSERVATION_STALE',
          'events: the resume cursor is older than the bus window',
        );
        return true;
      }
      final res = req.response;
      res.statusCode = 200;
      // dart:io's HttpResponse buffers body bytes by default and flush()
      // does not force them out (SDK 3.10 empirics: headers leave, the
      // chunk never does). SSE is exactly the unbuffered case; the real
      // hub (Go) writes frames straight through.
      res.bufferOutput = false;
      res.headers.contentType = ContentType(
        'text',
        'event-stream',
        charset: 'utf-8',
      );
      res.headers.set('Cache-Control', 'no-cache');
      // The hello frame rides the same serialized queue as later pushes
      // (IOSink flush binding), and the stream only becomes pushable
      // after the hello has actually left.
      await _enqueueSse(() async {
        res.write('id: $_sseSeq\nevent: hello\ndata: {"seq":$_sseSeq}\n\n');
        await res.flush();
      });
      _sseClients.add(req);
      // Held open until sseCloseAll(); the done future keeps the request
      // alive without blocking the handler loop.
      unawaited(res.done.whenComplete(() => _sseClients.remove(req)));
      return true;
    }

    if (path == '/api/v1/notifications' && method == 'GET') {
      if (!authenticated) {
        await _refuse(
          req,
          401,
          'UNAUTHORIZED',
          'notifications: session required',
        );
        return true;
      }
      if (nextNotificationsRefusal != null) {
        final refusal = nextNotificationsRefusal!;
        nextNotificationsRefusal = null;
        await _json(req, refusal['status']! as int, refusal['body']);
        return true;
      }
      final limit = int.tryParse(req.uri.queryParameters['limit'] ?? '') ?? 100;
      final cursor = req.uri.queryParameters['cursor'];
      var start = 0;
      if (cursor != null) {
        final after = int.tryParse(cursor);
        if (after == null || after < 1) {
          await _refuse(
            req,
            422,
            'SCHEMA_INVALID',
            'notifications: cursor must be a notification sequence number',
          );
          return true;
        }
        start = after; // rows are seq-ordered; seq = index+1
      }
      final page = notificationRows
          .skip(start)
          .take(limit)
          .toList(growable: false);
      final hasMore = start + page.length < notificationRows.length;
      final out = <String, Object?>{
        'notifications': page,
        'complete': !hasMore,
      };
      if (hasMore && page.isNotEmpty) {
        out['nextCursor'] = '${start + page.length}';
      }
      await _json(req, 200, out);
      return true;
    }

    if (path == '/api/v1/notifications/unread-count' && method == 'GET') {
      if (!authenticated) {
        await _refuse(
          req,
          401,
          'UNAUTHORIZED',
          'notifications: session required',
        );
        return true;
      }
      final unread = notificationRows
          .where((r) => (r['readAt'] as String?)?.isEmpty ?? true)
          .length;
      await _json(req, 200, {'unread': unread});
      return true;
    }

    final readMatch = RegExp(
      r'^/api/v1/notifications/([^/]+)/read$',
    ).firstMatch(path);
    if (readMatch != null && method == 'POST') {
      if (!authenticated) {
        await _refuse(
          req,
          401,
          'UNAUTHORIZED',
          'notifications: session required',
        );
        return true;
      }
      final uid = readMatch.group(1)!;
      final row = notificationRows.where((r) => r['uid'] == uid).firstOrNull;
      if (row == null) {
        await _refuse(req, 404, 'NOT_FOUND', 'notifications: no such record');
        return true;
      }
      // Idempotent: only the FIRST read lands (the replay never overwrites
      // the first-read moment, notify.go).
      row['readAt'] ??= '2026-01-01T13:00:00Z';
      row['state'] = 'read';
      req.response.statusCode = 204;
      await req.response.close();
      return true;
    }

    if (path == '/api/v1/operations' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'operations: session required');
        return true;
      }
      final limit = int.tryParse(req.uri.queryParameters['limit'] ?? '') ?? 100;
      final cursor = req.uri.queryParameters['cursor'];
      var start = 0;
      if (cursor != null) {
        final m = RegExp(r'^([^|]+)\|([^|]+)$').firstMatch(cursor);
        if (m == null) {
          await _refuse(
            req,
            422,
            'SCHEMA_INVALID',
            'operations: cursor must be an operation continuation anchor',
          );
          return true;
        }
        final anchor = operationRows.indexWhere(
          (r) => r['uid'] == m.group(2) && r['createdAt'] == m.group(1),
        );
        start = anchor < 0 ? 0 : anchor + 1;
      }
      final page = operationRows
          .skip(start)
          .take(limit)
          .toList(growable: false);
      final hasMore = start + page.length < operationRows.length;
      final out = <String, Object?>{'operations': page, 'complete': !hasMore};
      if (hasMore && page.isNotEmpty) {
        final last = page.last;
        out['nextCursor'] = '${last['createdAt']}|${last['uid']}';
      }
      await _json(req, 200, out);
      return true;
    }

    final opMatch = RegExp(
      r'^/api/v1/operations/([^/]+)(/cancel)?$',
    ).firstMatch(path);
    if (opMatch != null) {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'operations: session required');
        return true;
      }
      final uid = opMatch.group(1)!;
      final row = operationRows.where((r) => r['uid'] == uid).firstOrNull;
      if (row == null) {
        await _refuse(req, 404, 'NOT_FOUND', 'operations: no such operation');
        return true;
      }
      if (method == 'GET') {
        await _json(req, 200, row);
        return true;
      }
      if (method == 'POST' && opMatch.group(2) == '/cancel') {
        await _cancel(req, uid, row);
        return true;
      }
    }

    if (path == '/api/v1/backup/tasks' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'backup: session required');
        return true;
      }
      await _json(req, 200, {'tasks': backupTaskRows});
      return true;
    }

    // naslo-zq7a: one job's OPEN conflicts (decision view).
    final conflictsMatch =
        RegExp(r'^/api/v1/sync/jobs/([^/]+)/conflicts$').firstMatch(path);
    if (conflictsMatch != null && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'sync: session required');
        return true;
      }
      await _json(req, 200, {
        'jobUid': conflictsMatch.group(1)!,
        'conflicts': syncConflictRows[conflictsMatch.group(1)!] ??
            const <Map<String, Object?>>[],
      });
      return true;
    }

    // naslo-zq7a: one task's restore points.
    final pointsMatch =
        RegExp(r'^/api/v1/backup/tasks/([^/]+)/points$').firstMatch(path);
    if (pointsMatch != null && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'backup: session required');
        return true;
      }
      await _json(req, 200, {
        'taskUid': pointsMatch.group(1)!,
        'points':
            backupPointRows[pointsMatch.group(1)!] ?? const <Map<String, Object?>>[],
      });
      return true;
    }

    // naslo-y6b1 task control: manual run / scheduling pause-resume.
    final syncRunMatch =
        RegExp(r'^/api/v1/sync/jobs/([^/]+)/run$').firstMatch(path);
    if (syncRunMatch != null && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'sync: session required');
        return true;
      }
      if (nextWriteRefusal != null) {
        _takeWriteRefusal(req);
        return true;
      }
      syncRunCalls.add(syncRunMatch.group(1)!);
      await _json(req, 202, {
        'uid': 'op-sync-run-1',
        'kind': 'sync.run',
        'target': 'sync/job/${syncRunMatch.group(1)}',
        'state': 'queued',
        'createdAt': '2026-01-01T12:00:00.000000000Z',
      });
      return true;
    }
    final syncPauseMatch =
        RegExp(r'^/api/v1/sync/jobs/([^/]+)/(pause|resume)$').firstMatch(path);
    if (syncPauseMatch != null && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'sync: session required');
        return true;
      }
      if (nextWriteRefusal != null) {
        _takeWriteRefusal(req);
        return true;
      }
      final uid = syncPauseMatch.group(1)!;
      final pause = syncPauseMatch.group(2) == 'pause';
      syncPauseCalls.add('$uid:${pause ? 'pause' : 'resume'}');
      for (final row in syncJobRows) {
        if (row['uid'] == uid) row['paused'] = pause;
      }
      final job = syncJobRows.firstWhere((r) => r['uid'] == uid,
          orElse: () => <String, Object?>{});
      await _json(req, 200, job);
      return true;
    }
    final backupRunMatch =
        RegExp(r'^/api/v1/backup/tasks/([^/]+)/run$').firstMatch(path);
    if (backupRunMatch != null && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'backup: session required');
        return true;
      }
      if (nextWriteRefusal != null) {
        _takeWriteRefusal(req);
        return true;
      }
      backupRunCalls.add(backupRunMatch.group(1)!);
      await _json(req, 202, {
        'uid': 'op-backup-run-1',
        'kind': 'protection.backup.run',
        'target': backupRunMatch.group(1),
        'state': 'queued',
        'danger': 'NORMAL',
        'confirm': 'NOT_REQUIRED',
      });
      return true;
    }
    if (path == '/api/v1/sync/jobs' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'sync: session required');
        return true;
      }
      final limit = int.tryParse(req.uri.queryParameters['limit'] ?? '') ?? 100;
      final cursor = req.uri.queryParameters['cursor'];
      var start = 0;
      if (cursor != null) {
        final idx = syncJobRows.indexWhere((r) => r['uid'] == cursor);
        start = idx < 0 ? 0 : idx + 1;
      }
      final page = syncJobRows.skip(start).take(limit).toList(growable: false);
      final hasMore = start + page.length < syncJobRows.length;
      final out = <String, Object?>{'jobs': page, 'complete': !hasMore};
      if (hasMore && page.isNotEmpty) {
        out['nextCursor'] = '${page.last['uid']}';
      }
      await _json(req, 200, out);
      return true;
    }

    // -------------------------------------------------------------------
    // T7 push device face (naslo-0t4.5.8). Shapes replay
    // internal/api/push_devices.go: session gate, {token,label} body,
    // token-UNIQUE upsert (ownership transfer, created_at preserved),
    // 204 deregister, unknown/foreign id -> the same 404 NOT_FOUND.
    // -------------------------------------------------------------------
    if (path == '/api/v1/push-devices' && method == 'GET') {
      if (!authenticated) {
        await _refuse(
          req,
          401,
          'UNAUTHORIZED',
          'push devices: session required',
        );
        return true;
      }
      if (nextPushRefusal != null) {
        final refusal = nextPushRefusal!;
        nextPushRefusal = null;
        await _json(req, refusal['status']! as int, refusal['body']);
        return true;
      }
      await _json(req, 200, {'devices': pushDeviceRows});
      return true;
    }

    if (path == '/api/v1/push-devices' && method == 'POST') {
      if (!authenticated) {
        await _refuse(
          req,
          401,
          'UNAUTHORIZED',
          'push devices: session required',
        );
        return true;
      }
      if (nextPushRefusal != null) {
        final refusal = nextPushRefusal!;
        nextPushRefusal = null;
        await _json(req, refusal['status']! as int, refusal['body']);
        return true;
      }
      final map = body.isEmpty
          ? <String, dynamic>{}
          : jsonDecode(body) as Map<String, dynamic>;
      final token = map['token'] as String?;
      final label = map['label'] as String?;
      // Shape rejections mirror the domain's validateDeviceFields
      // (SCHEMA_INVALID, reasons in the message).
      final problems = <String>[];
      if (token == null || token.trim().isEmpty) {
        problems.add('token is required');
      } else if (token.length > 512) {
        problems.add('token exceeds 512 characters');
      }
      if (label == null) {
        problems.add('label is required');
      } else if (label.length > 128) {
        problems.add('label exceeds 128 characters');
      }
      if (problems.isNotEmpty) {
        await _refuse(
          req,
          422,
          'SCHEMA_INVALID',
          'notify: device registration rejected: ${problems.join('; ')}',
        );
        return true;
      }
      pushDeviceClock = pushDeviceClock.add(const Duration(minutes: 1));
      final now = pushDeviceClock.toIso8601String();
      final existing = pushDeviceRows.indexWhere((r) => r['token'] == token);
      if (existing >= 0) {
        // Upsert: ownership transfer + label update; created_at kept.
        final row = pushDeviceRows[existing];
        row['principal'] = 'u-00000001';
        row['label'] = label!;
        row['updatedAt'] = now;
        await _json(req, 201, row);
        return true;
      }
      _pushDeviceCounter += 1;
      final row = <String, Object?>{
        'id': 'pd-${_pushDeviceCounter.toString().padLeft(8, '0')}',
        'principal': 'u-00000001',
        'token': token,
        'label': label!,
        'createdAt': now,
        'updatedAt': now,
      };
      pushDeviceRows.add(row);
      await _json(req, 201, row);
      return true;
    }

    final pushDelete = RegExp(
      r'^/api/v1/push-devices/([^/]+)$',
    ).firstMatch(path);
    if (pushDelete != null && method == 'DELETE') {
      if (!authenticated) {
        await _refuse(
          req,
          401,
          'UNAUTHORIZED',
          'push devices: session required',
        );
        return true;
      }
      final id = pushDelete.group(1)!;
      final idx = pushDeviceRows.indexWhere((r) => r['id'] == id);
      if (idx < 0) {
        await _refuse(
          req,
          404,
          'NOT_FOUND',
          'notify: push device not found for this principal',
        );
        return true;
      }
      if (!pushDeregisterLeavesRow) {
        pushDeviceRows.removeAt(idx);
      }
      req.response.statusCode = 204;
      await req.response.close();
      return true;
    }

    return false;
  }

  // ---------------------------------------------------------------------
  // Photos face (Phase 4, naslo-3wkv): the /api/photos read shapes the
  // browse loop consumes - timeline buckets, one bucket's asset refs,
  // asset metadata, thumbnail/preview renders. Session-gated like the
  // real face (session guard -> 401 without a session).
  // ---------------------------------------------------------------------
  Future<bool> _handlePhotos(
    HttpRequest req,
    String body,
    bool authenticated,
  ) async {
    final method = req.method;
    final path = req.uri.path;

    if (path == '/api/photos/timeline/buckets' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'photos: session required');
        return true;
      }
      if (nextPhotosRefusal != null) {
        final refusal = nextPhotosRefusal!;
        nextPhotosRefusal = null;
        await _json(req, refusal['status']! as int, {
          'error': {'code': refusal['code'], 'message': refusal['message']},
        });
        return true;
      }
      // naslo-zq7a: the albumId filter selects the album-scoped rows (the
      // album face's listing path).
      final albumId = req.uri.queryParameters['albumId'];
      final rows = albumId == null || albumId.isEmpty
          ? photoBucketRows
          : (photoAlbumBucketRows[albumId] ?? const <Map<String, Object?>>[]);
      await _json(req, 200, {
        'buckets': [
          for (final b in rows)
            {'timeBucket': b['timeBucket'], 'count': b['count']},
        ],
      });
      return true;
    }

    if (path == '/api/photos/timeline/bucket' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'photos: session required');
        return true;
      }
      if (nextPhotosRefusal != null) {
        final refusal = nextPhotosRefusal!;
        nextPhotosRefusal = null;
        await _json(req, refusal['status']! as int, {
          'error': {'code': refusal['code'], 'message': refusal['message']},
        });
        return true;
      }
      final key = req.uri.queryParameters['timeBucket'] ?? '';
      final albumId = req.uri.queryParameters['albumId'];
      final pool = albumId == null || albumId.isEmpty
          ? photoBucketRows
          : (photoAlbumBucketRows[albumId] ?? const <Map<String, Object?>>[]);
      final row = pool.where((b) => b['timeBucket'] == key).firstOrNull;
      if (row == null) {
        await _refuse(req, 404, 'NOT_FOUND', 'photos: no such time bucket');
        return true;
      }
      await _json(req, 200, {
        'timeBucket': row['timeBucket'],
        'count': row['count'],
        'assets': row['assets'],
      });
      return true;
    }

    final thumbMatch = RegExp(
      r'^/api/photos/assets/([^/]+)/thumbnail$',
    ).firstMatch(path);
    if (thumbMatch != null && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'photos: session required');
        return true;
      }
      final id = thumbMatch.group(1)!;
      final size = req.uri.queryParameters['size'] ?? 'thumbnail';
      if (size != 'thumbnail' && size != 'preview') {
        await _refuse(req, 422, 'SCHEMA_INVALID',
            'photos: size must be thumbnail or preview');
        return true;
      }
      final bytes = photoRenderBytes['$id|$size'] ??
          photoRenderBytes[id] ??
          tinyPng;
      req.response.statusCode = 200;
      req.response.headers.contentType = ContentType.binary;
      req.response.add(bytes);
      await req.response.close();
      return true;
    }

    final assetMatch = RegExp(r'^/api/photos/assets/([^/]+)$')
        .firstMatch(path);
    if (assetMatch != null && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'photos: session required');
        return true;
      }
      final view = photoAssetViews[assetMatch.group(1)!];
      if (view == null) {
        await _refuse(req, 404, 'NOT_FOUND', 'photos: no such asset');
        return true;
      }
      await _json(req, 200, view);
      return true;
    }

    // naslo-zq7a: the single-asset write (PUT) - the answer is the
    // UPDATED asset (write-after-observe).
    if (assetMatch != null && method == 'PUT') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'photos: session required');
        return true;
      }
      final id = assetMatch.group(1)!;
      final view = photoAssetViews[id];
      if (view == null) {
        await _refuse(req, 404, 'NOT_FOUND', 'photos: no such asset');
        return true;
      }
      photoAssetUpdates.add('PUT:$id:$body');
      final updated = Map<String, Object?>.of(view);
      final patch = jsonDecode(body) as Map<String, Object?>;
      if (patch case {'isFavorite': final bool f}) updated['isFavorite'] = f;
      if (patch case {'archived': final bool a}) updated['isArchived'] = a;
      if (patch case {'description': final String d}) updated['description'] = d;
      photoAssetViews[id] = updated;
      await _json(req, 200, updated);
      return true;
    }

    // naslo-zq7a: trash (DELETE /assets) - 204, ids recorded.
    if (path == '/api/photos/assets' && method == 'DELETE') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'photos: session required');
        return true;
      }
      final ids = (jsonDecode(body) as Map<String, Object?>)['ids'];
      photoTrashRequests.add((ids as List<Object?>).cast<String>().join(','));
      req.response.statusCode = 204;
      await req.response.close();
      return true;
    }

    // naslo-zq7a: the original/video content legs (Range-passthrough
    // byte streams).
    final contentMatch = RegExp(r'^/api/photos/assets/([^/]+)/(original|video)$')
        .firstMatch(path);
    if (contentMatch != null && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'photos: session required');
        return true;
      }
      final bytes = photoOriginalBytes[contentMatch.group(1)!];
      if (bytes == null) {
        await _refuse(req, 404, 'NOT_FOUND', 'photos: no such asset');
        return true;
      }
      req.response.statusCode = 200;
      req.response.headers.contentType = ContentType.binary;
      req.response.add(bytes);
      await req.response.close();
      return true;
    }

    // naslo-zq7a: the albums list.
    if (path == '/api/photos/albums' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'photos: session required');
        return true;
      }
      await _json(req, 200, {'albums': photoAlbumRows});
      return true;
    }

    return false;
  }

  // ---------------------------------------------------------------------
  // Media face (Phase 4, naslo-3wkv): the /api/media shapes the browse
  // loop consumes - home, libraries, items (parentId/recursive), item
  // detail, seasons/episodes, playback prepare/start/progress/stop, and
  // the ticketed image/resource routes.
  // ---------------------------------------------------------------------
  Future<bool> _handleMedia(
    HttpRequest req,
    String body,
    bool authenticated,
  ) async {
    final method = req.method;
    final path = req.uri.path;

    Map<String, Object?> mediaRefusal() {
      final refusal = nextMediaRefusal!;
      nextMediaRefusal = null;
      return {
        'error': {'code': refusal['code'], 'message': refusal['message']},
      };
    }

    if (path == '/api/media/home' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'media: session required');
        return true;
      }
      if (nextMediaRefusal != null) {
        await _json(req, nextMediaRefusal!['status']! as int, mediaRefusal());
        return true;
      }
      await _json(
        req,
        200,
        mediaHomeView ??
            {'libraries': [], 'resume': [], 'latest': []},
      );
      return true;
    }

    if (path == '/api/media/libraries' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'media: session required');
        return true;
      }
      if (nextMediaRefusal != null) {
        await _json(req, nextMediaRefusal!['status']! as int, mediaRefusal());
        return true;
      }
      await _json(req, 200, {'libraries': mediaLibraryRows});
      return true;
    }

    if (path == '/api/media/items' && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'media: session required');
        return true;
      }
      if (nextMediaRefusal != null) {
        await _json(req, nextMediaRefusal!['status']! as int, mediaRefusal());
        return true;
      }
      final parentId = req.uri.queryParameters['parentId'] ?? '';
      final page = mediaItemRows
          .where((i) => i['parentId'] == parentId)
          .toList(growable: false);
      await _json(req, 200, {'items': page, 'total': page.length});
      return true;
    }

    final seasonsMatch = RegExp(r'^/api/media/items/([^/]+)/seasons$')
        .firstMatch(path);
    if (seasonsMatch != null && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'media: session required');
        return true;
      }
      final seriesId = seasonsMatch.group(1)!;
      final page = mediaItemRows
          .where((i) => i['parentId'] == seriesId && i['type'] == 'Season')
          .toList(growable: false);
      await _json(req, 200, {'items': page, 'total': page.length});
      return true;
    }

    final episodesMatch = RegExp(r'^/api/media/items/([^/]+)/episodes$')
        .firstMatch(path);
    if (episodesMatch != null && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'media: session required');
        return true;
      }
      final seasonId = req.uri.queryParameters['seasonId'] ?? '';
      final page = mediaItemRows
          .where((i) => i['parentId'] == seasonId)
          .toList(growable: false);
      await _json(req, 200, {'items': page, 'total': page.length});
      return true;
    }

    final itemMatch = RegExp(r'^/api/media/items/([^/]+)$').firstMatch(path);
    if (itemMatch != null && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'media: session required');
        return true;
      }
      final row = mediaItemRows
          .where((i) => i['id'] == itemMatch.group(1)!)
          .firstOrNull;
      if (row == null) {
        await _refuse(req, 404, 'NOT_FOUND', 'media: no such item');
        return true;
      }
      await _json(req, 200, row);
      return true;
    }

    final playbackMatch = RegExp(
      r'^/api/media/playback/([^/]+)/(prepare|start|progress|stop)$',
    ).firstMatch(path);
    if (playbackMatch != null && method == 'POST') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'media: session required');
        return true;
      }
      final itemId = playbackMatch.group(1)!;
      final verb = playbackMatch.group(2)!;
      final map = body.isEmpty
          ? <String, dynamic>{}
          : jsonDecode(body) as Map<String, dynamic>;
      if (verb == 'prepare') {
        if (nextMediaRefusal != null) {
          await _json(
              req, nextMediaRefusal!['status']! as int, mediaRefusal());
          return true;
        }
        final row = mediaItemRows
            .where((i) => i['id'] == itemId)
            .firstOrNull;
        if (row == null) {
          await _refuse(req, 404, 'NOT_FOUND', 'media: no such item');
          return true;
        }
        await _json(
          req,
          200,
          mediaPlaybackPlan ??
              {
                'playSessionId': 'ps-fake-1',
                'method': 'DirectPlay',
                'resourceUrl': '/api/media/resources/ticket-fake-1?tag=x',
                'container': 'mp4',
                'runtimeTicks': 7200000000,
              },
        );
        return true;
      }
      // start/progress/stop: playSessionId is required (media.go).
      final psid = map['playSessionId'] as String? ?? '';
      if (psid.isEmpty) {
        await _refuse(
          req,
          422,
          'SCHEMA_INVALID',
          'media: playSessionId is required',
        );
        return true;
      }
      mediaPlaybackReports.add('$verb:$itemId:$psid:${map['positionTicks']}');
      req.response.statusCode = 204;
      await req.response.close();
      return true;
    }

    final imageMatch = RegExp(r'^/api/media/(resources/.+)$').firstMatch(path);
    if (imageMatch != null && method == 'GET') {
      if (!authenticated) {
        await _refuse(req, 401, 'UNAUTHORIZED', 'media: session required');
        return true;
      }
      final urlPath = '$path?${req.uri.query}';
      final bytes = mediaImageBytesByUrl[urlPath] ?? mediaResourceBytes;
      req.response.statusCode = 200;
      req.response.headers.contentType = ContentType.binary;
      req.response.add(bytes);
      await req.response.close();
      return true;
    }

    return false;
  }

  Future<void> _cancel(
    HttpRequest req,
    String uid,
    Map<String, Object?> row,
  ) async {
    final key = req.headers.value('idempotency-key');
    if (key == null || key.isEmpty) {
      await _refuse(
        req,
        428,
        'PRECONDITION_REQUIRED',
        'operations: cancel requires an Idempotency-Key header',
      );
      return;
    }
    if (nextCancelRefusal != null) {
      final refusal = nextCancelRefusal!;
      nextCancelRefusal = null;
      await _json(req, refusal['status']! as int, refusal['body']);
      return;
    }
    final recorded = _cancelLedger[key];
    if (recorded != null) {
      if (recorded != uid) {
        await _refuse(
          req,
          409,
          'IDEMPOTENCY_KEY_REUSED',
          'operations: Idempotency-Key already bound to another request',
        );
        return;
      }
      // Replay: the recorded outcome, same 200 envelope.
      await _json(req, 200, row);
      return;
    }
    final state = row['state'] as String?;
    const terminal = {'succeeded', 'failed', 'cancelled', 'interrupted'};
    if (state != null && terminal.contains(state)) {
      await _refuse(
        req,
        409,
        'DEPENDENCY_BLOCKED',
        'operations: the operation already reached a terminal state',
      );
      return;
    }
    _cancelLedger[key] = uid;
    if (!cancelReceiptStaysRunning) {
      row['state'] = 'cancelled';
      row['finishedAt'] = '2026-01-01T14:00:00Z';
      row['updatedAt'] = '2026-01-01T14:00:00Z';
      row['errorMessage'] = 'cancelled by user';
    }
    // The answer is the row AS OF RESPONSE TIME (running legs may still
    // show running; the fake models both cases).
    await _json(req, 200, row);
  }

  Future<void> _refuseRaw(
    HttpRequest req,
    int status,
    Map<String, Object?> body,
  ) => _json(req, status, body);
}

/// One in-flight transfer session on the fake (mirror of the wire view).
class FakeUpload {
  FakeUpload({
    required this.uid,
    required this.rootId,
    required this.path,
    required this.totalSize,
    required this.digest,
  });

  final String uid;

  /// The destination root the create declared (the resolved-root pin).
  final String rootId;
  final String path;
  final int totalSize;
  final String digest;
  final List<int> bytes = <int>[];
  int frontier = 0;
  int revision = 1;
  String state = 'PENDING';
  String? targetPath;
  String? lastCode;
  String? lastReason;
}
