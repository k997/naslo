/*
 * Per-instance session cookie jar (naslo-awk seam ②: session cookie
 * lifecycle). The handwritten twin of the browser behaviour web/
 * src/api/client.ts relies on: nasd issues the HttpOnly session cookie
 * `naslo_session` (Path=/api) plus the readable CSRF companion
 * `naslo_csrf` (Path=/) at login/bootstrap (internal/api/setup.go,
 * internal/api/auth.go); logout expires both (Max-Age=0).
 *
 * A non-browser client owns its own jar, so the wire facts are pinned
 * here:
 *   - cookies are captured from every response's Set-Cookie and stored
 *     host-scoped (one jar per NAS instance - isolation is the jar
 *     boundary, §11.2 multi-NAS);
 *   - Max-Age<=0 / past Expires / EMPTY VALUE deletes the cookie (the
 *     real logout answers with empty-value Set-Cookies - the jar must
 *     leave an empty jar, tested);
 *   - RFC 6265 path-match governs sending (the Path=/api session cookie
 *     is NOT sent to /healthz, tested);
 *   - Secure cookies are sent over https or loopback http only. nasd is
 *     plain loopback HTTP today (architecture.md §12); browsers grant
 *     http://localhost a secure context, and this jar mirrors exactly
 *     that exemption - nothing broader.
 *
 * Pure Dart (dart:io only): the same jar runs in the app and in
 * `flutter test` / the real-nasd e2e.
 */
import 'dart:io' show HttpDate;

/// One stored cookie with the attributes the jar needs to honour scoping
/// and expiry (a straight projection of dart:io's parsed Set-Cookie).
class StoredCookie {
  StoredCookie({
    required this.name,
    required this.value,
    required this.path,
    required this.secure,
    required this.httpOnly,
    this.domain,
    this.expiresAt,
  });

  /// RFC 6265 5.2 parse of ONE raw Set-Cookie header line. Own parse on
  /// purpose: dart:io's response.cookies folds multiple Set-Cookie headers
  /// and its parser chokes on the comma after `Max-Age=0,` (observed
  /// against the REAL nasd binary - maxAge came back null, so logout's
  /// expiry was invisible). The raw header list is authoritative.
  factory StoredCookie.parse(String raw) {
    final parts = raw.split(';');
    final nv = parts.first;
    final eq = nv.indexOf('=');
    final name = (eq <= 0 ? nv : nv.substring(0, eq)).trim();
    final value = eq <= 0 ? '' : nv.substring(eq + 1).trim();

    String? path;
    String? domain;
    bool secure = false;
    bool httpOnly = false;
    DateTime? expiresAt;
    for (final attr in parts.skip(1)) {
      final a = attr.trim();
      final aEq = a.indexOf('=');
      final key = (aEq <= 0 ? a : a.substring(0, aEq)).toLowerCase();
      final val = aEq <= 0 ? '' : a.substring(aEq + 1).trim();
      switch (key) {
        case 'path':
          path = val.isEmpty ? '/' : val;
        case 'domain':
          domain = val.isEmpty ? null : val.replaceFirst(RegExp('^\\.'), '');
        case 'max-age':
          final n = int.tryParse(val);
          if (n != null) {
            expiresAt = n <= 0
                ? DateTime.utc(0) // already expired (logout: Max-Age=0)
                : DateTime.now().toUtc().add(Duration(seconds: n));
          }
        case 'expires':
          try {
            final parsed = HttpDate.parse(val);
            expiresAt ??= parsed; // RFC 6265 5.3: Max-Age wins
          } on FormatException {
            // Unparseable date: ignore the attribute (5.2.1 honest skip).
          }
        case 'secure':
          secure = true;
        case 'httponly':
          httpOnly = true;
      }
    }
    return StoredCookie(
      name: name,
      value: value,
      path: path ?? '/',
      secure: secure,
      httpOnly: httpOnly,
      domain: (domain == null || domain.isEmpty) ? null : domain,
      expiresAt: expiresAt,
    );
  }

  final String name;
  final String value;
  final String path;
  final bool secure;
  final bool httpOnly;
  final String? domain;

  /// Null = session cookie (lives until the jar dies). An expiry in the
  /// past deletes the cookie (RFC 6265 4.1.2).
  final DateTime? expiresAt;

  Map<String, Object?> toJson() => <String, Object?>{
        'name': name,
        'value': value,
        'path': path,
        'secure': secure,
        'httpOnly': httpOnly,
        if (domain != null) 'domain': domain,
        if (expiresAt != null) 'expiresAt': expiresAt!.toIso8601String(),
      };

  factory StoredCookie.fromJson(Map<String, Object?> j) => StoredCookie(
        name: j['name']! as String,
        value: j['value']! as String,
        path: j['path']! as String,
        secure: j['secure']! as bool,
        httpOnly: j['httpOnly']! as bool,
        domain: j['domain'] as String?,
        expiresAt: j['expiresAt'] == null
            ? null
            : DateTime.parse(j['expiresAt']! as String),
      );

  bool get isExpired =>
      expiresAt != null && !expiresAt!.isAfter(DateTime.now().toUtc());
}

/// True when [requestPath] matches the cookie's [cookiePath] (RFC 6265
/// 5.1.4 path-match). Pure function, unit-pinned.
bool cookiePathMatches(String requestPath, String cookiePath) {
  if (requestPath.isEmpty) requestPath = '/';
  if (requestPath == cookiePath) return true;
  if (requestPath.startsWith(cookiePath)) {
    if (cookiePath.endsWith('/')) return true;
    if (requestPath.length > cookiePath.length &&
        requestPath.codeUnitAt(cookiePath.length) == 0x2f /* / */) {
      return true;
    }
  }
  return false;
}

/// True when a Secure cookie may travel to [uri]: https anywhere, or
/// plain HTTP on the loopback (browser secure-context exemption that
/// nasd's 明文 loopback-only 监听 depends on). Pure function, pinned.
bool secureCookieSendable(Uri uri) {
  if (uri.scheme == 'https') return true;
  final host = uri.host.toLowerCase();
  if (host == 'localhost') return true;
  if (host == '::1' || host == '[::1]') return true;
  if (host.startsWith('127.')) return true;
  return false;
}

/// The jar. One instance per NAS: two jars never see each other's
/// cookies (that IS the per-instance session isolation of §11.2).
class CookieJar {
  final Map<String, StoredCookie> _byName = <String, StoredCookie>{};

  /// Host this jar is bound to (first capture wins); cookies are never
  /// sent to a different host.
  String? _host;

  /// Capture RAW Set-Cookie header lines from a response. Deletes on
  /// expiry (past Expires / Max-Age<=0) AND on the EMPTY-VALUE signal:
  /// the real nasd logout (internal/api/logout.go clearSessionCookies)
  /// re-sends both cookies with EMPTY values and NO Max-Age attribute
  /// (Go's MaxAge: 0 means "omit the attribute") - the empty value is
  /// the deletion signal, pinned against the real binary.
  void capture(Iterable<String> rawSetCookies, Uri responseUri) {
    _host ??= responseUri.host.toLowerCase();
    for (final raw in rawSetCookies) {
      final stored = StoredCookie.parse(raw);
      if (stored.name.isEmpty) continue;
      if (stored.isExpired || stored.value.isEmpty) {
        _byName.remove(stored.name);
        continue;
      }
      _byName[stored.name] = stored;
    }
    _sweep();
  }

  void _sweep() {
    _byName.removeWhere((_, c) => c.isExpired);
  }

  /// The cookies to send to [uri], path/secure/host scoped, in storage
  /// order (nasd does not care about order; determinism aids tests).
  List<StoredCookie> cookiesFor(Uri uri) {
    if (_host != null && uri.host.toLowerCase() != _host) return const [];
    final sendSecure = secureCookieSendable(uri);
    return _byName.values
        .where((c) => !c.isExpired)
        .where((c) => !c.secure || sendSecure)
        .where((c) => cookiePathMatches(uri.path.isEmpty ? '/' : uri.path, c.path))
        .toList(growable: false);
  }

  /// The value of one cookie for [uri], or null (the CSRF echo reads the
  /// `naslo_csrf` companion this way).
  String? valueFor(Uri uri, String name) {
    for (final c in cookiesFor(uri)) {
      if (c.name == name) return c.value;
    }
    return null;
  }

  bool contains(String name) =>
      _byName.containsKey(name) && !_byName[name]!.isExpired;

  bool get isEmpty {
    _sweep();
    return _byName.isEmpty;
  }

  int get length => _byName.length;

  /// Snapshot for the secure-store vault (credentials live ONLY in the
  /// system keychain/keystore - never in plain storage).
  List<StoredCookie> snapshot() {
    _sweep();
    return _byName.values.toList(growable: false);
  }

  /// Restore a vault snapshot (app restart rehydration). Replaces the
  /// jar's contents wholesale. [boundTo] re-establishes the host binding
  /// the snapshot was taken under - without it a restored jar would
  /// accept ANY host (isolation is the jar boundary).
  void restore(Iterable<StoredCookie> cookies, {Uri? boundTo}) {
    _host ??= boundTo?.host.toLowerCase();
    _byName
      ..clear()
      ..addEntries(cookies.map((c) => MapEntry(c.name, c)));
    _sweep();
  }

  /// Drop everything (logout/remove-NAS local cleanup, §11.2).
  void clear() => _byName.clear();
}
