/*
 * Transport + facade pins (naslo-awk seam ②) against a loopback
 * contract-pin server. These are the executable twin of
 * web/src/api/client.test.ts's wire pins:
 *   - CSRF double-submit only on unsafe methods, only when the cookie
 *     is present, echoing the cookie VERBATIM;
 *   - Idempotency-Key on every mutation, fresh per call, caller-pinnable;
 *   - Set-Cookie capture / Cookie send through a real HTTP round trip;
 *   - logout's Max-Age=0 leaves an empty jar;
 *   - the 401 event seam fires once per refusal and is suppressed for
 *     opted-out calls (per-endpoint exception channel, NX-0455);
 *   - transport failures are NOT reshaped into fake envelopes.
 */
import 'dart:convert' show jsonDecode;

import 'package:http/http.dart' as http;

import 'package:flutter_test/flutter_test.dart';
import 'package:nasd_api/api.dart' as gen;
import 'package:naslo_mobile/src/api/api_error.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/api/nasd_http_client.dart';

import '../helpers/fake_nasd.dart';

void main() {
  late FakeNasd nasd;
  late NasdClient client;

  setUp(() async {
    nasd = FakeNasd();
    await nasd.start();
    client = NasdClient.connect(nasd.url);
  });

  tearDown(() async {
    client.close();
    await nasd.stop();
  });

  group('NasdHttpClient wire pins', () {
    test('login round trip captures BOTH cookies', () async {
      await client.login(loginName: 'admin', password: 'correct horse');
      expect(client.jar.contains('naslo_session'), isTrue);
      expect(client.jar.contains('naslo_csrf'), isTrue);
    });

    test('CSRF echo: GET never carries the header; POST echoes the cookie',
        () async {
      await client.login(loginName: 'admin', password: 'correct horse');
      final csrf = client.jar.valueFor(
          Uri.parse('${nasd.url}/api/v1/account/sessions'), 'naslo_csrf')!;

      await client.listAccountSessions();
      final getReq = nasd.lastWhere(
          (r) => r.method == 'GET' && r.path == '/api/v1/account/sessions')!;
      expect(getReq.header('x-csrf-token'), isNull,
          reason: 'GET/HEAD never carry the CSRF header');

      await client.logout();
      final postReq = nasd.lastWhere((r) => r.method == 'POST')!;
      expect(postReq.header('x-csrf-token'), csrf,
          reason: 'unsafe methods echo the readable cookie verbatim');
    });

    test('Idempotency-Key: present on every mutation, fresh per call, '
        'pinnable', () async {
      String? key1;
      final pinned = NasdHttpClient(
        jar: client.jar,
        idempotencyKeyFor: () => key1 ?? 'pinned-key',
      );
      // Reuse the client's jar with a pinning transport for one call.
      final api = gen.ApiClient(basePath: nasd.url.toString())..client = pinned;
      final auth = gen.AuthApi(api);
      await auth.logout().catchError((_) async => null);

      final req = nasd.lastWhere((r) => r.method == 'POST')!;
      expect(req.header('idempotency-key'), 'pinned-key');
      key1 = 'second';
      await auth.logout().catchError((_) async => null);
      expect(
          nasd.lastWhere((r) => r.method == 'POST')!.header('idempotency-key'),
          'second');
      api.client.close();
    });

    test('unsafe call WITHOUT a session cookie still carries a fresh '
        'Idempotency-Key but no CSRF header', () async {
      await client
          .login(loginName: 'admin', password: 'wrong')
          .catchError((_) async => null);
      final req = nasd.lastWhere((r) => r.path == '/api/v1/login')!;
      expect(req.header('idempotency-key'), isNotNull);
      expect(req.header('x-csrf-token'), isNull,
          reason: 'no csrf cookie yet - nothing to echo');
    });

    test('logout Max-Age=0 expires both cookies (empty jar afterwards)',
        () async {
      await client.login(loginName: 'admin', password: 'correct horse');
      await client.logout();
      expect(client.jar.isEmpty, isTrue);
      expect(nasd.liveSessionCount, 0);
    });

    test('CSRF gate refusal is decoded to PERMISSION_DENIED with the '
        'server message verbatim', () async {
      await client.login(loginName: 'admin', password: 'correct horse');
      // Pre-set header wins (putIfAbsent) -> header no longer equals the
      // cookie -> the server gate must refuse with its typed envelope.
      final req = http.Request('POST', nasd.url.replace(path: '/api/v1/logout'))
        ..headers['X-CSRF-Token'] = 'bogus';
      final res = await client.httpClient.send(req);
      final body = await res.stream.bytesToString();
      final decoded = decodeErrorEnvelope(status: res.statusCode, body: body);
      expect(res.statusCode, 403);
      expect(decoded.isPermissionDenied, isTrue);
      expect(decoded.message, 'api: CSRF validation failed');
    });
  });

  group('baseUrl trailing slash (naslo-0cx7x ③)', () {
    test('normalizeBaseUrl folds a terminating slash and keeps a bare '
        'authority pathless', () {
      expect(
        normalizeBaseUrl(Uri.parse('http://nas:8090/')).toString(),
        'http://nas:8090',
      );
      expect(
        normalizeBaseUrl(Uri.parse('https://nas.example/nas/')).toString(),
        'https://nas.example/nas',
      );
      expect(
        normalizeBaseUrl(Uri.parse('http://nas:8090')).toString(),
        'http://nas:8090',
      );
    });

    test('a slash-terminated base never emits //api/v1 on the hand-built '
        'legs', () async {
      // The registration sheet accepts what the user typed; a trailing
      // slash is an ordinary spelling of the same address.
      final slashed = NasdClient.connect(Uri.parse('${nasd.url}/'));
      addTearDown(slashed.close);
      expect(slashed.baseUrl, nasd.url,
          reason: 'connect folds the ONE base every leg derives from');
      await slashed.login(loginName: 'admin', password: 'correct horse');
      nasd.seedFile('photos/a.jpg', <int>[0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3]);
      nasd.previewBytes['photos/a.jpg'] = (
        mime: 'image/jpeg',
        bytes: <int>[0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3],
      );

      // This streaming leg builds its URL by string concatenation - an
      // unnormalized base emits '//api/v1/files/preview' (the generated
      // client's basePath would carry it verbatim too). Red-run proof: with
      // normalization removed the request 404s 'api: no such route'.
      final res = await slashed.filesPreviewStream(
        gen.FilesPreviewRequest(
          rootId: nasd.defaultFilesRootId,
          path: 'photos/a.jpg',
        ),
      );
      await res.stream.drain<void>();
      final preview = nasd.lastWhere(
          (r) => r.path.contains('files/preview') && r.method == 'POST')!;
      expect(
        preview.path,
        '/api/v1/files/preview',
        reason: 'one slash: the request addresses exactly the API path',
      );
    });
  });

  group('second-factor wire pin', () {
    test('TOTP-enrolled account without a code answers the FIXED message',
        () async {
      final enrolled = FakeNasd(totpEnrolled: true);
      await enrolled.start();
      addTearDown(enrolled.stop);
      final c = NasdClient.connect(enrolled.url);
      addTearDown(c.close);
      await expectLater(
        c.login(loginName: 'admin', password: 'correct horse'),
        throwsA(isA<ApiError>()
            .having((e) => e.status, 'status', 401)
            .having((e) => e.message, 'message',
                NasdWire.secondFactorRequiredMessage)),
      );
      // With the code: same endpoint succeeds.
      final res = await c.login(
          loginName: 'admin', password: 'correct horse', totp: '123456');
      expect(res!.name, 'Administrator');
    });
  });

  group('401 event seam', () {
    test('fires on authz-epoch refusals, suppressed for skip401Event calls',
        () async {
      final events = <int>[];
      final sub = client.events.subscribe(events.add);

      // Login 401s are per-request credential refusals: no event.
      await expectLater(
        client.login(loginName: 'admin', password: 'wrong'),
        throwsA(isA<ApiError>()
            .having((e) => e.status, 'status', 401)
            .having((e) => e.message, 'message',
                'login: identity or password mismatch')),
      );
      expect(events, isEmpty);

      // sessionAlive is the rehydration probe: its 401 is suppressed by
      // design (a dead RESTORED cookie is local hygiene).
      await expectLater(client.sessionAlive(), completion(isFalse));
      expect(events, isEmpty);
      // listAccountSessions does NOT opt out: a 401 with no usable
      // session is an authz epoch for THIS client.
      await expectLater(
        client.listAccountSessions(),
        throwsA(isA<ApiError>().having((e) => e.status, 'status', 401)),
      );
      expect(events, [401]);


      // A live session killed server-side then used: the epoch event fires.
      await client.login(loginName: 'admin', password: 'correct horse');
      // Kill the client's session via a second client (admin action shape).
      final killer = NasdClient.connect(nasd.url);
      addTearDown(killer.close);
      await killer.login(loginName: 'admin', password: 'correct horse');
      final sessions = await killer.listAccountSessions();
      for (final s in sessions) {
        await killer.revokeAccountSession(s.id);
      }
      await expectLater(
        client.listAccountSessions(),
        throwsA(isA<ApiError>().having((e) => e.status, 'status', 401)),
      );
      expect(events, [401, 401],
          reason: 'epoch #1: no usable session; epoch #2: session killed '
              'server-side');
      sub();
    });

    test('unsubscribing stops delivery; listener errors do not mask the '
        'original error', () async {
      var calls = 0;
      final sub = client.events.subscribe((_) {
        calls++;
        throw StateError('listener boom');
      });
      await expectLater(
        client.listAccountSessions(),
        throwsA(isA<ApiError>()),
      );
      expect(calls, 1);
      sub();
      await expectLater(
        client.listAccountSessions(),
        throwsA(isA<ApiError>()),
      );
      expect(calls, 1);
    });
  });

  group('sessionAlive tri-state discipline', () {
    test('connection refused is UNCERTAIN, never collapsed to false',
        () async {
      final dead = NasdClient.connect(Uri.parse('http://127.0.0.1:1'));
      addTearDown(dead.close);
      await expectLater(
        dead.sessionAlive(),
        throwsA(isA<Exception>()),
        reason: 'unreachable server must rethrow, not report a dead session',
      );
    });
  });

  group('totp surface', () {
    test('enable walks the REAL ticket acquisition (naslo-zzmh)', () async {
      await client.login(loginName: 'admin', password: 'correct horse');
      final setup = await client.totpSetup();
      expect(setup!.secret, nasd.totpSecret);

      // 导票腿:enable 词的绑定词形(operation/target/intent)由包装层
      // 钉死;无 ACTIVE 因子时口令单独即新鲜凭据证明(无第二因素要求)。
      final ticket = await client.totpEnableReauthTicket(
        principalUid: 'u-00000001',
        password: 'correct horse',
      );
      expect(RegExp(r'^[0-9a-f]{64}$').hasMatch(ticket), isTrue,
          reason: 'the ticket comes from the wire, 64-hex shape');

      final enabled = await client.totpEnable('123456', ticket);
      expect(enabled!.enabled, isTrue);

      // The issue request carried the bound words verbatim; the mutation
      // presented the acquired ticket verbatim (never a local fabrication).
      final issueReq =
          nasd.lastWhere((r) => r.path == '/api/v1/account/reauth')!;
      expect(issueReq.method, 'POST');
      final issueBody = jsonDecode(issueReq.body) as Map<String, dynamic>;
      expect(issueBody['operation'], 'account.totp.enable');
      expect(issueBody['target'], 'u-00000001');
      expect(issueBody['intent'], isEmpty,
          reason: 'the 6-digit code is a 30-second fact, not pre-bindable');
      final enableReq = nasd
          .lastWhere((r) => r.path == '/api/v1/account/totp/enable')!;
      expect(enableReq.header('x-naslo-reauth'), ticket);
    });

    test('enable without an acquired ticket answers 428 (naslo-zhop)',
        () async {
      await client.login(loginName: 'admin', password: 'correct horse');
      // A locally fabricated 64-hex string is NOT a ticket: the server
      // refuses with the typed precondition envelope.
      await expectLater(
        client.totpEnable('123456', '0' * 64),
        throwsA(isA<ApiError>()
            .having((e) => e.status, 'status', 428)
            .having((e) => e.code.name, 'code', 'PRECONDITION_REQUIRED')),
      );
    });

    test('disable ticket issue demands the second factor, then succeeds '
        '(the web retry shape)', () async {
      final enrolled = FakeNasd(totpEnrolled: true);
      await enrolled.start();
      addTearDown(enrolled.stop);
      final c = NasdClient.connect(enrolled.url);
      addTearDown(c.close);
      await c.login(
          loginName: 'admin', password: 'correct horse', totp: '123456');

      // Factor ACTIVE: the issue leg without a code is the FIXED 401...
      await expectLater(
        c.totpDisableReauthTicket(
          principalUid: 'u-00000001',
          password: 'correct horse',
        ),
        throwsA(isA<ApiError>()
            .having((e) => e.status, 'status', 401)
            .having((e) => e.message, 'message',
                'reauth: second factor required')),
      );
      // ...and the same leg WITH the code mints the ticket; the disable
      // mutation consumes it.
      final ticket = await c.totpDisableReauthTicket(
        principalUid: 'u-00000001',
        password: 'correct horse',
        totp: '123456',
      );
      final disabled = await c.totpDisable('123456', ticket);
      expect(disabled!.enabled, isFalse);
      // The ticket was one-shot: presenting it again answers 428.
      await expectLater(
        c.totpDisable('123456', ticket),
        throwsA(isA<ApiError>()
            .having((e) => e.status, 'status', 428)),
      );
    });

    test('the 401 event seam stays silent for reauth issue refusals',
        () async {
      await client.login(loginName: 'admin', password: 'correct horse');
      final events = <int>[];
      final sub = client.events.subscribe(events.add);
      // A wrong password at the issue leg is a per-request credential
      // refusal, not session death (skip401Event, exactly like login).
      await expectLater(
        client.totpEnableReauthTicket(
          principalUid: 'u-00000001',
          password: 'wrong',
        ),
        throwsA(isA<ApiError>()
            .having((e) => e.status, 'status', 401)
            .having((e) => e.message, 'message',
                'reauth: invalid credentials')),
      );
      expect(events, isEmpty);
      sub();
    });
  });
}
