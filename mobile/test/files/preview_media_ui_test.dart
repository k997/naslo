/*
 * 媒体预览面板 widget 测试(naslo-6jv1):files_ui/preview_ui 同款基建
 * (真传输 + loopback 契约替身 + fake VideoPlayerPlatform 钉内核缝):
 *
 *  - 列表点击音频/视频 → 统一预览屏媒体面板(不是详情面);
 *  - 内核拿到的是 loopback lease URL(127.0.0.1 + 随机会话令牌),且
 *    DataSource 不携带任何 Cookie 头——凭据永远不进内核;
 *  - 初始化后自动播放;播放/暂停可切;进度来自内核轮询;
 *  - 视频全屏切换:AppBar 隐藏/恢复;
 *  - 无权限/不存在 → 预览屏失败态逐字呈现;
 *  - 退出预览屏:内核 dispose + 代理端口关闭(写后必观察:TCP 直连被拒)。
 */
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:video_player_platform_interface/video_player_platform_interface.dart'
    as platform_interface;
import 'package:naslo_mobile/naslo_app.dart';
import 'package:naslo_mobile/src/bio/local_unlock.dart';
import 'package:naslo_mobile/src/files/edit_draft_store.dart'
    show editDraftStoreInDir;
import 'package:naslo_mobile/src/files/offline_store.dart'
    show offlineStoreInDir;
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/src/nas/nas_session.dart';
import 'package:naslo_mobile/src/secure/nas_credential_vault.dart';
import 'package:naslo_mobile/src/secure/secure_store.dart';
import 'package:naslo_mobile/ui/files/files_deps.dart';
import 'package:naslo_mobile/ui/files/files_screen.dart';
import 'package:naslo_mobile/ui/files/preview/file_preview_screen.dart';

import '../helpers/fake_nasd.dart';
import '../helpers/fake_unlock.dart';
import '../helpers/fake_video_platform.dart';
import '../helpers/memory_registry_store.dart';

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
  late Directory storageDir;
  late FakeVideoPlayerPlatform kernel;
  final List<NasSessionFactory> factories = [];

  NasSessionFactory newFactory() {
    final factory = NasSessionFactory(httpClientFactory: HttpClient.new);
    factories.add(factory);
    return factory;
  }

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
    for (var i = 0; i < 6; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 120)),
      );
      await flush(tester, rounds: 4);
    }
  }

  Future<void> shutdown(WidgetTester tester) async {
    for (final factory in factories) {
      for (final instance in deps.registry.instances) {
        factory.close(instance.id);
      }
    }
    await tester.runAsync(() => nasd.stop());
    if (storageDir.existsSync()) {
      await tester.runAsync(() => storageDir.delete(recursive: true));
    }
  }

  Finder nasTile(String name) => find.widgetWithText(ListTile, name);

  Future<void> addNas(WidgetTester tester) async {
    await tester.tap(find.byIcon(Icons.add));
    await tester.pump(const Duration(milliseconds: 350));
    await flush(tester, rounds: 4);
    await tester.enterText(
      find.widgetWithText(TextField, '地址(如 http://192.168.1.10:8090)'),
      nasd.url.toString(),
    );
    await flush(tester, rounds: 2);
    await tester.enterText(find.widgetWithText(TextField, '名称'), '测试NAS');
    await flush(tester, rounds: 2);
    await tester.tap(find.text('确认'));
    await tester.pump(const Duration(milliseconds: 400));
    await flush(tester, rounds: 4);
  }

  Future<void> login(WidgetTester tester) async {
    await tester.tap(nasTile('测试NAS'));
    await settle(tester);
    await tester.enterText(find.widgetWithText(TextField, '登录名'), 'admin');
    await tester.enterText(
      find.widgetWithText(TextField, '密码'),
      'correct horse',
    );
    await tester.tap(find.text('登录'));
    await settle(tester);
    await tester.enterText(
      find.widgetWithText(TextField, '两步验证码(6 位)'),
      '123456',
    );
    await tester.tap(find.text('登录'));
    await settle(tester);
  }

  Future<void> openFiles(WidgetTester tester) async {
    final resolved = find.byType(FilesScreen);
    for (var i = 0; i < 40; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 120)),
      );
      await flush(tester, rounds: 4);
      if (resolved.evaluate().isNotEmpty) return;
    }
    fail('files tab never resolved');
  }

  Future<void> bootAndLogin(
    WidgetTester tester, {
    Map<String, List<int>> files = const {},
  }) async {
    await tester.runAsync(() async {});
    await tester.runAsync(() => nasd.start());
    for (final e in files.entries) {
      nasd.seedFile(e.key, e.value);
    }
    useTallViewport(tester);
    await tester.pumpWidget(
      NasloApp(dependencies: deps, locale: const Locale('zh')),
    );
    await flush(tester, rounds: 4);
    await addNas(tester);
    await login(tester);
    await openFiles(tester);
  }

  Future<FilePreviewScreen?> openedPreview(WidgetTester tester) async {
    for (var i = 0; i < 20; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 120)),
      );
      await flush(tester, rounds: 4);
      final finder = find.byType(FilePreviewScreen);
      if (finder.evaluate().isNotEmpty) {
        return finder.first.evaluate().first.widget as FilePreviewScreen;
      }
    }
    return null;
  }

  setUp(() {
    nasd = FakeNasd(totpEnrolled: true);
    registryStore = MemoryRegistryStore();
    secure = InMemorySecureStore();
    unlock = FakeUnlock();
    kernel = FakeVideoPlayerPlatform();
    platform_interface.VideoPlayerPlatform.instance = kernel;
    storageDir = Directory.systemTemp.createTempSync('naslo-media-ui');
    deps = NasloAppDependencies(
      registry: NasRegistry(store: registryStore),
      vault: NasCredentialVault(secure),
      sessions: newFactory(),
      unlockGate: UnlockGate(unlock: unlock, secure: secure),
      offlineStoreResolver: (instance) async => FilesStorage(
        offline: offlineStoreInDir(storageDir.path),
        documentsDir: storageDir.path,
        drafts: editDraftStoreInDir(storageDir.path),
        cacheDir: '${storageDir.path}/cache',
      ),
    );
  });

  tearDown(() {
    platform_interface.VideoPlayerPlatform.instance =
        FakeVideoPlayerPlatform();
  });

  FilePreviewScreenState? previewStateOf(WidgetTester tester) {
    final finder = find.byType(FilePreviewScreen);
    if (finder.evaluate().isEmpty) return null;
    return tester.state<FilePreviewScreenState>(finder.first);
  }

  /// 写后必观察:端口必须真的关了(TCP 直连被拒)。
  Future<void> expectPortClosed(WidgetTester tester, int port) async {
    Object? last;
    for (var i = 0; i < 10; i++) {
      await tester.runAsync(() async {
        try {
          final socket = await Socket.connect(
            InternetAddress.loopbackIPv4,
            port,
            timeout: const Duration(milliseconds: 300),
          );
          socket.destroy();
          last = null;
        } on Object catch (e) {
          last = e;
        }
      });
      if (last != null) break;
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 100)),
      );
    }
    expect(last, isNotNull, reason: 'proxy port $port must refuse connections');
  }

  testWidgets('音频:点击进媒体面板,内核拿 loopback lease URL 且零凭据头,'
      '自动播放、暂停可切', (tester) async {
    await bootAndLogin(
      tester,
      files: {
        // 内容不是真 mp3 也无妨:fake 内核不解码,代理只搬运字节。
        'song.mp3': List<int>.generate(4096, (i) => i & 0xFF),
      },
    );

    await tester.tap(nasTile('song.mp3'));
    final preview = await openedPreview(tester);
    expect(preview, isNotNull, reason: 'audio opens the preview screen');
    await settle(tester);

    // 内核收到唯一 DataSource:loopback + lease 令牌路径,零凭据头。
    expect(kernel.created, hasLength(1));
    final sourceUri = Uri.parse(kernel.created.single.uri!);
    expect(sourceUri.host, '127.0.0.1');
    expect(
      RegExp(r'^/[0-9a-f]{32}/content$').hasMatch(sourceUri.path),
      isTrue,
      reason: 'lease token must be a per-session random path segment',
    );
    expect(kernel.created.single.httpHeaders, isEmpty,
        reason: 'the kernel never sees session credentials');
    // 初始化后自动播放。
    expect(kernel.calls, contains('play'));

    // 暂停/继续:控制条是普通 widget,直接点。
    await tester.tap(find.byIcon(Icons.pause));
    await settle(tester);
    expect(kernel.calls, contains('pause'));
    await tester.tap(find.byIcon(Icons.play_arrow));
    await settle(tester);
    expect(kernel.calls.where((c) => c == 'play'), hasLength(2));

    // 音频没有画面,也没有全屏按钮。
    expect(find.byIcon(Icons.fullscreen), findsNothing);

    // 退出预览屏:内核 dispose + 代理端口关闭(写后必观察)。
    final proxy = previewStateOf(tester)!.debugMediaProxy!;
    final port = proxy.port;
    expect(proxy.isClosed, isFalse);
    await tester.tap(find.byTooltip('返回'));
    // 退场动画在假时钟上走(位置轮询 Timer 会一直排程,pumpAndSettle
    // 永不收敛):固定轮数泵到动画走完。
    for (var i = 0; i < 20; i++) {
      await tester.pump(const Duration(milliseconds: 50));
    }
    await settle(tester);
    expect(find.byType(FilePreviewScreen), findsNothing);
    expect(proxy.isClosed, isTrue, reason: 'screen dispose closes the proxy');
    expect(kernel.calls, contains('dispose'),
        reason: 'leaving the pane releases the kernel');
    await expectPortClosed(tester, port);

    await shutdown(tester);
  });

  testWidgets('视频:全屏切换隐藏/恢复 AppBar,画面随内核初始化出现',
      (tester) async {
    await bootAndLogin(
      tester,
      files: {
        'clip.mp4': List<int>.generate(4096, (i) => i & 0xFF),
      },
    );

    await tester.tap(nasTile('clip.mp4'));
    final preview = await openedPreview(tester);
    expect(preview, isNotNull);
    await settle(tester);
    expect(kernel.created, hasLength(1));
    expect(Uri.parse(kernel.created.single.uri!).host, '127.0.0.1');

    // 视频面板有全屏按钮;进入全屏后 AppBar 消失。
    expect(find.byIcon(Icons.fullscreen), findsOneWidget);
    await tester.tap(find.byIcon(Icons.fullscreen));
    await settle(tester);
    expect(find.byType(AppBar), findsNothing,
        reason: 'fullscreen hides the app bar');
    await tester.tap(find.byIcon(Icons.fullscreen_exit));
    await settle(tester);
    expect(find.byType(AppBar), findsOneWidget);

    // 系统返回在全屏态先退全屏,不退出预览屏(全屏态 AppBar 已隐藏,
    // 只能走系统返回腿:handlePopRoute → PopScope 的 onPopInvoked)。
    await tester.binding.handlePopRoute();
    await settle(tester);
    expect(find.byType(FilePreviewScreen), findsOneWidget);
    expect(find.byType(AppBar), findsOneWidget);

    await shutdown(tester);
  });

  testWidgets('无权限/不存在:预览屏失败态逐字呈现,不起内核', (tester) async {
    await bootAndLogin(
      tester,
      files: {'song.mp3': List<int>.generate(64, (i) => i)},
    );

    nasd.refuseNextStatWith(404, 'NOT_FOUND', 'files: no such object');
    await tester.tap(nasTile('song.mp3'));
    await openedPreview(tester);
    await settle(tester);

    // typed 拒绝逐字(formatRefusal 模式),内核从未被创建。
    expect(find.textContaining('服务器拒绝 NOT_FOUND'), findsOneWidget);
    expect(find.textContaining('files: no such object'), findsOneWidget);
    expect(kernel.created, isEmpty);

    await shutdown(tester);
  });
}
