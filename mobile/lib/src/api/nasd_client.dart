/*
 * Typed facade over the generated nasd_api client (naslo-awk seam ②).
 *
 * Layering (mirrors web/ where generated types would sit under the
 * client.ts boundary):
 *   generated per-endpoint code  ->  THIS facade  ->  UI / e2e
 * - the generated ApiClient is constructed with our NasdHttpClient, so
 *   cookie lifecycle / CSRF echo / Idempotency-Key ride every call;
 * - non-2xx responses arrive as nasd_api.ApiException(status, body);
 *   guard() decodes the error envelope once (api_error.dart), fires the
 *   401 event seam unless the call opted out, and rethrows a typed
 *   ApiError. Transport-level ApiExceptions (inner cause attached: DNS,
 *   refused, TLS) are rethrown untouched - "no envelope at all" is a
 *   different fact from "the server refused" and is never re-shaped.
 */
import 'dart:convert' show base64Encode, Utf8Decoder, jsonEncode, utf8;
import 'dart:io' show File, HttpClient;
import 'dart:typed_data' show BytesBuilder, Uint8List;

import 'package:http/http.dart' as http;
import 'package:nasd_api/api.dart' as gen;

import 'api_error.dart';
import 'cookie_jar.dart';
import 'nasd_http_client.dart';
import 'unauthorized_events.dart';

/// A tus creation receipt. [uid] is derived from the server's Location
/// header; [totalSize] is the declared Upload-Length.
class TusUploadResource {
  const TusUploadResource({required this.uid, required this.totalSize});

  final String uid;
  final int totalSize;
}

/// A server-confirmed tus offset, read with HEAD.
class TusUploadOffset {
  const TusUploadOffset({required this.offset, required this.totalSize});

  final int offset;
  final int totalSize;
}

/// tusd's wire refusal is text/plain (`ERROR_CODE: message`), not the
/// generated API's JSON envelope. Keep both words verbatim and retain a
/// Location when creation itself entered COMMIT_UNCERTAIN.
class TusUploadError implements Exception {
  const TusUploadError({
    required this.status,
    required this.code,
    required this.message,
    required this.body,
    this.locationUid,
  });

  final int status;
  final String code;
  final String message;
  final String body;
  final String? locationUid;

  @override
  String toString() => 'TusUploadError($status, $code): $message';
}

/// naslo-0cx7x ③: the ONE trailing-slash normalization for a NAS address.
///
/// The registration sheet stores what the user typed (`Uri.parse` keeps a
/// terminating '/'), while several transport legs append '/api/v1/...'
/// themselves: a slash-terminated base makes them emit '//api/v1/...'.
/// Folding the slash at the single entry point of a session's transport
/// (NasdClient.connect) makes every leg - the generated client's basePath
/// included - agree on one shape.
///
/// A bare authority stays pathless; a lone '/' folds to the empty path so
/// the appended legs are unambiguous.
Uri normalizeBaseUrl(Uri baseUrl) {
  var path = baseUrl.path;
  while (path.length > 1 && path.endsWith('/')) {
    path = path.substring(0, path.length - 1);
  }
  if (path == '/') path = '';
  if (path == baseUrl.path) return baseUrl;
  return baseUrl.replace(path: path);
}

class NasdClient {
  NasdClient._({
    required this.baseUrl,
    required this.jar,
    required this.events,
    required gen.ApiClient apiClient,
  }) : _api = apiClient,
       auth = gen.AuthApi(apiClient),
       setup = gen.SetupApi(apiClient),
       filesApi = gen.FilesApi(apiClient),
       _uploadsApi = gen.UploadsApi(apiClient),
       systemApi = gen.SystemApi(apiClient),
       notificationsApi = gen.NotificationsApi(apiClient),
       operationsApi = gen.OperationsApi(apiClient),
       backupApi = gen.BackupApi(apiClient),
       syncApi = gen.SyncApi(apiClient),
       photosApi = gen.PhotosApi(apiClient),
       mediaApi = gen.MediaApi(apiClient);

  /// One client per NAS instance; the jar IS the per-instance session
  /// isolation boundary (§11.2 multi-NAS switching). [httpClient]
  /// injects the inner transport (tests construct a real HttpClient
  /// under HttpOverrides.runZoned - flutter_test's global mock would
  /// otherwise answer every request with an empty 400).
  factory NasdClient.connect(
    Uri baseUrl, {
    UnauthorizedEvents? events,
    HttpClient? httpClient,
  }) {
    // naslo-0cx7x ③: the ONE trailing-slash normalization point. The
    // registration sheet accepts what the user typed ('http://nas:8090/'
    // is an ordinary address); the hand-built legs below all append
    // '/api/v1/...' and would emit '//api/v1/...' from a slash-terminated
    // base, while the generated client takes its basePath verbatim.
    final normalized = normalizeBaseUrl(baseUrl);
    final jar = CookieJar();
    final unauthorized = events ?? UnauthorizedEvents();
    final http = NasdHttpClient(jar: jar, inner: httpClient);
    final apiClient = gen.ApiClient(basePath: normalized.toString())
      ..client = http;
    return NasdClient._(
      baseUrl: normalized,
      jar: jar,
      events: unauthorized,
      apiClient: apiClient,
    );
  }

  final Uri baseUrl;
  final CookieJar jar;
  final UnauthorizedEvents events;
  final gen.ApiClient _api;

  final gen.AuthApi auth;
  final gen.SetupApi setup;
  final gen.FilesApi filesApi;
  final gen.UploadsApi _uploadsApi;

  /// T6 surfaces (naslo-0t4.5.7): status overview, in-app notifications,
  /// the Operation task center, read-only backup status, sync job list.
  final gen.SystemApi systemApi;
  final gen.NotificationsApi notificationsApi;
  final gen.OperationsApi operationsApi;
  final gen.BackupApi backupApi;
  final gen.SyncApi syncApi;

  /// T8 surface RETIRED (Phase 4, naslo-3wkv): the apps face was a NAS
  /// management plane. The content core (cmd/contentd) does not mount it
  /// - the face answers typed 404 there
  /// (internal/contentcore/routeprobe_test.go pins the absence) - so the
  /// mobile facade carries NO apps API at all: no field, no method, no
  /// screen. The old "mobile-safe subset" ruling described a surface this
  /// build must not consume; the relocation removes it instead of gating
  /// it (a gate would suggest the face exists behind it - it does not).
  final gen.PhotosApi photosApi;
  final gen.MediaApi mediaApi;

  http.Client get httpClient => _api.client;

  /// Runs [body] and maps the generated client's HTTP-failure exception
  /// onto the typed ApiError surface. [skip401Event] suppresses the 401
  /// event for THIS call (per-request credential re-checks - e.g. the
  /// login form itself).
  Future<T> guard<T>(
    Future<T> Function() body, {
    bool skip401Event = false,
  }) async {
    try {
      return await body();
    } on gen.ApiException catch (e) {
      if (e.innerException != null) {
        // Transport failure (connection refused/DNS/TLS): no envelope
        // exists. Rethrow verbatim; never fake an envelope.
        rethrow;
      }
      final err = decodeErrorEnvelope(status: e.code, body: e.message);
      if (err.status == 401 && !skip401Event) events.raise(401);
      throw err;
    }
  }

  /// POST /api/v1/login (password + optional TOTP). The 401 here is a
  /// per-request credential refusal, not session death - skip401Event:
  /// true, exactly like web/src/api/auth.ts login().
  Future<gen.LoginResponse?> login({
    required String loginName,
    required String password,
    String? totp,
  }) => guard(
    () => auth.login(
      gen.LoginRequest(loginName: loginName, password: password, totp: totp),
    ),
    skip401Event: true,
  );

  /// POST /api/v1/logout (idempotent; 204 + both cookies expired).
  Future<void> logout() => guard(() => auth.logout());

  /// GET /api/v1/account/sessions - THIS principal's ACTIVE sessions,
  /// oldest-first as the server answers (the client never re-sorts).
  Future<List<gen.AccountSession>> listAccountSessions() async {
    final res = await guard(() => auth.accountSessionsList());
    return res?.sessions ?? const <gen.AccountSession>[];
  }

  /// DELETE /api/v1/account/sessions/{id} - revoke one session by its
  /// 12-hex id prefix. Revoking the CURRENT session is that session's
  /// logout: the 204 stands and every later call answers 401.
  Future<void> revokeAccountSession(String id) =>
      guard(() => auth.accountSessionRevoke(id));

  /// GET /api/v1/account/totp/setup - mint a base32 secret + otpauth URI
  /// for enrolment (the secret is shown/skaned once, never stored by us).
  Future<gen.TotpSetupResponse?> totpSetup() => guard(() => auth.totpSetup());

  /// POST /api/v1/account/totp/enable - confirm enrolment with a code.
  /// [reauthTicket] 是 account.totp.enable 的一次性重认证票(naslo-zhop:
  /// X-Naslo-Reauth,服务端缺席 428),经 [totpEnableReauthTicket] 从
  /// /account/reauth 获取(naslo-zzmh)。
  Future<gen.TotpEnableResponse?> totpEnable(String code, String reauthTicket) =>
      guard(() => auth.totpEnable(reauthTicket, gen.TotpCodeRequest(code: code)));

  /// POST /api/v1/account/totp/disable - unbind with a current code.
  /// [reauthTicket] 同 totpEnable(操作词 account.totp.disable),经
  /// [totpDisableReauthTicket] 获取(naslo-zzmh)。
  Future<gen.TotpEnableResponse?> totpDisable(String code, String reauthTicket) =>
      guard(() => auth.totpDisable(reauthTicket, gen.TotpCodeRequest(code: code)));

  /// 导票词表(naslo-zzmh):服务端敏感受权词表的自助凭据族子集
  /// (internal/api/reauth.go selfServiceReauthOperations)。operation 词
  /// 必须逐字是服务端注册的,否则导票被 SCHEMA_INVALID 拒;自助族还钉死
  /// target == 会话主体自己的 uid(会话窃取者不能替别的账户铸授权)。
  static const String _reauthOpTotpEnable = 'account.totp.enable';
  static const String _reauthOpTotpDisable = 'account.totp.disable';

  /// POST /api/v1/account/reauth - 导票:一次性敏感操作重认证票
  /// (naslo-zhop §4.1;naslo-zzmh 补上 App 侧缺失的导票腿)。[operation]
  /// 是服务端注册的敏感操作词;[target] 自助凭据族恒为会话主体自己的
  /// uid;[intent] 是票授权的完整变更请求体。新鲜凭据证明 = 当前口令
  /// [password],现行 MFA 策略要求时加 [totp](401
  /// "reauth: second factor required" 是补码重试的信号,web/src/api/
  /// reauth.ts requestSensitive 同姿势;passkey 路径不在本轮 App 面)。
  /// 票只从本端点获取,调用方绝不本地拼造票形——绑定事实(会话/操作者/
  /// 操作/意图)由服务端钉测保证(naslo-zzmh 验收三)。本腿的 401 是逐
  /// 请求凭据拒绝,不是会话死亡:skip401Event,与 login() 同款。
  Future<String> accountSensitiveReauthTicket({
    required String operation,
    required String target,
    required Object intent,
    required String password,
    String? totp,
  }) async {
    final res = await guard(
      () => auth.accountSensitiveReauth(
        gen.AccountSensitiveReauthRequest(
          operation: operation,
          target: target,
          intent: intent,
          password: password,
          totp: totp,
        ),
      ),
      skip401Event: true,
    );
    return res!.ticket;
  }

  /// enable 动词的绑定词形导票(naslo-zzmh):operation
  /// account.totp.enable、target = 会话主体自己的 uid([principalUid])、
  /// intent {}(6 位验证码是 30 秒时效事实,签发时不可预绑定,
  /// internal/api/totp.go 文件头裁决)。取票时主体尚无 ACTIVE 因子,
  /// 口令单独即完整新鲜凭据证明([totp] 留空)。
  Future<String> totpEnableReauthTicket({
    required String principalUid,
    required String password,
    String? totp,
  }) =>
      accountSensitiveReauthTicket(
        operation: _reauthOpTotpEnable,
        target: principalUid,
        intent: const <String, String>{},
        password: password,
        totp: totp,
      );

  /// disable 动词的绑定词形导票(naslo-zzmh):operation
  /// account.totp.disable,余同 [totpEnableReauthTicket]。因子在册期间
  /// 现行 MFA 策略在取票步就要求第二因素:先不传 [totp] 会得到 401
  /// "reauth: second factor required",携码重试取票。防重放水位随每次
  /// 成功验证推进——取票用的码与 totpDisable() 的码需来自不同步号。
  Future<String> totpDisableReauthTicket({
    required String principalUid,
    required String password,
    String? totp,
  }) =>
      accountSensitiveReauthTicket(
        operation: _reauthOpTotpDisable,
        target: principalUid,
        intent: const <String, String>{},
        password: password,
        totp: totp,
      );

  /// Cheap authenticated probe for session rehydration: true when the
  /// restored cookie still authenticates, false ONLY on a 401 (dead
  /// session -> the caller clears the local credential material). Other
  /// failures rethrow (an unreachable server is NOT a dead session -
  /// 三态纪律: never collapse UNCERTAIN into FAILED). The 401 event is
  /// suppressed: a dead RESTORED cookie is local hygiene, not a
  /// server-driven authz epoch.
  Future<bool> sessionAlive() async {
    try {
      await guard(() => auth.accountSessionsList(), skip401Event: true);
      return true;
    } on ApiError catch (e) {
      if (e.isUnauthenticated) return false;
      rethrow;
    }
  }

  /* --------------------------------------------------------------------- */
  /* Files read plane (naslo-0t4.5.4; contract: internal/api/files.go)      */
  /* --------------------------------------------------------------------- */

  /// GET /api/v1/files/roots - the session's registered Storage roots
  /// (naslo-i6yt: the root-resolution face; contract:
  /// internal/api/files_roots.go). The answer is the principal's
  /// effective-authority-covered roots + the virtual aggregate marker;
  /// an empty array is the honest empty state (never a fabricated
  /// default root). The virtual root id is NOT addressable - verbs
  /// refuse it typed - so callers must pick an id from [roots].
  Future<gen.FilesRootsView> filesRoots() async {
    final res = await guard(() => filesApi.filesRoots());
    return res!;
  }

  /// POST /api/v1/files/list - one page of a directory walk. The cursor is
  /// a server-signed opaque string echoed back VERBATIM; a continuation
  /// that cannot be honored answers 410 RESCAN_REQUIRED (typed below) and
  /// the caller's only correct move is a fresh listing from the head.
  Future<gen.FilesListResponse> filesList({
    required String rootId,
    String? path,
    int? limit,
    String? cursor,
  }) async {
    final res = await guard(
      () => filesApi.filesList(
        gen.FilesListRequest(
          rootId: rootId,
          path: path,
          limit: limit,
          cursor: cursor,
        ),
      ),
    );
    return res!;
  }

  /// POST /api/v1/files/stat - one object's metadata (no content). A
  /// presented objectToken is revalidated against the fresh observation;
  /// drift answers 410 OBJECT_DRIFTED.
  Future<gen.FilesStatResponse> filesStat({
    required String rootId,
    String? path,
    String? objectToken,
  }) async {
    final res = await guard(
      () => filesApi.filesStat(
        gen.FilesStatRequest(
          rootId: rootId,
          path: path,
          objectToken: objectToken,
        ),
      ),
    );
    return res!;
  }

  /// POST /api/v1/files/read - the STREAMING download leg.
  ///
  /// Deliberately not the generated filesRead(): that helper funnels the
  /// body through Response.fromStream, i.e. whole-file memory - exactly
  /// what a NAS client must not do. This leg hands back the live
  /// StreamedResponse for the caller to pipe to disk.
  ///
  /// Refusals (>= 400) arrive as small JSON bodies; they are read here
  /// (capped), decoded once through the shared envelope decoder, and
  /// thrown as typed ApiError - with the 401 event seam fired, so this
  /// leg honours the same authz-epoch contract as every guard()ed call.
  Future<http.StreamedResponse> filesReadStream(
    gen.FilesReadRequest req,
  ) async {
    // Same URL shape the generated client builds ('basePath' + path).
    final uri = Uri.parse('${baseUrl.toString()}/api/v1/files/read');
    final request = http.Request('POST', uri)
      ..headers['Content-Type'] = 'application/json'
      ..body = jsonEncode(req.toJson());
    final res = await httpClient.send(request);
    if (res.statusCode >= 400) {
      final body = await readCapped(res.stream, maxRefusalBody);
      final err = decodeErrorEnvelope(status: res.statusCode, body: body);
      if (err.status == 401) events.raise(401);
      throw err;
    }
    return res;
  }

  static const int maxRefusalBody = 64 << 10;

  /* --------------------------------------------------------------------- */
  /* Files preview plane (naslo-sykx; contract:                              */
  /* internal/api/files_preview.go, naslo-d9x.8)                             */
  /* --------------------------------------------------------------------- */

  /// POST /api/v1/files/preview/capabilities - the static capability
  /// report (session-gated; names no object). The UI renders preview
  /// entries strictly from this answer - it never guesses a capability
  /// server-side. `limits` echoes the enforced budgets (预告; the server
  /// enforces regardless).
  Future<gen.FilesPreviewCapabilities> filesPreviewCapabilities() async {
    final res = await guard(() => filesApi.filesPreviewCapabilities());
    return res!;
  }

  /// POST /api/v1/files/preview - the STREAMING preview leg: image/video
  /// bytes (sniffed by content, never by name) or a bounded text sample
  /// (text/plain). Deliberately not the generated filesPreview(): that
  /// helper buffers the whole body. Refusals (>= 400) are small JSON
  /// envelopes; they are read here (capped), decoded once through the
  /// shared envelope decoder, and thrown as typed ApiError - with the 401
  /// event seam fired, so this leg honours the same authz-epoch contract
  /// as every guard()ed call.
  Future<http.StreamedResponse> filesPreviewStream(
    gen.FilesPreviewRequest req,
  ) async {
    final uri = Uri.parse('${baseUrl.toString()}/api/v1/files/preview');
    final request = http.Request('POST', uri)
      ..headers['Content-Type'] = 'application/json'
      ..body = jsonEncode(req.toJson());
    final res = await httpClient.send(request);
    if (res.statusCode >= 400) {
      final body = await readCapped(res.stream, maxRefusalBody);
      final err = decodeErrorEnvelope(status: res.statusCode, body: body);
      if (err.status == 401) events.raise(401);
      throw err;
    }
    return res;
  }

  /// POST /api/v1/files/thumbnail - the server-generated PNG thumbnail
  /// (png/jpeg/gif sources only; generation failures are the engine's
  /// typed refusals, never a fabricated placeholder). One bounded
  /// content-render GET shape (like [photosRenderBytes]).
  Future<Uint8List> filesThumbnailBytes(gen.FilesPreviewRequest req) =>
      _previewBytes('/api/v1/files/thumbnail', req);

  /// POST /api/v1/files/preview collected to bytes (image previews are
  /// already server-budgeted; the cap here only bounds a hostile peer,
  /// same posture as [_contentBytes]).
  Future<Uint8List> filesPreviewBytes(gen.FilesPreviewRequest req) =>
      _previewBytes('/api/v1/files/preview', req);

  Future<Uint8List> _previewBytes(String path, gen.FilesPreviewRequest req) async {
    final uri = Uri.parse('$baseUrl$path');
    final request = http.Request('POST', uri)
      ..headers['Content-Type'] = 'application/json'
      ..body = jsonEncode(req.toJson());
    final res = await httpClient.send(request);
    if (res.statusCode >= 400) {
      final body = await readCapped(res.stream, maxRefusalBody);
      final err = decodeErrorEnvelope(status: res.statusCode, body: body);
      if (err.status == 401) events.raise(401);
      throw err;
    }
    final builder = BytesBuilder(copy: false);
    await for (final chunk in res.stream) {
      builder.add(chunk);
      if (builder.length > maxRenderBytes) {
        throw ApiError.internal(
          status: res.statusCode,
          message: 'content render exceeds the ${maxRenderBytes >> 20} MiB cap',
        );
      }
    }
    return builder.takeBytes();
  }

  /* --------------------------------------------------------------------- */
  /* Files conditional update (naslo-sykx; contract:                         */
  /* internal/api/files_write.go UpdateFile / domain update_ops.go,          */
  /* naslo-98xy)                                                             */
  /* --------------------------------------------------------------------- */

  /// POST /api/v1/files/update - the ONE legal whole-content overwrite of
  /// an existing regular file, carrying a version precondition:
  /// [objectToken] (the stat/read observation the edited content was
  /// loaded under) must still hold, else typed 409
  /// RESOURCE_VERSION_CONFLICT and the server replaces NOTHING. The
  /// client never sends an unconditional update: a missing token would
  /// silently drop the concurrent-writer protection. Content is capped at
  /// 32 MiB decoded server-side - the client gates its own edit threshold
  /// far below that.
  Future<gen.FilesUpdateResult> filesUpdateContent({
    required String rootId,
    required String path,
    required String objectToken,
    required List<int> content,
  }) async {
    final res = await guard(
      () => filesApi.filesUpdate(
        gen.FilesUpdateRequest(
          rootId: rootId,
          path: path,
          objectToken: objectToken,
          content: base64Encode(content),
        ),
      ),
    );
    return res!;
  }


  /* --------------------------------------------------------------------- */
  /* Files write plane (naslo-tijz; contract: internal/api/files_write.go)  */
  /* --------------------------------------------------------------------- */

  /// POST /api/v1/files/mkdir - create one directory level (the parent
  /// must exist; an occupied target refuses ALREADY_EXISTS). Synchronous:
  /// 200 + the post-effect observation; OPERATION_UNCERTAIN (503) rides
  /// through verbatim when the effect landed but its durability proof
  /// failed - acceptance is never reported as completion.
  Future<gen.FilesWriteResult> filesMkdir({
    required String rootId,
    required String path,
  }) async {
    final res = await guard(
      () => filesApi.filesMkdir(gen.FilesMkdirRequest(rootId: rootId, path: path)),
    );
    return res!;
  }

  /// POST /api/v1/files/create - create an empty file (O_EXCL atomic
  /// semantics; an occupied target refuses ALREADY_EXISTS and its content
  /// is never truncated). Content arrives through the TUS upload face.
  Future<gen.FilesWriteResult> filesCreate({
    required String rootId,
    required String path,
  }) async {
    final res = await guard(
      () => filesApi.filesCreate(gen.FilesCreateRequest(rootId: rootId, path: path)),
    );
    return res!;
  }

  /// POST /api/v1/files/rename - same-root rename/relocate through the
  /// token handshake (never overwrites an occupied destination). The
  /// optional [objectToken] is the cache guard: a drifted token refuses
  /// OBJECT_DRIFTED before any effect.
  Future<gen.FilesWriteResult> filesRename({
    required String rootId,
    required String src,
    required String dst,
    String? objectToken,
  }) async {
    final res = await guard(
      () => filesApi.filesRename(
        gen.FilesRenameRequest(rootId: rootId, src: src, dst: dst, objectToken: objectToken),
      ),
    );
    return res!;
  }

  /// POST /api/v1/files/delete - single-object PERMANENT delete (the trash
  /// verb is a separate endpoint; the two semantics are never conflated).
  /// Synchronous: 200 + the post-effect observation.
  Future<gen.FilesWriteResult> filesDelete({
    required String rootId,
    required String path,
    String? objectToken,
  }) async {
    final res = await guard(
      () => filesApi.filesDelete(
        gen.FilesDeleteRequest(rootId: rootId, path: path, objectToken: objectToken),
      ),
    );
    return res!;
  }

  /// POST /api/v1/files/move - same root answers 200 (the synchronous
  /// rename handshake), cross root answers 202 (files.move Operation:
  /// copy+verify, then the conditional source delete). The caller reads
  /// the response body to tell them apart (a write result has `path`; an
  /// accepted operation has `kind`/`state`).
  Future<gen.FilesWriteResult> filesMove({
    required String rootId,
    required String src,
    required String dst,
    String? dstRootId,
  }) async {
    final res = await guard(
      () => filesApi.filesMove(
        gen.FilesMoveRequest(rootId: rootId, src: src, dst: dst, dstRootId: dstRootId),
      ),
    );
    return res!;
  }

  /// POST /api/v1/files/copy - always 202 (files.copy Operation: staged
  /// copy with digest verification and atomic publish; directory trees
  /// included).
  Future<gen.OperationView> filesCopy({
    required String rootId,
    required String src,
    required String dst,
    String? dstRootId,
  }) async {
    final res = await guard(
      () => filesApi.filesCopy(
        gen.FilesMoveRequest(rootId: rootId, src: src, dst: dst, dstRootId: dstRootId),
      ),
    );
    return res!;
  }

  /// POST /api/v1/files/batch - the multi-select surface (Idempotency-Key
  /// required). Every accepted item reports its own verdict; a partially
  /// failed batch is never a whole success. A files.delete batch is
  /// DANGEROUS and parks queued until [operationsConfirm].
  Future<gen.OperationView> filesBatch({
    required gen.FilesBatchRequestKindEnum kind,
    required String rootId,
    String? dstRootId,
    required List<gen.FilesBatchRequestItemsInner> items,
    required String idempotencyKey,
  }) async {
    final res = await guard(
      () => filesApi.filesBatch(
        idempotencyKey,
        gen.FilesBatchRequest(
          kind: kind,
          rootId: rootId,
          dstRootId: dstRootId,
          items: items,
        ),
      ),
    );
    return res!;
  }

  /* --------------------------------------------------------------------- */
  /* Task control (naslo-y6b1; contracts: internal/api/sync_control.go +   */
  /* internal/api/backup.go run verb)                                      */
  /* --------------------------------------------------------------------- */

  /// POST /api/v1/sync/jobs/{jobUid}/run - manual Run Now (admin role
  /// gate server-side; Idempotency-Key required). 202 + the accepted
  /// Operation row: the same engine the scheduler uses; a second in-flight
  /// run is the typed OPERATION_IN_PROGRESS. Acceptance is never
  /// completion — observe the operation row.
  Future<gen.SyncRunAccepted> syncRunJob({
    required String jobUid,
    required String idempotencyKey,
  }) async {
    final res = await guard(
      () => syncApi.syncRunJob(jobUid, idempotencyKey),
    );
    return res!;
  }

  /// POST /api/v1/sync/jobs/{jobUid}/pause - pause the task's SCHEDULE
  /// (admin): future automatic triggers stop, in-flight runs are not
  /// interrupted, manual runs stay available.
  Future<gen.SyncJobSummary> syncPauseJob(String jobUid) async {
    final res = await guard(() => syncApi.syncPauseJob(jobUid));
    return res!;
  }

  /// POST /api/v1/sync/jobs/{jobUid}/resume - reopen the scheduling gate
  /// only (admin).
  Future<gen.SyncJobSummary> syncResumeJob(String jobUid) async {
    final res = await guard(() => syncApi.syncResumeJob(jobUid));
    return res!;
  }

  /// GET /api/v1/sync/jobs/{jobUid}/runs?limit= - the task's recent run
  /// history (session-gated read).
  Future<gen.SyncListRuns200Response> syncListRuns(String jobUid, {int? limit}) async {
    final res = await guard(() => syncApi.syncListRuns(jobUid, limit: limit));
    return res!;
  }

  /// POST /api/v1/backup/tasks/{taskUid}/run - manual backup Run Now
  /// (admin role gate server-side; Idempotency-Key required). 202 + the
  /// accepted Operation row: the same Protection/Restic run chain the
  /// schedule uses.
  Future<gen.BackupOperationView> backupRunTask({
    required String taskUid,
    required String idempotencyKey,
  }) async {
    final res = await guard(() => backupApi.backupRunTask(taskUid, idempotencyKey));
    return res!;
  }

  /// POST /api/v1/operations/{uid}/confirm - confirm a DANGEROUS
  /// operation (the files.delete batch's parked-queued gate). The
  /// confirmation CAS and the dispatch land as one server-side change;
  /// idempotent replay answers the same row.
  Future<gen.OperationView> operationsConfirm(String uid) async {
    final res = await guard(() => operationsApi.operationsConfirm(uid));
    return res!;
  }

  /* --------------------------------------------------------------------- */
  /* Status overview + SSE leg (naslo-0t4.5.7; contract: status.go/events.go)*/
  /* --------------------------------------------------------------------- */

  /// GET /api/v1/status - the health snapshot behind the status home
  /// (CPU/mem/temps/UPS/notes; absent fields are facts, not zeros).
  Future<gen.StatusView> statusGet() async {
    final res = await guard(() => systemApi.statusGet());
    return res!;
  }

  /// GET /api/v1/events - the FOREGROUND SSE leg (SseClient consumes the
  /// stream). Deliberately not the generated statusEventsWithHttpInfo():
  /// that helper buffers the whole event-stream body. Refusals (>= 400)
  /// are small JSON envelopes; they are read here (capped), decoded once
  /// through the shared envelope decoder, and thrown as typed ApiError -
  /// with the 401 event seam fired, so this leg honours the same
  /// authz-epoch contract as every guard()ed call.
  Future<http.StreamedResponse> eventsConnect({String? lastEventId}) async {
    final uri = Uri.parse('${baseUrl.toString()}/api/v1/events');
    final request = http.Request('GET', uri)
      ..headers['Accept'] = 'text/event-stream';
    if (lastEventId != null && lastEventId.isNotEmpty) {
      request.headers['Last-Event-ID'] = lastEventId;
    }
    final res = await httpClient.send(request);
    if (res.statusCode >= 400) {
      final body = await readCapped(res.stream, maxRefusalBody);
      final err = decodeErrorEnvelope(status: res.statusCode, body: body);
      if (err.status == 401) events.raise(401);
      throw err;
    }
    return res;
  }

  /* --------------------------------------------------------------------- */
  /* In-app notifications (naslo-0t4.5.7; contract: internal/api/notify.go) */
  /* --------------------------------------------------------------------- */

  /// GET /api/v1/notifications - the FACT SOURCE for notification display
  /// (arrival order newest-first exactly as the server answers; the client
  /// never re-sorts). SSE events only trigger a re-read of THIS list.
  Future<gen.NotificationsListResponse> notificationsList({
    String? state,
    String? severity,
    int? limit,
    String? cursor,
  }) async {
    final res = await guard(
      () => notificationsApi.notificationsList(
        state: state,
        severity: severity,
        limit: limit,
        cursor: cursor,
      ),
    );
    return res!;
  }

  /// GET /api/v1/notifications/unread-count - the cheap badge read.
  Future<int> notificationsUnreadCount() async {
    final res = await guard(() => notificationsApi.notificationsUnreadCount());
    return res?.unread ?? 0;
  }

  /// POST /api/v1/notifications/{uid}/read - idempotent on the server
  /// (replay answers 204). The caller re-reads the list afterwards: the
  /// write is never trusted as the read state.
  Future<void> notificationMarkRead(String uid) =>
      guard(() => notificationsApi.notificationMarkRead(uid));

  /* --------------------------------------------------------------------- */
  /* Push device association (naslo-0t4.5.8; contract:                      */
  /* internal/api/push_devices.go)                                          */
  /* --------------------------------------------------------------------- */

  /// POST /api/v1/push-devices - register (or re-register) this install:
  /// the answer is 201 with the device projection. Same token again =
  /// OWNERSHIP TRANSFER server-side (one device, one association).
  Future<gen.PushDevice> pushDeviceRegister({
    required String token,
    required String label,
  }) async {
    final res = await guard(
      () => notificationsApi.pushDeviceRegister(
        gen.PushDeviceSpec(token: token, label: label),
      ),
    );
    return res!;
  }

  /// GET /api/v1/push-devices - THIS principal's registered devices,
  /// registration order as answered; an absent collection reads as [].
  Future<List<gen.PushDevice>> pushDevicesList() async {
    final res = await guard(() => notificationsApi.pushDevicesList());
    return res?.devices ?? const <gen.PushDevice>[];
  }

  /// DELETE /api/v1/push-devices/{id} - revoke the association (204).
  /// Unknown id and another principal's id are the same 404. The caller
  /// proves the revocation by re-reading the list (写后必观察).
  Future<void> pushDeviceDeregister(String id) =>
      guard(() => notificationsApi.pushDeviceDeregister(id));

  /* --------------------------------------------------------------------- */
  /* Task Center (naslo-0t4.5.7; contract: internal/api/operations.go)      */
  /* --------------------------------------------------------------------- */

  /// GET /api/v1/operations - long-task rows, newest-first as answered.
  Future<gen.OperationsListResponse> operationsList({
    String? kind,
    String? state,
    int? limit,
    String? cursor,
  }) async {
    final res = await guard(
      () => operationsApi.operationsList(
        kind: kind,
        state: state,
        limit: limit,
        cursor: cursor,
      ),
    );
    return res!;
  }

  /// GET /api/v1/operations/{uid} - one row's authoritative state.
  Future<gen.OperationView> operationGet(String uid) async {
    final res = await guard(() => operationsApi.operationsGet(uid));
    return res!;
  }

  /// POST /api/v1/operations/{uid}/cancel - the answer is the row AT
  /// RESPONSE TIME, verbatim: a running leg may still show running (the
  /// server says so; the terminal state arrives via re-read/poll, since
  /// this deployment's SSE stream delivers only the files topic).
  /// [idempotencyKey] is pinned by the caller per logical cancel (the
  /// generated method sets the header; a caller-pinned key wins over the
  /// transport's auto key).
  Future<gen.OperationView> operationCancel(
    String uid,
    String idempotencyKey,
  ) async {
    final res = await guard(
      () => operationsApi.operationsCancel(uid, idempotencyKey),
    );
    return res!;
  }

  /* --------------------------------------------------------------------- */
  /* Backup status + Sync list, READ-ONLY (naslo-0t4.5.7; T2 sync plane)    */
  /* --------------------------------------------------------------------- */

  /// GET /api/v1/backup/tasks - read-only backup status face. This client
  /// renders rows; it invents NO backup write verbs (those live in the
  /// Web flows).
  Future<gen.BackupTasksList200Response> backupTasksList() async {
    final res = await guard(() => backupApi.backupTasksList());
    return res!;
  }

  /// GET /api/v1/backup/tasks/{taskUid}/points - one task's restore
  /// points (capture order old→new; unknown task and zero points are the
  /// same honest empty answer). A READ face: restore itself stays behind
  /// the server's preview/submit confirmation flows.
  Future<gen.BackupPointsResponse> backupTaskPoints(String taskUid) async {
    final res = await guard(() => backupApi.backupPointsList(taskUid));
    return res!;
  }

  /// GET /api/v1/sync/jobs - the T2 read plane (paged, as answered).
  Future<gen.SyncJobsListResponse> syncJobsList({
    int? limit,
    String? cursor,
  }) async {
    final res = await guard(
      () => syncApi.syncJobsList(limit: limit, cursor: cursor),
    );
    return res!;
  }

  /// GET /api/v1/sync/jobs/{jobUid}/conflicts - one job's OPEN conflicts
  /// (the decision view: unknown job and zero conflicts are the same
  /// honest empty answer).
  Future<gen.SyncConflictsResponse> syncJobConflicts(String jobUid) async {
    final res = await guard(() => syncApi.syncConflictsList(jobUid));
    return res!;
  }

  /* --------------------------------------------------------------------- */
  /* Transfer plane (naslo-y9rm; tus v1 core + creation + termination)     */
  /* --------------------------------------------------------------------- */

  /// Creates a tus resource with the Naslo metadata contract. The adapter
  /// is first-party Dart over `package:http` 1.6.0 (pinned in
  /// pubspec.lock); it keeps cookie,
  /// CSRF, and 401 handling inside NasdHttpClient while preserving a streamed
  /// PATCH body and Naslo's explicit uncertainty result model.
  Future<TusUploadResource> tusCreate({
    required int totalSize,
    required String rootId,
    required String path,
    required String sha256,
  }) async {
    final metadata =
        <String, String>{'rootId': rootId, 'path': path, 'sha256': sha256}
            .entries
            .map(
              (entry) =>
                  '${entry.key} ${base64Encode(utf8.encode(entry.value))}',
            )
            .join(',');
    final request = http.Request('POST', _nasdPath('/api/v1/uploads/'))
      ..headers['Tus-Resumable'] = '1.0.0'
      ..headers['Upload-Length'] = '$totalSize'
      ..headers['Upload-Metadata'] = metadata;
    final response = await httpClient.send(request);
    if (response.statusCode != 201) {
      await _throwTusRefusal(response);
    }
    // Drain a successful response body (normally empty) without buffering an
    // unbounded server response.
    await readCapped(response.stream, maxRefusalBody);
    final uid = _uidFromLocation(response.headers['location']);
    if (uid == null) {
      throw TusUploadError(
        status: 201,
        code: 'TUS_PROTOCOL_ERROR',
        message:
            'upload: tus creation response did not include a usable Location',
        body: '',
      );
    }
    return TusUploadResource(uid: uid, totalSize: totalSize);
  }

  /// HEAD is the only resume authority. tusd's Upload-Offset is the durable
  /// frontier; the client never trusts a locally persisted byte count.
  Future<TusUploadOffset> tusHead(String uid) async {
    final request = http.Request('HEAD', _tusResourcePath(uid))
      ..headers['Tus-Resumable'] = '1.0.0';
    final response = await httpClient.send(request);
    if (response.statusCode != 200) await _throwTusRefusal(response);
    await readCapped(response.stream, maxRefusalBody);
    final offset = int.tryParse(response.headers['upload-offset'] ?? '');
    final total = int.tryParse(response.headers['upload-length'] ?? '');
    if (offset == null ||
        total == null ||
        offset < 0 ||
        total < 0 ||
        offset > total) {
      throw TusUploadError(
        status: response.statusCode,
        code: 'TUS_PROTOCOL_ERROR',
        message:
            'upload: tus HEAD returned an invalid Upload-Offset or Upload-Length',
        body: '',
      );
    }
    return TusUploadOffset(offset: offset, totalSize: total);
  }

  /// PATCH streams exactly the requested file range. The returned offset is
  /// the server's Upload-Offset acknowledgement, never client arithmetic.
  Future<int> tusPatch({
    required String uid,
    required File file,
    required int offset,
    required int length,
  }) async {
    final request = http.StreamedRequest('PATCH', _tusResourcePath(uid))
      ..contentLength = length
      ..headers['Tus-Resumable'] = '1.0.0'
      ..headers['Upload-Offset'] = '$offset'
      ..headers['Content-Type'] = 'application/offset+octet-stream';
    final responseFuture = httpClient.send(request);
    try {
      await request.sink.addStream(file.openRead(offset, offset + length));
      await request.sink.close();
    } on Object {
      try {
        await request.sink.close();
      } on Object {
        // The original stream failure is the useful evidence.
      }
      rethrow;
    }
    final response = await responseFuture;
    if (response.statusCode != 204) await _throwTusRefusal(response);
    await readCapped(response.stream, maxRefusalBody);
    final confirmed = int.tryParse(response.headers['upload-offset'] ?? '');
    if (confirmed == null || confirmed < 0) {
      throw TusUploadError(
        status: response.statusCode,
        code: 'TUS_PROTOCOL_ERROR',
        message: 'upload: tus PATCH did not return a valid Upload-Offset',
        body: '',
      );
    }
    return confirmed;
  }

  /// DELETE is tus termination: abort the session, release its reservation,
  /// and remove staging. A server refusal is kept typed and verbatim.
  Future<void> tusTerminate(String uid) async {
    final request = http.Request('DELETE', _tusResourcePath(uid))
      ..headers['Tus-Resumable'] = '1.0.0';
    final response = await httpClient.send(request);
    if (response.statusCode != 204) await _throwTusRefusal(response);
    await readCapped(response.stream, maxRefusalBody);
  }

  /// POST /api/v1/uploads/{uid}/adjudicate is the explicit user decision
  /// channel retained by the parent tus contract. It is never called as an
  /// automatic state probe or retry.
  Future<gen.UploadSessionView> uploadAdjudicate(
    String uid,
    String decision,
  ) async {
    final res = await guard(
      () => _uploadsApi.uploadAdjudicate(
        uid,
        gen.UploadAdjudicateRequest(decision: decision),
      ),
    );
    return res!;
  }

  Uri _nasdPath(String path) {
    final base = baseUrl.toString().replaceFirst(RegExp(r'/$'), '');
    return Uri.parse('$base$path');
  }

  Uri _tusResourcePath(String uid) =>
      _nasdPath('/api/v1/uploads/${Uri.encodeComponent(uid)}');

  String? _uidFromLocation(String? location) {
    if (location == null || location.isEmpty) return null;
    final uri = baseUrl.resolve(location);
    final segments = uri.pathSegments;
    if (segments.length < 4 ||
        segments[segments.length - 4] != 'api' ||
        segments[segments.length - 3] != 'v1' ||
        segments[segments.length - 2] != 'uploads') {
      return null;
    }
    final uid = segments.last;
    return uid.isEmpty ? null : uid;
  }

  Future<Never> _throwTusRefusal(http.StreamedResponse response) async {
    final body = await readCapped(response.stream, maxRefusalBody);
    if (response.statusCode == 401) events.raise(401);
    if (body.trimLeft().startsWith('{')) {
      throw decodeErrorEnvelope(status: response.statusCode, body: body);
    }
    final match = RegExp(
      r'^([A-Z][A-Z0-9_]*):[ \t]*(.*)$',
      dotAll: true,
    ).firstMatch(body.trimRight());
    final locationUid = _uidFromLocation(response.headers['location']);
    throw TusUploadError(
      status: response.statusCode,
      code:
          match?.group(1) ??
          (response.statusCode == 404
              ? 'NOT_FOUND'
              : 'HTTP_${response.statusCode}'),
      message:
          match?.group(2) ??
          (body.isEmpty ? 'HTTP ${response.statusCode}' : body),
      body: body,
      locationUid: locationUid,
    );
  }

  /* --------------------------------------------------------------------- */
  /* Module capability facts (naslo-l52m ②; contract:                       */
  /* internal/api/capabilities.go)                                          */
  /* --------------------------------------------------------------------- */

  /// GET /api/v1/capabilities - the deployment's module list, one row per
  /// module with the four axes {installed, enabled, available, permitted}
  /// (capabilities.go: 呈现面不是安全边界 - the admin gates stay on their
  /// owning faces, this list never grants anything).
  ///
  /// This is the ONLY honest source for "is the official photos/media
  /// integration here": `available` is the registered-upstream-instance
  /// probe the assembly injects, so the client states the deployment's own
  /// fact instead of guessing an install state from a refusal's wording.
  Future<gen.CapabilityView> capabilities() async {
    final res = await guard(() => systemApi.capabilitiesGet());
    return res!;
  }

  /* --------------------------------------------------------------------- */
  /* Photos library plane (Phase 4, naslo-3wkv; contract:                    */
  /* internal/api/photos.go; contentd mounts /api/photos outside /api/v1     */
  /* with the session gate + CSRF middleware - wiring.go openRoutes).        */
  /*                                                                        */
  /* Read-first: the browse loop is timeline buckets -> one bucket's asset   */
  /* refs -> asset detail + thumbnail/preview bytes. No destructive or       */
  /* management verbs here (trash/albums/libraries admin stay Web flows) -   */
  /* the same posture the backup read-only face already takes.               */
  /* --------------------------------------------------------------------- */

  /// GET /api/photos/timeline/buckets - the month-bucket overview (each
  /// row carries the bucket key, its count and the asset id refs). The
  /// filter words ride only when set (albumId = an album's buckets).
  Future<gen.PhotosTimelineBuckets200Response> photosTimelineBuckets({
    String? albumId,
    String? personId,
    String? favorite,
    String? trashed,
    String? archived,
    String? order,
  }) async {
    final res = await guard(() => photosApi.photosTimelineBuckets(
          albumId: albumId,
          personId: personId,
          favorite: favorite,
          trashed: trashed,
          archived: archived,
          order: order,
        ));
    return res!;
  }

  /// GET /api/photos/timeline/bucket?timeBucket=... - one bucket's assets
  /// (the server's order verbatim; the client never re-sorts).
  /// GET /api/photos/timeline/bucket?timeBucket=... - one bucket's asset
  /// refs. The optional filter words ride only when set (the album face
  /// lists an album's assets through this same route with albumId; the
  /// server's word table is the vocabulary - nothing is guessed).
  Future<gen.PhotosTimelineBucketView> photosTimelineBucket(
    String timeBucket, {
    String? albumId,
    String? personId,
    String? favorite,
    String? trashed,
    String? archived,
    String? order,
  }) async {
    final res = await guard(() => photosApi.photosTimelineBucket(
          timeBucket,
          albumId: albumId,
          personId: personId,
          favorite: favorite,
          trashed: trashed,
          archived: archived,
          order: order,
        ));
    return res!;
  }

  /// GET /api/photos/assets/{id} - one asset's metadata (no content).
  Future<gen.PhotosAssetView> photosAsset(String id) async {
    final res = await guard(() => photosApi.photosAssetGet(id));
    return res!;
  }

  /// PUT /api/photos/assets/{id} - the single-asset write (§6.13
  /// favorite/archive/description). The 200 answer is the UPDATED asset
  /// (write-after-observe: the caller renders the server's answer, never
  /// the request).
  Future<gen.PhotosAssetView> photosAssetUpdate(
    String id,
    gen.PhotosAssetUpdate update,
  ) async {
    final res = await guard(() => photosApi.photosAssetUpdate(id, update));
    return res!;
  }

  /// DELETE /api/photos/assets - trash (never a permanent delete; the
  /// trash/restore/empty verbs are separate faces). 204 = the server
  /// accepted the trash request.
  Future<void> photosAssetsTrash(List<String> ids) =>
      guard(() => photosApi.photosAssetsTrash(
          gen.PhotosAssetsTrashRequest(ids: ids)));

  /// GET /api/photos/assets/{id}/original | /video - the asset's CONTENT
  /// stream (Range-passthrough; never buffered whole). [video] picks the
  /// video leg (the asset's type is the server's fact, this is the byte
  /// leg the caller needs).
  Future<http.StreamedResponse> photosAssetContent(
    String id, {
    required bool video,
  }) async {
    final uri = _nasdPath(
      '/api/photos/assets/${Uri.encodeComponent(id)}/${video ? 'video' : 'original'}',
    );
    final request = http.Request('GET', uri);
    final res = await httpClient.send(request);
    if (res.statusCode >= 400) {
      final body = await readCapped(res.stream, maxRefusalBody);
      final err = decodeErrorEnvelope(status: res.statusCode, body: body);
      if (err.status == 401) events.raise(401);
      throw err;
    }
    return res;
  }

  /// GET /api/photos/albums - the visible albums (server order verbatim).
  Future<List<gen.PhotosAlbumView>> photosAlbums() async {
    final res = await guard(() => photosApi.photosAlbumsList());
    return res?.albums ?? const <gen.PhotosAlbumView>[];
  }

  /// GET /api/photos/assets/{id}/thumbnail?size=thumbnail|preview - the
  /// render bytes (server word list: thumbnail|preview, empty =
  /// thumbnail). Deliberately a hand-built bytes leg (like
  /// [filesReadStream] for files): small bounded reads, the shared
  /// envelope decoder, and the 401 event seam - one shape for every
  /// content-render GET. Refusals arrive typed; transport failures
  /// rethrow untouched.
  Future<Uint8List> photosRenderBytes(String id, {String? size}) async {
    final q = size == null || size.isEmpty ? '' : '?size=$size';
    final uri = _nasdPath(
      '/api/photos/assets/${Uri.encodeComponent(id)}/thumbnail$q',
    );
    return _contentBytes(uri, maxBytes: maxRenderBytes);
  }

  /// GET `[posterUrl]` - a media poster/backdrop the SERVER named (a
  /// /api/media/resources/{ticket}?... route, gateway.go prefix). Fetched
  /// verbatim against [baseUrl]; the bytes are capped like every render
  /// leg.
  Future<Uint8List> mediaImageBytes(String posterUrl) =>
      _contentBytes(baseUrl.resolve(posterUrl), maxBytes: maxRenderBytes);

  static const int maxRenderBytes = 32 << 20;

  /* --------------------------------------------------------------------- */
  /* Media library plane (Phase 4, naslo-3wkv; contract:                     */
  /* internal/api/media.go; contentd mounts /api/media like /api/photos).    */
  /*                                                                        */
  /* Browse loop: home (resume/latest) -> libraries -> items (library root   */
  /* = parentId=libraryUid + recursive, folder = parentId=item id; the web   */
  /* mediaApp's exact convention) -> item detail -> series/seasons/episodes  */
  /* -> playback prepare. Playback REPORTS ride the player binding (they     */
  /* describe actual rendering, never an intent).                            */
  /* --------------------------------------------------------------------- */

  /// GET /api/media/home - the aggregated landing view.
  Future<gen.MediaHomeView> mediaHome() async {
    final res = await guard(() => mediaApi.mediaHome());
    return res!;
  }

  /// GET /api/media/libraries - the visible libraries.
  Future<List<gen.MediaLibraryView>> mediaLibraries() async {
    final res = await guard(() => mediaApi.mediaLibrariesList());
    return res?.libraries ?? const <gen.MediaLibraryView>[];
  }

  /// GET /api/media/items - one browse page ([parentId] = libraryUid for a
  /// library root, an item id for folder children).
  Future<gen.MediaItemsPage> mediaItems({
    String? parentId,
    bool recursive = false,
    String? types,
    int? startIndex,
    int? limit,
  }) async {
    final res = await guard(
      () => mediaApi.mediaItems(
        parentId: parentId,
        recursive: recursive ? 'true' : null,
        types: types,
        startIndex: startIndex,
        limit: limit,
      ),
    );
    return res!;
  }

  /// GET /api/media/items/{id} - one item's facts (posterUrl is a ticket
  /// route path the server named).
  Future<gen.MediaItemView> mediaItem(String id) async {
    final res = await guard(() => mediaApi.mediaItemGet(id));
    return res!;
  }

  /// GET /api/media/items/{id}/seasons - a series' seasons.
  Future<gen.MediaItemsPage> mediaSeasons(String seriesId) async {
    final res = await guard(() => mediaApi.mediaSeasons(seriesId));
    return res!;
  }

  /// GET /api/media/items/{id}/episodes?seasonId=... - one season's
  /// episodes.
  Future<gen.MediaItemsPage> mediaEpisodes(
    String seriesId, {
    required String seasonId,
  }) async {
    final res = await guard(
      () => mediaApi.mediaEpisodes(seriesId, seasonId: seasonId),
    );
    return res!;
  }

  /// POST /api/media/playback/{id}/prepare - the playback decision: the
  /// answer carries the playSessionId and the ticketed resourceUrl. A
  /// preparation fact ONLY - no playback is reported until a player
  /// binding actually renders.
  Future<gen.MediaPlaybackPlan> mediaPlaybackPrepare(
    String id,
    gen.MediaPlaybackRequest request,
  ) async {
    final res = await guard(() => mediaApi.mediaPlaybackPrepare(id, request));
    return res!;
  }

  /// POST /api/media/playback/{id}/start - the player STARTED rendering.
  Future<void> mediaPlaybackStart(String id, gen.MediaPlaybackReport r) =>
      guard(() => mediaApi.mediaPlaybackStart(id, r));

  /// POST /api/media/playback/{id}/progress - periodic progress.
  Future<void> mediaPlaybackProgress(String id, gen.MediaPlaybackReport r) =>
      guard(() => mediaApi.mediaPlaybackProgress(id, r));

  /// POST /api/media/playback/{id}/stop - rendering ended.
  Future<void> mediaPlaybackStop(String id, gen.MediaPlaybackReport r) =>
      guard(() => mediaApi.mediaPlaybackStop(id, r));

  /// GET `[resourceUrl]` - the STREAMING media resource leg. The plan's
  /// resourceUrl is a server-issued ticket route; it is handed over
  /// VERBATIM and resolved against [baseUrl]. Streaming, not buffered:
  /// a movie must not pass through memory whole (the filesReadStream
  /// posture). Refusals before the first byte arrive as typed ApiError.
  Future<http.StreamedResponse> mediaResourceStream(String resourceUrl) async {
    final uri = baseUrl.resolve(resourceUrl);
    final request = http.Request('GET', uri);
    final res = await httpClient.send(request);
    if (res.statusCode >= 400) {
      final body = await readCapped(res.stream, maxRefusalBody);
      final err = decodeErrorEnvelope(status: res.statusCode, body: body);
      if (err.status == 401) events.raise(401);
      throw err;
    }
    return res;
  }

  /// The Cookie header a NATIVE renderer (the media player kernel) must
  /// send on the ticketed resource route: /api/media/resources/{ticket}
  /// re-validates the session on every request (media.go §5.8), and the
  /// kernel speaks its own HTTP stack - the jar's session material rides
  /// this header and nothing else. Null when the jar holds no cookie for
  /// [uri] (the kernel then answers 401, which is the honest fact).
  String? resourceCookieHeader(Uri uri) {
    final cookies = jar.cookiesFor(uri);
    if (cookies.isEmpty) return null;
    return cookies.map((c) => '${c.name}=${c.value}').join('; ');
  }

  /// One bounded content-render GET (thumbnails, previews, posters):
  /// cookies ride the shared transport, refusals decode through the
  /// shared envelope, and the body is capped so a hostile peer cannot
  /// balloon memory.
  Future<Uint8List> _contentBytes(Uri uri, {required int maxBytes}) async {
    final request = http.Request('GET', uri);
    final res = await httpClient.send(request);
    if (res.statusCode >= 400) {
      final body = await readCapped(res.stream, maxRefusalBody);
      final err = decodeErrorEnvelope(status: res.statusCode, body: body);
      if (err.status == 401) events.raise(401);
      throw err;
    }
    final builder = BytesBuilder(copy: false);
    await for (final chunk in res.stream) {
      builder.add(chunk);
      if (builder.length > maxBytes) {
        throw ApiError.internal(
          status: res.statusCode,
          message: 'content render exceeds the ${maxBytes >> 20} MiB cap',
        );
      }
    }
    return builder.takeBytes();
  }

  /// Reads up to [cap] bytes of a refusal body and closes the stream (a
  /// refusal envelope is small; the cap only bounds a hostile peer).
  /// Decoded with allowMalformed: a non-UTF8 refusal body collapses into
  /// the stable INTERNAL envelope shape downstream, never throws.
  static Future<String> readCapped(http.ByteStream stream, int cap) async {
    final builder = BytesBuilder(copy: false);
    await for (final chunk in stream) {
      builder.add(chunk);
      if (builder.length >= cap) break;
    }
    return const Utf8Decoder(allowMalformed: true).convert(builder.takeBytes());
  }

  void close() => _api.client.close();
}
