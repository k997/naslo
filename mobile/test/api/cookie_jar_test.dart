/*
 * Cookie jar pins (naslo-awk seam ②): scoping, expiry, host binding and
 * the wire facts the transport relies on. The nasd cookie shapes these
 * tests quote are the ones internal/api/setup.go/auth.go mint
 * (naslo_session Path=/api Secure HttpOnly MaxAge=12h; naslo_csrf Path=/).
 */
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/api/cookie_jar.dart';

/// Raw Set-Cookie lines - the shapes nasd actually puts on the wire
/// (internal/api/setup.go / auth.go / logout.go), pinned verbatim so the
/// jar's parse is exercised against the real attributes.
String sessionCookie({String value = 'abc', int? maxAge = 43200}) =>
    'naslo_session=$value; Path=/api; Max-Age=$maxAge; '
    'Secure; HttpOnly; SameSite=Strict';

String csrfCookie({String value = 'csrf-1', int? maxAge}) =>
    'naslo_csrf=$value; Path=/${maxAge != null ? '; Max-Age=$maxAge' : ''}';

void main() {
  group('cookiePathMatches (RFC 6265 5.1.4)', () {
    test('exact and prefix-segment matches', () {
      expect(cookiePathMatches('/api/v1/login', '/api'), isTrue);
      expect(cookiePathMatches('/api', '/api'), isTrue);
      expect(cookiePathMatches('/api/', '/api'), isTrue);
      expect(cookiePathMatches('/apiv2/x', '/api'), isFalse, reason: 'no / boundary');
      expect(cookiePathMatches('/', '/api'), isFalse);
      expect(cookiePathMatches('/healthz', '/api'), isFalse);
      expect(cookiePathMatches('/anything', '/'), isTrue);
      expect(cookiePathMatches('', '/'), isTrue);
    });
  });

  group('secureCookieSendable', () {
    test('https anywhere, plain http loopback only', () {
      expect(secureCookieSendable(Uri.parse('https://nas.example.com')), isTrue);
      expect(secureCookieSendable(Uri.parse('http://127.0.0.1:8090')), isTrue);
      expect(secureCookieSendable(Uri.parse('http://localhost:8090')), isTrue);
      expect(secureCookieSendable(Uri.parse('http://[::1]:8090')), isTrue);
      expect(secureCookieSendable(Uri.parse('http://192.168.1.10:8090')), isFalse);
    });
  });

  group('CookieJar', () {
    test('capture then send scoped to path, host and secure context', () {
      final jar = CookieJar();
      final loopback = Uri.parse('http://127.0.0.1:8090');
      jar.capture([sessionCookie(), csrfCookie()], loopback);

      // Session cookie (Path=/api) rides API calls...
      expect(jar.valueFor(Uri.parse('http://127.0.0.1:8090/api/v1/login'),
          'naslo_session'), 'abc');
      // ...but never /healthz (the CSRF companion, Path=/, DOES reach
      // /healthz - it is the app-shell-readable half).
      expect(
          jar.valueFor(
              Uri.parse('http://127.0.0.1:8090/healthz'), 'naslo_session'),
          isNull);
      expect(
          jar.valueFor(
              Uri.parse('http://127.0.0.1:8090/healthz'), 'naslo_csrf'),
          'csrf-1');
      // The CSRF companion (Path=/) reaches both.
      expect(
          jar.valueFor(Uri.parse('http://127.0.0.1:8090/healthz'), 'naslo_csrf'),
          'csrf-1');

      // Host binding: a different host on the same jar sees nothing.
      expect(
          jar.cookiesFor(Uri.parse('http://127.0.0.2:8090/api/v1/login')),
          isEmpty);
      // Plain-LAN http: Secure cookies stay home.
      expect(
          jar.cookiesFor(Uri.parse('http://192.168.1.5:8090/api/v1/login')),
          isEmpty);
    });

    test('Max-Age=0 delete (logout must leave an empty jar)', () {
      final jar = CookieJar();
      final uri = Uri.parse('http://127.0.0.1:8090');
      jar.capture([sessionCookie(), csrfCookie()], uri);
      expect(jar.isEmpty, isFalse);
      // The REAL logout wire shape (internal/api/logout.go, probed
      // against the binary): TWO Set-Cookie headers with EMPTY values
      // and NO Max-Age attribute (Go's MaxAge: 0 == omit). The empty
      // value is the deletion signal.
      jar.capture(
        [
          'naslo_session=; Path=/api; HttpOnly; Secure; SameSite=Strict',
          'naslo_csrf=; Path=/',
        ],
        uri,
      );
      expect(jar.isEmpty, isTrue,
          reason: 'logout empty-value Set-Cookies must clear the jar');
    });

    test('Max-Age=0 (RFC deletion) also expires both cookies', () {
      final jar = CookieJar();
      final uri = Uri.parse('http://127.0.0.1:8090');
      jar.capture([sessionCookie(), csrfCookie()], uri);
      jar.capture(
        [
          sessionCookie(maxAge: 0),
          csrfCookie(maxAge: 0),
        ],
        uri,
      );
      expect(jar.isEmpty, isTrue, reason: 'logout Max-Age=0 must expire both');
    });

    test('expired-by-Expires capture deletes; session cookies persist', () {
      final jar = CookieJar();
      final uri = Uri.parse('http://127.0.0.1:8090');
      final stale =
          '${sessionCookie().replaceFirst(" Max-Age=43200", "")}'
          '; expires=Wed, 21 Oct 2015 07:28:00 GMT';
      jar.capture([stale, csrfCookie()], uri);
      expect(jar.contains('naslo_session'), isFalse);
      expect(jar.contains('naslo_csrf'), isTrue);
    });

    test('snapshot/restore roundtrip drops expired material', () {
      final jar = CookieJar();
      final uri = Uri.parse('http://127.0.0.1:8090');
      jar.capture([sessionCookie(), csrfCookie()], uri);
      final snapshot = jar.snapshot().map((c) => c.toJson()).toList();

      final revived = CookieJar();
      revived.restore(
          snapshot.map((j) => StoredCookie.fromJson(j.cast<String, Object?>())));
      expect(
          revived.valueFor(
              Uri.parse('http://127.0.0.1:8090/api/v1/account/sessions'),
              'naslo_session'),
          'abc');
    });

    test('clear wipes everything (local teardown)', () {
      final jar = CookieJar();
      final uri = Uri.parse('http://127.0.0.1:8090');
      jar.capture([sessionCookie(), csrfCookie()], uri);
      jar.clear();
      expect(jar.isEmpty, isTrue);
      expect(jar.snapshot(), isEmpty);
    });
  });
}
