/*
 * The A1 closed loop as a widget test (naslo-awk ⑦) against a loopback
 * contract-pin nasd: add NAS (manual, seam ⑥ untouched) -> login ->
 * verbatim 401s -> second factor reveal -> home -> sessions -> revoke
 * current (= logout) -> teardown. Along the way it pins the two secret
 * hygiene acceptance criteria:
 *   - credentials reach ONLY the secure store (the vault),
 *   - the plain registry store never sees cookie material.
 *
 * Every platform touch rides the seam interfaces with in-memory doubles;
 * the transport itself is REAL (loopback socket), so this pins the wire
 * behaviour end to end on the host VM.
 *
 * Async-hosting notes (why the ceremony below):
 *   - widget tests run in a FakeAsync zone; real sockets only progress
 *     inside tester.runAsync (wall clock). Every network-triggering step
 *     is followed by settle() = runAsync rounds + frame pumps;
 *   - the fake server lives and dies inside runAsync too - a socket
 *     future awaited bare in the fake zone never completes, and a server
 *     timer left pending at body end trips the binding's invariant;
 *   - flutter_test's default binding answers every HttpClient() with an
 *     empty 400; RealHttpWidgetsBinding opts out (the documented
 *     integration-test lever) so the sessions' transports are the real
 *     thing, exactly as on device.
 */
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/naslo_app.dart';
import 'package:naslo_mobile/src/bio/local_unlock.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/src/nas/nas_session.dart';
import 'package:naslo_mobile/src/secure/nas_credential_vault.dart';
import 'package:naslo_mobile/src/secure/secure_store.dart';

import 'helpers/fake_nasd.dart';
import 'helpers/fake_unlock.dart';
import 'helpers/memory_registry_store.dart';

class RealHttpWidgetsBinding extends AutomatedTestWidgetsFlutterBinding {
  @override
  bool get overrideHttpClient => false;
}

void main() {
  RealHttpWidgetsBinding();

  late FakeNasd nasd;
  late NasloAppDependencies deps;
  late MemoryRegistryStore registryStore;
  late InMemorySecureStore secure;
  late FakeUnlock unlock;

  /// Every session factory built during the test. closeTransports() (in
  /// boot's teardown) closes the live transports so no keep-alive Timer
  /// survives the widget tree.
  final List<NasSessionFactory> factories = [];

  NasSessionFactory newFactory() {
    final factory = NasSessionFactory(httpClientFactory: HttpClient.new);
    factories.add(factory);
    return factory;
  }

  setUp(() {
    nasd = FakeNasd(totpEnrolled: true);
    registryStore = MemoryRegistryStore();
    secure = InMemorySecureStore();
    unlock = FakeUnlock();
    deps = NasloAppDependencies(
      registry: NasRegistry(store: registryStore),
      vault: NasCredentialVault(secure),
      sessions: newFactory(),
      unlockGate: UnlockGate(unlock: unlock, secure: secure),
    );
  });

  /// Tall viewport: the add-NAS sheet (two fields with floating labels +
  /// action row + hint) wants more than the default 600 logical px; a
  /// phone-like 800x1200 is the shape this screen is used on.
  void useTallViewport(WidgetTester tester) {
    tester.view.devicePixelRatio = 1.0;
    tester.view.physicalSize = const Size(800, 1200);
    addTearDown(tester.view.reset);
  }

  /// Frame flush WITHOUT network (pure UI turns). Deliberately NOT
  /// pumpAndSettle: progress indicators animate forever.
  Future<void> flush(WidgetTester tester, {int rounds = 16}) async {
    for (var i = 0; i < rounds; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
  }

  /// Waits out a REAL loopback round trip: only runAsync yields
  /// wall-clock time for the socket events to land.
  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 4; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 120)),
      );
      await flush(tester, rounds: 4);
    }
  }

  /// The registered NAS tile (the closing sheet's EditableText can
  /// linger a frame, so match the ListTile, not the raw text).
  Finder nasTile(String name) => find.widgetWithText(ListTile, name);

  void closeTransports() {
    for (final factory in factories) {
      for (final instance in deps.registry.instances) {
        factory.close(instance.id);
      }
    }
  }

  /// Starts the fake server on wall clock.
  Future<void> boot(WidgetTester tester) async {
    await tester.runAsync(() async {});
    await tester.runAsync(() => nasd.start());
  }

  /// LAST statement of every body whose flow leaves sessions open: the
  /// binding rejects pending Timers (the clients' idle keep-alives, the
  /// server's reaper) at body end, before any tearDown runs.
  Future<void> shutdown(WidgetTester tester) async {
    closeTransports();
    await tester.runAsync(() => nasd.stop());
  }

  Future<void> addNas(WidgetTester tester) async {
    await tester.tap(find.byIcon(Icons.add));
    // The modal sheet route animates in (~200ms); flush past it.
    await tester.pump(const Duration(milliseconds: 350));
    await flush(tester, rounds: 4);
    final urlField = find.widgetWithText(
        TextField, '地址(如 http://192.168.1.10:8090)');
    expect(urlField, findsOneWidget);
    await tester.enterText(urlField, nasd.url.toString());
    await flush(tester, rounds: 2);
    await tester.enterText(
        find.widgetWithText(TextField, '名称'), '测试NAS');
    await flush(tester, rounds: 2);
    await tester.tap(find.text('确认'));
    // Pump out the sheet's EXIT animation fully: a tap during the closing
    // modal barrier's lifetime would be swallowed by the barrier.
    await tester.pump(const Duration(milliseconds: 400));
    await flush(tester, rounds: 4);
  }

  Future<void> submitLogin(WidgetTester tester) async {
    await tester.tap(find.text('登录'));
    await settle(tester);
  }

  testWidgets('login -> second factor -> home -> sessions -> revoke -> '
      'teardown, secrets only in the secure store', (tester) async {
    await boot(tester);
    useTallViewport(tester);
    await tester.pumpWidget(NasloApp(dependencies: deps, locale: const Locale('zh')));
    await flush(tester, rounds: 4);

    // (1) Manual add (always available; LAN scan is optional and must
    // never be REQUIRED to add a NAS - it is not driven here).
    await addNas(tester);
    expect(nasTile('测试NAS'), findsOneWidget);

    // (2) Open the NAS -> no stored session -> login screen.
    await tester.tap(nasTile('测试NAS'));
    await settle(tester);
    expect(find.text('登录 测试NAS'), findsOneWidget);
    // Biometric gate consulted for local access, but disabled -> no prompt.
    expect(unlock.prompts, 0);

    // (3) Wrong password: the server's answer rendered VERBATIM.
    await tester.enterText(
        find.widgetWithText(TextField, '登录名'), 'admin');
    await tester.enterText(find.widgetWithText(TextField, '密码'), 'wrong');
    await submitLogin(tester);
    expect(find.text('login: identity or password mismatch'), findsOneWidget);
    expect(find.text('两步验证码(6 位)'), findsNothing);

    // (4) Right password on a TOTP-enrolled account: the FIXED second
    // factor message reveals the code field, nothing else leaks.
    await tester.enterText(
        find.widgetWithText(TextField, '密码'), 'correct horse');
    await submitLogin(tester);
    expect(find.text('login: second factor required'), findsOneWidget);
    expect(find.text('两步验证码(6 位)'), findsOneWidget);

    // (5) Password + code: same endpoint, success -> home shell
    // (bottom nav,文件 tab 默认选中;「Administrator」身份卡在「我的」tab)。
    await tester.enterText(
        find.widgetWithText(TextField, '两步验证码(6 位)'), '123456');
    await submitLogin(tester);
    expect(find.text('概览'), findsNothing);
    expect(find.text('文件'), findsWidgets); // tab 标签 + 文件屏自身标题
    await tester.tap(find.text('我的'));
    await settle(tester);
    expect(find.text('Administrator'), findsOneWidget);

    // Secret hygiene: the session cookies are in the SECURE store...
    expect(
      secure.values.keys.any((k) => k.startsWith('nas.session.v1.')),
      isTrue,
      reason: 'session snapshot belongs in the vault namespace',
    );
    // ...and NEVER in the plain registry store.
    expect(registryStore.lastJson, isNot(contains('naslo_session')));
    expect(registryStore.lastJson, isNot(contains('fake-session')));

    // (6) Sessions management(「我的」tab 内): the current session is
    // listed, and revoking it is that session's logout.
    await tester.tap(find.text('会话管理'));
    await settle(tester);
    expect(find.text('登录会话'), findsOneWidget);
    expect(find.text('当前'), findsOneWidget);

    await tester.tap(find.text('撤销').last);
    await settle(tester);

    // (7) Back at the NAS list; local credential material is gone.
    expect(find.text('我的 NAS'), findsOneWidget);
    expect(
      secure.values.keys.where((k) => k.contains('nas.session.v1.')),
      isEmpty,
      reason: 'revoking the current session must clear the vault record',
    );
    expect(nasd.liveSessionCount, 0);
    await shutdown(tester);
  });

  testWidgets('a server-side revocation while on home lands on the NAS '
      'list, never a build crash (naslo-6i3m)', (tester) async {
    await boot(tester);
    useTallViewport(tester);
    await tester.pumpWidget(NasloApp(dependencies: deps, locale: const Locale('zh')));
    await flush(tester, rounds: 4);
    await addNas(tester);
    await tester.tap(nasTile('测试NAS'));
    await settle(tester);
    await tester.enterText(
        find.widgetWithText(TextField, '登录名'), 'admin');
    await tester.enterText(
        find.widgetWithText(TextField, '密码'), 'correct horse');
    await submitLogin(tester);
    await tester.enterText(
        find.widgetWithText(TextField, '两步验证码(6 位)'), '123456');
    await submitLogin(tester);
    expect(find.text('概览'), findsNothing); // 长 Hub 已拆:概览并入「我的」tab
    await tester.tap(find.text('我的'));
    await settle(tester);
    expect(find.text('概览'), findsNothing); // 状态卡仍无「概览」标题
    expect(find.text('Administrator'), findsOneWidget);

    // Out-of-band revocation (credential epoch bump: another client
    // enabled TOTP / changed the password). The app learns it on the
    // next API call through the 401 seam.
    nasd.revokeAllSessions();
    await tester.tap(find.text('会话管理'));
    await settle(tester);

    // The landing is the NAS list - the same end state as an explicit
    // logout (idempotent against racing 401s), NOT a build crash on the
    // torn-down session.
    expect(find.text('我的 NAS'), findsOneWidget);
    // Secret hygiene: the teardown cleared the vault record, and the
    // re-open found nothing to restore.
    expect(
      secure.values.keys.where((k) => k.contains('nas.session.v1.')),
      isEmpty,
    );
    expect(nasd.liveSessionCount, 0);
    await shutdown(tester);
  });

  testWidgets('backoff refusal renders the retry window, no blind retry',
      (tester) async {
    nasd.backoffSeconds = 42;
    await boot(tester);
    useTallViewport(tester);
    await tester.pumpWidget(NasloApp(dependencies: deps, locale: const Locale('zh')));
    await flush(tester, rounds: 4);
    await addNas(tester);
    await tester.tap(nasTile('测试NAS'));
    await settle(tester);

    await tester.enterText(
        find.widgetWithText(TextField, '登录名'), 'admin');
    await tester.enterText(
        find.widgetWithText(TextField, '密码'), 'correct horse');
    await submitLogin(tester);
    expect(find.text('尝试过于频繁，请 42 秒后重试。'), findsOneWidget);
    await shutdown(tester);
  });

  testWidgets('stored session rehydrates behind the biometric gate',
      (tester) async {
    await boot(tester);
    useTallViewport(tester);
    await tester.pumpWidget(NasloApp(dependencies: deps, locale: const Locale('zh')));
    await flush(tester, rounds: 4);
    await addNas(tester);

    // Log in once to seed the vault (password, then second factor).
    await tester.tap(nasTile('测试NAS'));
    await settle(tester);
    await tester.enterText(
        find.widgetWithText(TextField, '登录名'), 'admin');
    await tester.enterText(
        find.widgetWithText(TextField, '密码'), 'correct horse');
    await submitLogin(tester);
    expect(find.text('两步验证码(6 位)'), findsOneWidget);
    await tester.enterText(
        find.widgetWithText(TextField, '两步验证码(6 位)'), '123456');
    await submitLogin(tester);
    expect(find.text('文件'), findsWidgets); // 壳落在文件 tab(底部导航)
    expect(
      secure.values.keys.any((k) => k.startsWith('nas.session.v1.')),
      isTrue,
      reason: 'the login seeded the vault',
    );

    // Simulate an app restart: a fresh composition graph over the SAME
    // secure store and registry.
    final factory2 = newFactory();
    final deps2 = NasloAppDependencies(
      registry: NasRegistry(store: registryStore),
      vault: NasCredentialVault(secure),
      sessions: factory2,
      unlockGate: UnlockGate(unlock: unlock, secure: secure),
    );
    // UniqueKey forces a full remount: pumpWidget alone would REUSE the
    // element state (same tree shape) and the "restart" would be a no-op.
    await tester
        .pumpWidget(NasloApp(key: UniqueKey(), dependencies: deps2, locale: const Locale('zh')));
    await flush(tester, rounds: 4);

    await tester.tap(nasTile('测试NAS'));
    await settle(tester);
    // The gate was DISABLED (never armed) -> access granted without a
    // prompt, the restored cookie is alive -> straight to home (bottom
    // nav shell), identity display falls back to the current session
    // row.
    expect(find.text('概览'), findsNothing);
    expect(find.text('我的'), findsOneWidget); // 底部导航在壳上
    expect(find.text('Administrator'), findsNothing,
        reason: 'identity is memory-only; a restart does not resurrect it');
    expect(unlock.prompts, 0);
    await shutdown(tester);
  });

  // naslo-0cx7x ①:切 NAS 不关闭旧会话——NasSessionFactory 按 id 累积,
  // 每次 _openNas 都新建一个 HttpClient(keep-alive socket + 有效 cookie)
  // 且没人释放,直到进程结束。钉测:在 A 会话打开的情况下切换到 B,
  // A 的 live 会话被关闭(只剩 B),开关仍是"切换"不是登出(registry/vault
  // 不动)。
  testWidgets('switching NAS closes the previous live session instead of '
      'leaking its transport (naslo-0cx7x ①)', (tester) async {
    await boot(tester);
    useTallViewport(tester);
    await tester.pumpWidget(NasloApp(dependencies: deps, locale: const Locale('zh')));
    await flush(tester, rounds: 4);
    await addNas(tester);
    await tester.tap(nasTile('测试NAS'));
    await settle(tester);
    await tester.enterText(find.widgetWithText(TextField, '登录名'), 'admin');
    await tester.enterText(find.widgetWithText(TextField, '密码'), 'correct horse');
    await submitLogin(tester);
    await tester.enterText(find.widgetWithText(TextField, '两步验证码(6 位)'), '123456');
    await submitLogin(tester);
    expect(find.text('文件'), findsWidgets);

    final factory = deps.sessions;
    final first = factory.live(deps.registry.instances.single.id);
    expect(first, isNotNull, reason: 'the first NAS session is open');

    // A second registered NAS: returning to the list and opening it is the
    // switch path (_openNas with a different instance id).
    await deps.registry.add(
      name: '第二NAS',
      baseUrl: Uri.parse('http://127.0.0.1:2'),
      id: 'nas-second',
    );
    await tester.tap(find.text('我的'));
    await settle(tester);
    await tester.tap(find.text('管理 NAS'));
    await settle(tester);
    expect(nasTile('第二NAS'), findsOneWidget);
    await tester.tap(nasTile('第二NAS'));
    await settle(tester);
    await settle(tester);

    expect(factory.live(first!.instance.id), isNull,
        reason: 'the session the switch left behind is closed (its '
            'HttpClient and keep-alive sockets are released)');
    expect(factory.live('nas-second'), isNotNull,
        reason: 'the target session is the one kept');
    expect(factory.liveSessions, hasLength(1));
    // A switch is NOT a logout: the first NAS stays registered and its
    // vault record is untouched.
    expect(deps.registry.byId(first.instance.id), isNotNull);
    expect(
      secure.values.keys.where(
          (k) => k == 'nas.session.v1.${first.instance.id}'),
      isNotEmpty,
      reason: 'a switch never clears the stored credentials of the NAS it '
          'leaves',
    );
    await shutdown(tester);
  });

  testWidgets(
    'remove-NAS sweeps the per-instance data directories (naslo-u20c)',
    (tester) async {
      useTallViewport(tester);
      // A registered NAS with NO live session (the vault-clear branch).
      final instance = await deps.registry.add(
        name: '孤儿NAS',
        baseUrl: Uri.parse('http://127.0.0.1:1'),
        id: 'nas-u20c',
      );
      final cleaned = <String>[];
      deps = NasloAppDependencies(
        registry: deps.registry,
        vault: deps.vault,
        sessions: deps.sessions,
        unlockGate: deps.unlockGate,
        instanceDataCleaner: (removed) async => cleaned.add(removed.id),
      );

      await tester.pumpWidget(
          NasloApp(dependencies: deps, locale: const Locale('zh')));
      await flush(tester, rounds: 4);

      expect(nasTile('孤儿NAS'), findsOneWidget);
      await tester.tap(find.byIcon(Icons.delete_outline));
      await flush(tester, rounds: 2);
      await tester.tap(find.text('确认'));
      await settle(tester);

      // The registry row is gone AND the instance's documents/cache trees
      // are swept — after removal they are unreachable forever (a re-add
      // mints a new id), so leaving them is an unbounded orphan.
      expect(cleaned, ['nas-u20c'],
          reason: 'remove-NAS must sweep the instance data directories');
      expect(deps.registry.instances, isEmpty);
      expect(instance.id, 'nas-u20c');
    },
  );
}
