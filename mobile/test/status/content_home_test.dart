/*
 * Content shell widget tests (导航改造 naslo-wq1x;原 Phase 4 content-home
 * 布局钉随长 Hub 退役) against the loopback FakeNasd over the REAL
 * transport:
 *
 *  - the shell lands on the 文件 tab: FilesTabRoot 直接解析并进入浏览
 *    (多根=内联选择,不再有内容网格);
 *  - the 照片/影音 tabs are content-plane surfaces: server library 与
 *    media home 的种子数据在各自 tab 内渲染;
 *  - the 概览卡(状态)降级到「我的」tab 但仍然活着(SSE chip + 刷新)。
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

import '../helpers/fake_nasd.dart';
import '../helpers/fake_unlock.dart';
import '../helpers/memory_registry_store.dart';

class RealHttpWidgetsBinding extends AutomatedTestWidgetsFlutterBinding {
  @override
  bool get overrideHttpClient => false;
}

void main() {
  RealHttpWidgetsBinding();

  late FakeNasd nasd;
  late NasloAppDependencies deps;
  final List<NasSessionFactory> factories = [];

  setUp(() {
    nasd = FakeNasd();
    deps = NasloAppDependencies(
      registry: NasRegistry(store: MemoryRegistryStore()),
      vault: NasCredentialVault(InMemorySecureStore()),
      sessions: () {
        final factory = NasSessionFactory(httpClientFactory: HttpClient.new);
        factories.add(factory);
        return factory;
      }(),
      unlockGate: UnlockGate(
        unlock: FakeUnlock(),
        secure: InMemorySecureStore(),
      ),
    );
  });

  void useTallViewport(WidgetTester tester) {
    tester.view.devicePixelRatio = 1.0;
    tester.view.physicalSize = const Size(800, 1400);
    addTearDown(tester.view.reset);
  }

  Future<void> flush(WidgetTester tester, {int rounds = 16}) async {
    for (var i = 0; i < rounds; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
  }

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 4; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 120)),
      );
      await flush(tester, rounds: 4);
    }
  }

  Future<void> expectEventually(
    WidgetTester tester,
    Finder finder,
    int count,
  ) async {
    for (var i = 0; i < 12; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 100)),
      );
      await flush(tester, rounds: 4);
      if (finder.evaluate().length == count) return;
    }
    fail('expected $count of $finder, saw ${finder.evaluate().length}');
  }

  void closeTransports() {
    for (final factory in factories) {
      for (final instance in deps.registry.instances) {
        factory.close(instance.id);
      }
    }
  }

  Future<void> shutdown(WidgetTester tester) async {
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    await flush(tester, rounds: 4);
    closeTransports();
    await tester.runAsync(() => nasd.sseCloseAll());
    await tester.runAsync(() => nasd.stop());
  }

  Future<void> bootToHome(WidgetTester tester) async {
    useTallViewport(tester);
    await tester.runAsync(() => nasd.start());
    await tester.pumpWidget(
        NasloApp(dependencies: deps, locale: const Locale('zh')));
    await flush(tester);

    await tester.tap(find.byIcon(Icons.add));
    await tester.pump(const Duration(milliseconds: 350));
    await flush(tester);
    final urlField =
        find.widgetWithText(TextField, '地址(如 http://192.168.1.10:8090)');
    await tester.enterText(urlField, nasd.url.toString());
    await flush(tester);
    await tester.enterText(find.widgetWithText(TextField, '名称'), '测试NAS');
    await flush(tester);
    await tester.tap(find.text('确认'));
    await tester.pump(const Duration(milliseconds: 350));
    await flush(tester);

    await tester.tap(find.widgetWithText(ListTile, '测试NAS'));
    await settle(tester);
    await tester.enterText(
        find.widgetWithText(TextField, '登录名'), 'admin');
    await tester.enterText(
        find.widgetWithText(TextField, '密码'), 'correct horse');
    await flush(tester);
    await tester.tap(find.text('登录'));
    await settle(tester);
    await settle(tester);
  }

  testWidgets('the shell lands on the files tab; the mine tab carries the '
      'live overview card; the wire never carries an apps call', (
    tester,
  ) async {
    await bootToHome(tester);

    // The shell lands on the 文件 tab: 本测试的 deps 未装配离线存储
    // resolver,入口诚实拒绝(带重试)——不是不可用的假浏览器。
    expect(find.text('内容'), findsNothing);
    await expectEventually(tester, find.text('无法访问本机存储'), 1);

    // The mine tab carries the demoted overview card, still live.
    await tester.tap(find.text('我的'));
    await settle(tester);
    expect(find.text('内容'), findsNothing);
    expect(find.text('应用'), findsNothing);
    expect(
      nasd.log.where((r) => r.path.startsWith('/api/v1/apps')),
      isEmpty,
    );

    nasd.statusView = {
      'collectedAt': '2026-01-01T12:00:00Z',
      'cpuPercent': 3.5,
      'temps': [],
      'disks': [],
    };
    await tester.tap(find.byIcon(Icons.refresh));
    await expectEventually(tester, find.text('3.5%'), 1);

    await shutdown(tester);
  });

  testWidgets('照片 opens the server photo library; 影音 opens the media '
      'home; both are content-plane calls', (tester) async {
    nasd.photoBucketRows.add({
      'timeBucket': '2026-01',
      'count': 1,
      'assets': [
        {'id': 'a-1'},
      ],
    });
    nasd.mediaHomeView = {
      'libraries': [],
      'resume': [],
      'latest': [
        {
          'id': 'm-1',
          'name': '大电影',
          'type': 'Movie',
          'isFolder': false,
          'played': false,
          'isFavorite': false,
        },
      ],
    };
    await bootToHome(tester);

    await tester.tap(find.text('照片'));
    await expectEventually(tester, find.text('2026-01 (1)'), 1);
    expect(
      nasd.log.where((r) => r.path == '/api/photos/timeline/buckets'),
      isNotEmpty,
    );

    await tester.tap(find.text('影音'));
    await expectEventually(tester, find.text('最新添加'), 1);
    expect(
      nasd.log.where((r) => r.path == '/api/media/home'),
      isNotEmpty,
    );
    expect(
      nasd.log.where((r) => !r.path.startsWith('/api/v1/') &&
          !r.path.startsWith('/api/photos') &&
          !r.path.startsWith('/api/media')),
      isEmpty,
    );

    await shutdown(tester);
  });
}
