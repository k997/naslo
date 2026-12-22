/*
 * The single HTTP boundary of the naslo mobile client (naslo-awk seam ②;
 * the handwritten twin of web/src/api/client.ts's boundary, mirrored
 * shape-for-shape so both clients pin the same wire contract):
 *
 *  1. CSRF double-submit: the readable `naslo_csrf` cookie is echoed
 *     verbatim in `X-CSRF-Token` on every unsafe method (POST/PUT/PATCH/
 *     DELETE) whenever the cookie is present - never on GET/HEAD
 *     (internal/api/csrf.go gate; docs/lessons/identity-security.md §4).
 *  2. Idempotency-Key: every unsafe call carries one key (fresh UUIDv4
 *     unless the caller pinned one) - same convention as client.ts.
 *  3. Session cookie lifecycle: Set-Cookie capture into the per-instance
 *     jar, Cookie header send (cookie_jar.dart).
 *  4. Wire names live here and only here (see [NasdWire]); the error
 *     envelope decoding and the 401 event seam live in api_error.dart /
 *     unauthorized_events.dart so the boundary stays one file per concern.
 *
 * dart:io-based on purpose: it exposes Set-Cookie as structured
 * cookies (package:http's header map folds them lossy), and both the
 * app and the host-side tests run on the VM.
 */
import 'dart:io';
import 'dart:async';
import 'dart:math';

import 'package:http/http.dart' as http;

import 'cookie_jar.dart';

/// Wire-level constants, mirrored from web/src/api/client.ts and the Go
/// backend (single source: internal/api setup.go/csrf.go/auth.go).
abstract final class NasdWire {
  /// HttpOnly session cookie (Path=/api, Secure, SameSite=Strict).
  static const sessionCookieName = 'naslo_session';
  /// Readable CSRF companion cookie (Path=/) - the double-submit half.
  static const csrfCookieName = 'naslo_csrf';
  /// Header that echoes the CSRF cookie on unsafe methods.
  static const csrfHeaderName = 'X-CSRF-Token';
  /// Idempotency key header (one key per logical mutation).
  static const idempotencyHeaderName = 'Idempotency-Key';

  /// Methods the CSRF gate treats as unsafe (csrf.go; GET/HEAD safe).
  static bool isUnsafe(String method) =>
      switch (method.toUpperCase()) {
        'POST' || 'PUT' || 'PATCH' || 'DELETE' => true,
        _ => false,
      };

  /// The exact second-factor refusal message for TOTP-enabled accounts
  /// (internal/api/auth.go:311 - fixed envelope, no details, factor
  /// distinction only visible after the password proved). The login UI
  /// matches THIS string, verbatim, and nothing else.
  static const secondFactorRequiredMessage = 'login: second factor required';
}

/// A fresh opaque UUIDv4 (Idempotency-Key default; Random.secure).
String uuidV4() {
  final rng = Random.secure();
  final b = List<int>.generate(16, (_) => rng.nextInt(256));
  b[6] = (b[6] & 0x0f) | 0x40; // version 4
  b[8] = (b[8] & 0x3f) | 0x80; // RFC 4122 variant
  String hex(int i) => b[i].toRadixString(16).padLeft(2, '0');
  return '${hex(0)}${hex(1)}${hex(2)}${hex(3)}-${hex(4)}${hex(5)}-'
      '${hex(6)}${hex(7)}-${hex(8)}${hex(9)}-${hex(10)}${hex(11)}${hex(12)}'
      '${hex(13)}${hex(14)}${hex(15)}';
}

/// http.BaseClient that speaks the nasd cookie/CSRF/idempotency contract.
///
/// One client (with one jar) per NAS instance; the jar IS the isolation
/// boundary (§11.2). Transport failures surface as http.ClientException
/// with the cause attached - callers never get a fake error envelope for
/// "no envelope at all".
class NasdHttpClient extends http.BaseClient {
  NasdHttpClient({
    required this.jar,
    this.idempotencyKeyFor,
    HttpClient? inner,
  })  : _inner = inner ??
            (HttpClient()..autoUncompress = true);

  final CookieJar jar;

  /// Optional pin: supplies the Idempotency-Key for unsafe calls (replay
  /// legs); default is a fresh UUIDv4 per mutation.
  final String Function()? idempotencyKeyFor;

  final HttpClient _inner;

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    final uri = request.url;

    // (3) Cookie header from the jar, host/path/secure scoped.
    final cookies = jar.cookiesFor(uri);
    final existing = request.headers['Cookie'];
    final cookieHeader = [
      if (existing != null && existing.isNotEmpty) existing,
      ...cookies.map((c) => '${c.name}=${c.value}'),
    ].join('; ');
    if (cookieHeader.isNotEmpty) request.headers['Cookie'] = cookieHeader;

    // (1)(2) CSRF echo + Idempotency-Key on unsafe methods only.
    // package:http normalises header keys to lowercase; the gate here is
    // case-INSENSITIVE so a caller-pinned header wins over the echo and
    // is never duplicated under a second casing.
    bool has(String name) => request.headers.keys
        .any((k) => k.toLowerCase() == name.toLowerCase());
    if (NasdWire.isUnsafe(request.method)) {
      final csrf = jar.valueFor(uri, NasdWire.csrfCookieName);
      if (csrf != null && csrf.isNotEmpty && !has(NasdWire.csrfHeaderName)) {
        request.headers[NasdWire.csrfHeaderName] = csrf;
      }
      if (!has(NasdWire.idempotencyHeaderName)) {
        request.headers[NasdWire.idempotencyHeaderName] =
            idempotencyKeyFor?.call() ?? uuidV4();
      }
    }

    final ioReq = await _inner.openUrl(request.method, uri);
    request.headers.forEach(ioReq.headers.set);
    ioReq.followRedirects = request.followRedirects;
    ioReq.maxRedirects = request.maxRedirects;

    // Honour the generated client's abortTrigger (package:http Abortable):
    // the generated code never completes it except on abort.
    if (request is http.Abortable) {
      final trigger = request.abortTrigger;
      if (trigger != null) {
        unawaited(trigger.then((_) => ioReq.abort()).catchError((_) {}));
      }
    }

    final bodyStream = request.finalize();
    try {
      if (request.contentLength != 0) {
        await ioReq.addStream(bodyStream);
      } else {
        await ioReq.flush();
      }
      final ioRes = await ioReq.close();

      // (3) Capture Set-Cookie into the jar (logout's Max-Age=0 removes).
      // RAW header lines on purpose - see StoredCookie.parse.
      jar.capture(
          ioRes.headers[HttpHeaders.setCookieHeader] ?? const <String>[], uri);

      final headers = <String, String>{};
      ioRes.headers.forEach((k, v) => headers[k] = v.join(', '));
      return http.StreamedResponse(
        ioRes,
        ioRes.statusCode,
        contentLength:
            ioRes.contentLength >= 0 ? ioRes.contentLength : null,
        headers: headers,
        isRedirect: ioRes.isRedirect,
        reasonPhrase: ioRes.reasonPhrase,
      );
    } on Object {
      ioReq.abort();
      rethrow;
    }
  }

  @override
  void close() => _inner.close(force: true);
}
