/*
 * REAL-nasd login closed loop (naslo-awk acceptance: 「登录闭环对真实 nasd
 * 跑通，留证据」).
 *
 * GATED: skipped unless BOTH env vars are set -
 *   NASD_E2E_BASE_URL   e.g. http://127.0.0.1:18090
 *   NASD_E2E_DATA_DIR   the server's -data-dir (to read the one-time
 *                       bootstrap token from <dir>/principals.json)
 *
 * Run (see mobile/README.md):
 *   go build -o /tmp/nasd-e2e ./cmd/nasd
 *   /tmp/nasd-e2e serve -addr 127.0.0.1:18090 -data-dir /tmp/nasd-e2e-data &
 *   cd mobile && NASD_E2E_BASE_URL=http://127.0.0.1:18090 \
 *     NASD_E2E_DATA_DIR=/tmp/nasd-e2e-data flutter test test/e2e_nasd_test.dart
 *
 * Loop under test (A1, all against the REAL binary):
 *   bootstrap(token) -> totp setup -> reauth ticket -> totp enable ->
 *   logout -> login password-only 401 second-factor -> login+TOTP ->
 *   sessions list -> second session revocation cross-check -> logout ->
 *   login+TOTP -> reauth ticket (password+TOTP at issue time) ->
 *   totp disable -> password-only login succeeds (factor gone).
 */
import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart' as crypto;
import 'package:flutter_test/flutter_test.dart';
import 'package:nasd_api/api.dart' as gen;
import 'package:naslo_mobile/src/api/api_error.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/api/nasd_http_client.dart';

void main() {
  final baseUrl = Platform.environment['NASD_E2E_BASE_URL'];
  final dataDir = Platform.environment['NASD_E2E_DATA_DIR'];

  test('A1 login/TOTP/logout/sessions closed loop against real nasd',
      // TOTP step-boundary waits: the disable leg alone can wait out two
      // boundaries (issue S+1, disable S+2) on top of the login leg's one.
      timeout: const Timeout(Duration(minutes: 5)),
      () async {
    if (baseUrl == null || dataDir == null) {
      // Honest skip: not a pass disguised as green - CI runs this only
      // with the env wired (see README).
      // ignore: avoid_print
      print('SKIP e2e: NASD_E2E_BASE_URL / NASD_E2E_DATA_DIR not set');
      return;
    }

    // (0) The one-time bootstrap token minted by auth.Bootstrap at first
    // serve start (identity-security.md §2); the file also carries the
    // admin's loginName - read it, never assume.
    final principals = jsonDecode(
        File('$dataDir/principals.json').readAsStringSync()) as Map;
    // The file is a bootstrap WINDOW record: either the flat window
    // shape or a {"principals":[...]} list - read whichever is present.
    Map tokenRecord;
    if (principals['token'] is String) {
      tokenRecord = principals;
    } else if (principals['principals'] is List &&
        (principals['principals']! as List).isNotEmpty) {
      tokenRecord = (principals['principals']! as List).first as Map;
    } else {
      fail('unrecognised principals.json shape');
    }
    final bootstrapToken = tokenRecord['token'] as String;
    final loginName = (tokenRecord['loginName'] as String?) ?? 'admin';

    final client = NasdClient.connect(Uri.parse(baseUrl));

    // (1) Bootstrap establishes the administrator + first session.
    final boot = await client.guard(
      () => client.setup.setupBootstrap(
        gen.SetupBootstrapRequest(token: bootstrapToken, password: 'e2e-Passw0rd!'),
      ),
    );
    expect(boot, isNotNull);
    expect(client.jar.contains('naslo_session'), isTrue);
    expect(client.jar.contains('naslo_csrf'), isTrue);

    // (2) Enrol TOTP: setup returns the base32 secret; compute RFC 6238.
    // The server's anti-replay gate consumes each matched STEP
    // (candidate > lastUsedStep), so the loop's later logins use
    // monotonic FUTURE steps (N+1, N+2), not the enrolment step.
    final setup = await client.totpSetup();
    expect(setup!.secret, isNotEmpty);
    final now = DateTime.now().toUtc();
    final code = computeTotp(setup.secret, now);
    // (2b) enable 是敏感变更(naslo-zhop):先导票再携票调用(naslo-zzmh)。
    // 票只从 /account/reauth 获取——operation account.totp.enable、
    // target = 会话主体自己的 uid、intent {};取票时主体尚无 ACTIVE
    // 因子,口令单独即完整新鲜凭据证明。
    final adminUid = boot!.uid;
    final enableTicket = await client.totpEnableReauthTicket(
      principalUid: adminUid,
      password: 'e2e-Passw0rd!',
    );
    final enabled = await client.totpEnable(code, enableTicket);
    expect(enabled!.enabled, isTrue);

    // (3) Logout: server expires both cookies -> empty jar.
    await client.logout();
    expect(client.jar.isEmpty, isTrue);

    // (4) Password-only login on a TOTP account: the FIXED refusal.
    await expectLater(
      client.login(loginName: loginName, password: 'e2e-Passw0rd!'),
      throwsA(isA<ApiError>()
          .having((e) => e.status, 'status', 401)
          .having((e) => e.message, 'message',
              NasdWire.secondFactorRequiredMessage)),
    );

    // (5) Password + fresh code from the NEXT step: success.
    final loginCode =
        computeTotp(setup.secret, now.add(const Duration(seconds: 30)));
    final identity = await client.login(
        loginName: loginName, password: 'e2e-Passw0rd!', totp: loginCode);
    expect(identity, isNotNull);
    expect(identity!.uid, adminUid);

    // (6) Sessions list: exactly one active, marked current.
    final sessions = await client.listAccountSessions();
    expect(sessions, hasLength(1));
    expect(sessions.single.current, isTrue);
    expect(RegExp(r'^[0-9a-f]{12}$').hasMatch(sessions.single.id), isTrue,
        reason: 'id is the 12-hex token-hash prefix');

    // (7) Cross-session revocation: a second client revokes the FIRST
    // session by id; the first client's next call answers 401.
    final victimId = sessions.single.id;
    final second = NasdClient.connect(Uri.parse(baseUrl));
    addTearDown(second.close);
    // The verify window is ±1 step and the anti-replay gate consumed
    // step N+1 at (5); a code for step N+2 only verifies once the
    // SERVER's clock has entered step N+1. Wait out the boundary
    // (bounded - a stuck clock fails the test, not hangs it).
    int stepOf(DateTime t) => t.millisecondsSinceEpoch ~/ 1000 ~/ 30;
    Future<void> waitForServerStep(int step) async {
      final deadline = DateTime.now().add(const Duration(seconds: 40));
      while (stepOf(DateTime.now().toUtc()) < step) {
        if (DateTime.now().isAfter(deadline)) {
          fail('clock never entered TOTP step $step');
        }
        await Future<void>.delayed(const Duration(milliseconds: 500));
      }
    }

    String codeForStep(int step) => computeTotp(
          setup.secret,
          DateTime.utc(1970).add(Duration(seconds: step * 30)),
        );

    final secondCodeStep = stepOf(now) + 2;
    await waitForServerStep(secondCodeStep - 1);
    final secondCode = codeForStep(secondCodeStep);
    await second.login(
        loginName: loginName, password: 'e2e-Passw0rd!', totp: secondCode);
    await second.revokeAccountSession(victimId);
    await expectLater(
      client.listAccountSessions(),
      throwsA(isA<ApiError>().having((e) => e.status, 'status', 401)),
    );

    // (8) The second session logs out cleanly (idempotent; jar empties).
    await second.logout();
    expect(second.jar.isEmpty, isTrue);

    // (9) DISABLE leg (naslo-zzmh): the mirror flow with the second
    // factor LIVE. The current MFA policy demands the code AT ISSUE
    // TIME, and the anti-replay watermark advances at EVERY successful
    // verification (the (7) login already consumed secondCodeStep) - so
    // this leg's codes continue ONE monotonic ladder strictly above
    // every step consumed so far: login S, issue S+1, disable S+2, each
    // waiting for the server's ±1 verify window to reach its step.
    final disableLoginStep = secondCodeStep + 1;
    final disableIssueStep = secondCodeStep + 2;
    final disableCodeStep = secondCodeStep + 3;
    await waitForServerStep(disableLoginStep - 1);
    await second.login(
      loginName: loginName,
      password: 'e2e-Passw0rd!',
      totp: codeForStep(disableLoginStep),
    );
    // The issue leg without a code is the FIXED 401 (the retry shape a
    // future UI implements); with a fresh code it mints the ticket.
    await expectLater(
      second.totpDisableReauthTicket(
        principalUid: adminUid,
        password: 'e2e-Passw0rd!',
      ),
      throwsA(isA<ApiError>()
          .having((e) => e.status, 'status', 401)
          .having((e) => e.message, 'message',
              'reauth: second factor required')),
    );
    await waitForServerStep(disableIssueStep - 1);
    final disableTicket = await second.totpDisableReauthTicket(
      principalUid: adminUid,
      password: 'e2e-Passw0rd!',
      totp: codeForStep(disableIssueStep),
    );
    await waitForServerStep(disableCodeStep - 1);
    final disabled = await second.totpDisable(
        codeForStep(disableCodeStep), disableTicket);
    expect(disabled!.enabled, isFalse);

    // Disable is a credential change: the session died with it, and the
    // factor itself is gone — a password-only login now succeeds.
    await expectLater(
      second.listAccountSessions(),
      throwsA(isA<ApiError>().having((e) => e.status, 'status', 401)),
    );
    final plain = await second.login(
      loginName: loginName,
      password: 'e2e-Passw0rd!',
    );
    expect(plain, isNotNull);
    await second.logout();
    expect(second.jar.isEmpty, isTrue);
  });
}

/// RFC 6238 (TOTP) over HMAC-SHA1, 30 s step, 6 digits - the standard
/// nasd enrols (internal/domain/identity/auth/totp.go). base32 secret
/// per RFC 4648 (RFC 3548 alphabet), padding tolerated.
String computeTotp(String base32Secret, DateTime now) {
  final alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  var bits = 0;
  var value = 0;
  final bytes = <int>[];
  for (final ch in base32Secret.replaceAll('=', '').toUpperCase().split('')) {
    final idx = alphabet.indexOf(ch);
    if (idx < 0) throw FormatException('bad base32 char: $ch');
    value = (value << 5) | idx;
    bits += 5;
    if (bits >= 8) {
      bytes.add((value >> (bits - 8)) & 0xff);
      bits -= 8;
    }
  }
  final counter = (now.millisecondsSinceEpoch ~/ 1000) ~/ 30;
  final msg = [
    (counter >> 56) & 0xff, (counter >> 48) & 0xff,
    (counter >> 40) & 0xff, (counter >> 32) & 0xff,
    (counter >> 24) & 0xff, (counter >> 16) & 0xff,
    (counter >> 8) & 0xff, counter & 0xff,
  ];
  final hmac = crypto.Hmac(crypto.sha1, bytes).convert(msg).bytes;
  final offset = hmac.last & 0x0f;
  final bin = ((hmac[offset] & 0x7f) << 24) |
      ((hmac[offset + 1] & 0xff) << 16) |
      ((hmac[offset + 2] & 0xff) << 8) |
      (hmac[offset + 3] & 0xff);
  return (bin % 1000000).toString().padLeft(6, '0');
}
