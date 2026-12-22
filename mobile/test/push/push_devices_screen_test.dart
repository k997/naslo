/*
 * Push devices screen widget pins (naslo-0t4.5.8) against the loopback
 * FakeNasd push face (same hosting ceremony as widget_test.dart: real
 * transports under runAsync, seams doubled):
 *
 *  - the list renders the server answer (label + registration time) and
 *    NEVER renders the device token (content hygiene on the visible
 *    surface; pinned by scanning the tree for the raw token);
 *  - register without a platform token = the honest refusal message and
 *    zero wire calls;
 *  - register with a token lands the row (201 + re-read) and the local
 *    record;
 *  - deregister asks once, deletes, re-reads, and the row disappears
 *    (acceptance 1 rendered: the gone row IS the revoked association);
 *  - uncertain deregistration (204 but row still lists) surfaces the
 *    typed note and the row stays.
 */
import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/l10n/app_localizations.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/push/push_devices.dart';
import 'package:naslo_mobile/ui/status/push_devices_screen.dart';

import '../helpers/fake_nasd.dart';
import '../helpers/fake_token_source.dart';

/// A platform seam that is PRESENT but broken (no Firebase configuration,
/// denied permission, no Play services): currentToken refuses typed. The
/// honest product fact is identical to a null answer - no usable token
/// here - and the wire must never be touched.
class BrokenPlatformTokenSource implements DeviceTokenSource {
  const BrokenPlatformTokenSource();

  @override
  Future<String?> currentToken() async =>
      throw const PushPlatformFailure(
          PushPlatformFailureKind.platformUnavailable);
}

class RealHttpWidgetsBinding extends AutomatedTestWidgetsFlutterBinding {
  @override
  bool get overrideHttpClient => false;
}

void main() {
  RealHttpWidgetsBinding();

  late FakeNasd nasd;
  late NasdClient client;

  setUp(() async {
    nasd = FakeNasd();
    await nasd.start();
  });

  /// Frame flush WITHOUT network (pure UI turns).
  Future<void> flush(WidgetTester tester, {int rounds = 16}) async {
    for (var i = 0; i < rounds; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
  }

  /// Waits out a REAL loopback round trip.
  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 4; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 120)),
      );
      await flush(tester, rounds: 4);
    }
  }

  /// Bounded wait until [finder] matches under real wall-clock + frame
  /// pumps (the status_home_test precedent: a data-dependent UI after a
  /// MUTATION rides several runAsync passes; a fixed settle is racy on
  /// the pooled keep-alive connection).
  Future<void> waitUntil(WidgetTester tester, Finder finder) async {
    for (var i = 0; i < 12; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 100)),
      );
      await flush(tester, rounds: 4);
      if (finder.evaluate().isNotEmpty) return;
    }
    fail('expected $finder to appear');
  }

  /// Bounded wait until [finder] no longer matches (the re-read list has
  /// swapped under the snackbar).
  Future<void> waitUntilGone(WidgetTester tester, Finder finder) async {
    for (var i = 0; i < 12; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 100)),
      );
      await flush(tester, rounds: 4);
      if (finder.evaluate().isEmpty) return;
    }
    fail('expected $finder to disappear');
  }

  Future<PushDeviceRegistry> boot(
    WidgetTester tester, {
    DeviceTokenSource? tokens,
  }) async {
    await tester.runAsync(() async {});
    client = NasdClient.connect(nasd.url);
    await tester
        .runAsync(() => client.login(loginName: 'admin', password: 'correct horse'));
    final registry =
        PushDeviceRegistry(store: MemoryPushRegistrationStore());
    await registry.load();
    final coordinator = PushDeviceCoordinator(
      client: client,
      instanceId: 'inst-a',
      registry: registry,
      tokens: tokens ?? FakeTokenSource('fcm-token-abc'),
    );
    await tester.pumpWidget(MaterialApp(
      locale: const Locale('zh'),
      localizationsDelegates: const [
        AppLocalizations.delegate,
        GlobalMaterialLocalizations.delegate,
        GlobalWidgetsLocalizations.delegate,
        GlobalCupertinoLocalizations.delegate,
      ],
      supportedLocales: const [Locale('zh'), Locale('en')],
      home: PushDevicesScreen(coordinator: coordinator),
    ));
    await flush(tester, rounds: 4);
    return registry;
  }

  Future<void> shutdown(WidgetTester tester) async {
    client.close();
    await tester.runAsync(() => nasd.stop());
  }

  testWidgets('empty face renders the honest empty message; the raw token '
      'never appears anywhere', (tester) async {
    await boot(tester);
    await settle(tester);
    expect(find.text('此 NAS 上没有登记的推送设备。'), findsOneWidget);
    expect(find.textContaining('fcm-token-abc'), findsNothing);
    await shutdown(tester);
  });

  testWidgets('register without a platform token refuses honestly with '
      'zero wire calls', (tester) async {
    await boot(tester, tokens: const NoPlatformTokenSource());
    await settle(tester);

    await tester.tap(find.byIcon(Icons.add));
    await settle(tester);

    expect(find.text('本机没有可用的推送令牌(需官方推送通道集成,见 README 真机腿)。'),
        findsOneWidget);
    expect(
      nasd.log.where((r) =>
          r.method == 'POST' && r.path == '/api/v1/push-devices'),
      isEmpty,
    );
    expect(find.text('此 NAS 上没有登记的推送设备。'), findsOneWidget);
    await shutdown(tester);
  });

  testWidgets('a broken platform source degrades honestly with zero wire '
      'calls, not the connection-failure mislabel (naslo-qxaf)',
      (tester) async {
    await boot(tester, tokens: const BrokenPlatformTokenSource());
    await settle(tester);

    await tester.tap(find.byIcon(Icons.add));
    await settle(tester);

    // The platform absence is the SAME honest fact as a null answer: the
    // token-unavailable copy, and the server was never contacted.
    expect(find.text('本机没有可用的推送令牌(需官方推送通道集成,见 README 真机腿)。'),
        findsOneWidget);
    expect(find.text('无法连接服务器'), findsNothing);
    expect(
      nasd.log.where((r) =>
          r.method == 'POST' && r.path == '/api/v1/push-devices'),
      isEmpty,
    );
    await shutdown(tester);
  });

  testWidgets('register lands the row, the record, and never renders the '
      'token', (tester) async {
    final registry = await boot(tester);
    await settle(tester);

    await tester.tap(find.byIcon(Icons.add));
    await waitUntil(tester, find.text('已登记;服务端关联已确认。'));
    await waitUntil(tester, find.text('Naslo 移动设备'));

    expect(find.textContaining('本机'), findsOneWidget,
        reason: 'the row matches this install\'s local record');
    expect(find.textContaining('fcm-token-abc'), findsNothing);
    expect(registry.byInstance('inst-a'), isNotNull);
    expect(nasd.pushDeviceRows, hasLength(1));
    await shutdown(tester);
  });

  testWidgets('deregister asks once, deletes, and the gone row proves the '
      'revocation', (tester) async {
    await boot(tester);
    await settle(tester);

    // Seed via the wire (as a previous session would have left it), then
    // refresh so the list shows it.
    await tester.runAsync(() => client
        .pushDeviceRegister(token: 'fcm-token-abc', label: '旧手机'));
    await tester.tap(find.byIcon(Icons.refresh));
    await settle(tester);
    expect(find.text('Naslo 移动设备'), findsNothing);
    expect(find.text('旧手机'), findsOneWidget);

    await tester.tap(find.text('注销'));
    await flush(tester, rounds: 4);
    expect(find.textContaining('注销设备 旧手机?'), findsOneWidget,
        reason: 'the confirm dialog names the consequence: no more pushes');
    await tester.tap(find.text('注销').last);
    await waitUntil(tester, find.text('已注销;服务端关联已撤销。'));
    await waitUntilGone(tester, find.text('旧手机'));

    expect(nasd.pushDeviceRows, isEmpty);
    expect(find.text('旧手机'), findsNothing);
    await shutdown(tester);
  });

  testWidgets('uncertain deregistration (204, row survives) surfaces the '
      'typed note and the row stays', (tester) async {
    await boot(tester);
    await settle(tester);

    await tester.runAsync(() => client
        .pushDeviceRegister(token: 'fcm-token-abc', label: '旧手机'));
    nasd.pushDeregisterLeavesRow = true;
    await tester.tap(find.byIcon(Icons.refresh));
    await settle(tester);

    await tester.tap(find.text('注销'));
    await flush(tester, rounds: 4);
    await tester.tap(find.text('注销').last);
    await waitUntil(tester, find.text('注销结果未证实(设备仍在列表中);本地记录已保留。'));

    expect(find.text('旧手机'), findsOneWidget);
    await shutdown(tester);
  });
}
