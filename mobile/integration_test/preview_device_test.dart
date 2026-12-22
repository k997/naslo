/*
 * 真机集成测试(naslo-j8ii/naslo-uk7o 设备腿):在真实 Android 设备上,
 * 以真实内核跑 P0+P1 预览闭环——宿主 widget 测试用 fake 平台缝替代的
 * 那一半,这里全部是真的:
 *
 *   - 真实 Gradle 构建 + 插件落机(pdfx PdfRenderer / video_player
 *     ExoPlayer / re_editor / path_provider 真实目录);
 *   - 真实解码:ExoPlayer 播 mp4/m4a 且位置真实推进;
 *     PdfRenderer 打开真实 PDF 并报出页数;
 *   - 真实设备文件 IO:文本编辑保存回写(条件覆盖写)+ 服务器字节对账;
 *   - 真实 loopback 代理:ExoPlayer 经 MediaStreamProxy 消费 POST 读面。
 *
 * 结构纪律:integration binding 的每个 testWidgets 都会拆整棵树——这里
 * 单条大测试承载全部场景(一次引导登录,场景顺序执行),等待失败时
 * 转储当前界面文本以便远程诊断。
 *
 * Nasd 契约替身(FakeNasd)在测试进程内起 loopback——与 nasd 真服务端
 * 的差异(实现保真度)由宿主侧缝测与 Go 侧测试覆盖,这里钉的是
 * 「客户端 + 真内核 + 真设备」这一层。
 *
 * 运行:flutter test integration_test/preview_device_test.dart -d <device>
 * (不进 `flutter test` 全量:宿主机器无设备时必须保持全绿。)
 */
import 'dart:async' show unawaited;
import 'dart:convert' show base64Decode, utf8;
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:flutter/services.dart' show MethodChannel;
import 'package:naslo_mobile/naslo_app.dart';
import 'package:naslo_mobile/src/platform/native_files.dart';
import 'package:naslo_mobile/src/bio/local_unlock.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/src/nas/nas_session.dart';
import 'package:naslo_mobile/src/secure/nas_credential_vault.dart';
import 'package:naslo_mobile/src/secure/secure_store.dart';
import 'package:path_provider/path_provider.dart';
import 'package:naslo_mobile/src/files/edit_draft_store.dart'
    show editDraftStoreInDir;
import 'package:naslo_mobile/src/files/offline_store.dart'
    show offlineStoreInDir;
import 'package:naslo_mobile/ui/files/files_deps.dart';
import 'package:naslo_mobile/ui/files/files_screen.dart';
import 'package:naslo_mobile/ui/files/preview/file_preview_screen.dart';
import 'package:naslo_mobile/ui/files/preview/media_preview_view.dart';
import 'package:re_editor/re_editor.dart';

import '../test/helpers/fake_nasd.dart';
import '../test/helpers/fake_unlock.dart';
import '../test/helpers/memory_registry_store.dart';
import 'media_fixtures.dart';

void main() {
  final binding = IntegrationTestWidgetsFlutterBinding.ensureInitialized();
  binding.framePolicy = LiveTestWidgetsFlutterBindingFramePolicy.fullyLive;

  late FakeNasd nasd;
  late NasloAppDependencies deps;
  late MemoryRegistryStore registryStore;
  late InMemorySecureStore secure;
  late FakeUnlock unlock;
  late Directory storageDir;
  final List<NasSessionFactory> factories = [];

  NasSessionFactory newFactory() {
    final factory = NasSessionFactory(httpClientFactory: HttpClient.new);
    factories.add(factory);
    return factory;
  }

  Finder nasTile(String name) => find.widgetWithText(ListTile, name);

  FilePreviewScreenState previewState(WidgetTester tester) =>
      tester.state<FilePreviewScreenState>(find.byType(FilePreviewScreen));
  MediaPreviewPaneState mediaState(WidgetTester tester) =>
      tester.state<MediaPreviewPaneState>(find.byType(MediaPreviewPane));

  Future<void> pumpRounds(WidgetTester tester, {int rounds = 6}) async {
    for (var i = 0; i < rounds; i++) {
      await tester.pump(const Duration(milliseconds: 120));
    }
  }

  /// Material AppBar 返回钮(zh tooltip);tester.pageBack 找的是
  /// Cupertino 返回钮,本应用不是。
  Future<void> goBack(WidgetTester tester) async {
    await tester.tap(find.byTooltip('返回'));
    await pumpRounds(tester, rounds: 3);
  }
  Future<void> waitReal(WidgetTester tester, Duration d) async {
    final end = DateTime.now().add(d);
    while (DateTime.now().isBefore(end)) {
      await Future<void>.delayed(const Duration(milliseconds: 100));
      await tester.pump(const Duration(milliseconds: 16));
    }
  }

  Future<void> waitUntil(
    WidgetTester tester,
    bool Function() test, {
    Duration timeout = const Duration(seconds: 30),
    String what = '',
  }) async {
    final end = DateTime.now().add(timeout);
    while (DateTime.now().isBefore(end)) {
      if (test()) return;
      await Future<void>.delayed(const Duration(milliseconds: 150));
      await tester.pump(const Duration(milliseconds: 16));
    }
    // 诊断转储:等待失败时把当前界面文本带出来(无证据不归因)。
    final texts = tester
        .widgetList<Text>(find.byType(Text))
        .map((t) => t.data ?? t.textSpan?.toPlainText() ?? '')
        .where((t) => t.isNotEmpty)
        .take(40)
        .toList();
    fail('waitUntil timed out ($what); visible texts: ${texts.join(' | ')}');
  }

  testWidgets('真机闭环:登录→文本编辑保存→图片/PDF→音视频→Office 外部打开',
      (tester) async {
    nasd = FakeNasd(totpEnrolled: true);
    registryStore = MemoryRegistryStore();
    secure = InMemorySecureStore();
    unlock = FakeUnlock();
    await nasd.start();
    nasd.seedFile('notes.txt', utf8.encode('device line one\nsecond line\n'));
    nasd.seedFile('a.png', FakeNasd.tinyPng);
    nasd.seedFile('b.png', FakeNasd.tinyPng);
    nasd.seedFile('doc.pdf', base64Decode(MediaFixtures.pdfBase64));
    nasd.seedFile('tone.m4a', base64Decode(MediaFixtures.m4aBase64));
    nasd.seedFile('clip.mp4', base64Decode(MediaFixtures.mp4Base64));
    nasd.seedFile('doc.docx', base64Decode(MediaFixtures.docxBase64));
    // 预播种已知 id 的实例:documentsDir 必须走生产等价目录(真
    // path_provider 解析)——原生 open 通道只放行
    // <documents>/naslo/<instanceId>/downloads 下的文件(安全白名单),
    // 测试临时目录的下载会被原生侧如实拒绝,chooser 永远不会发出。
    final registry = NasRegistry(store: registryStore);
    final instance = await registry.add(
      name: '测试NAS',
      baseUrl: nasd.url,
      id: 'device-test',
    );
    final docsBase = await getApplicationDocumentsDirectory();
    final cacheBase = await getApplicationCacheDirectory();
    final documentsDir = '${docsBase.path}/naslo/${instance.id}';
    storageDir = Directory(documentsDir);
    deps = NasloAppDependencies(
      registry: registry,
      vault: NasCredentialVault(secure),
      sessions: newFactory(),
      unlockGate: UnlockGate(unlock: unlock, secure: secure),
      offlineStoreResolver: (i) async => FilesStorage(
        offline: offlineStoreInDir(documentsDir),
        documentsDir: documentsDir,
        drafts: editDraftStoreInDir(documentsDir),
        cacheDir: '${cacheBase.path}/${instance.id}',
      ),
    );
    // Office 外部打开腿的真实通道绑定:与生产 main() 逐字同款——
    // 集成测试不经真 main(),此缝不补则 incoming.actions 恒空,
    // 详情面「打开」永不出现。
    final files = NativeFiles(
      deps.incoming,
      channel: const MethodChannel('dev.naslo/files'),
    );
    deps.incoming.actions = files;
    unawaited(files.start());
    addTearDown(() async {
      for (final factory in factories) {
        for (final instance in deps.registry.instances) {
          factory.close(instance.id);
        }
      }
      await nasd.stop();
      if (storageDir.existsSync()) {
        await storageDir.delete(recursive: true);
      }
    });

    await tester.pumpWidget(
        NasloApp(dependencies: deps, locale: const Locale('zh')));
    await pumpRounds(tester, rounds: 4);

    // ---- 引导:登录(口令 + TOTP);实例已预播种,磁贴直接在列。
    await tester.tap(nasTile('测试NAS'));
    await pumpRounds(tester);
    await tester.enterText(find.widgetWithText(TextField, '登录名'), 'admin');
    await tester.enterText(
        find.widgetWithText(TextField, '密码'), 'correct horse');
    await tester.tap(find.text('登录'));
    await pumpRounds(tester);
    await tester.enterText(
        find.widgetWithText(TextField, '两步验证码(6 位)'), '123456');
    await tester.tap(find.text('登录'));
    await waitUntil(tester,
        () => find.byType(FilesScreen).evaluate().isNotEmpty,
        what: 'files tab after login');
    await waitUntil(tester,
        () => nasTile('notes.txt').evaluate().isNotEmpty,
        what: 'root listing rendered');

    // ---- 场景 1:文本编辑条件覆盖写(设备 IO + 真实网络)。
    await tester.tap(nasTile('notes.txt'));
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isNotEmpty,
        what: 'preview screen for notes.txt');
    await pumpRounds(tester, rounds: 4);
    expect(previewState(tester).debugTextController!.text,
        'device line one\nsecond line\n');
    await tester.tap(find.byIcon(Icons.edit_outlined));
    await pumpRounds(tester, rounds: 2);

    // 软键盘 IME 真实往返(naslo-j8ii):点编辑器聚焦(系统 IME 弹出),
    // 宿主脚本看到 IME-MARKER 后经 adb input text 走真输入法注入,
    // 文本必须经真实 IME 通道到达编辑器(enterText 走的是测试缝,不算)。
    final editorRect = tester.getRect(find.byType(CodeEditor));
    await tester.tapAt(Offset(
      editorRect.left + 60,
      editorRect.top + 40,
    ));
    // ignore: avoid_print
    print('IME-MARKER: editor focused, awaiting adb input text');
    await waitUntil(
      tester,
      () => previewState(tester)
          .debugTextController!
          .text
          .contains('imecheck'),
      timeout: const Duration(seconds: 40),
      what: 'real-IME typed text reached the editor',
    );

    previewState(tester).debugTextController!.text = 'edited on device\n';
    // 脏标记经监听器 setState 后保存钮才启用:先推进帧再点。
    await pumpRounds(tester, rounds: 3);
    await tester.tap(find.byIcon(Icons.save_outlined));
    await waitUntil(
      tester,
      () =>
          utf8.decode(nasd.fileBytes('notes.txt')!) == 'edited on device\n',
      what: 'server bytes replaced by conditional update',
    );
    expect(previewState(tester).debugDirty, isFalse);
    // 「已保存」snack 浮在底部控制条上,4 秒时限与后续场景速度竞态:
    // 测试显式清掉自己注入的噪声,后续场景的点按不再被遮。
    ScaffoldMessenger.of(tester.element(find.byType(Scaffold).first))
        .clearSnackBars();
    await goBack(tester);
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isEmpty,
        what: 'preview closed after text save');

    // ---- 场景 2:图片画廊(真实 Image 解码 + 滑动手势切换)。
    await tester.tap(nasTile('a.png'));
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isNotEmpty,
        what: 'preview screen for a.png');
    await waitUntil(tester, () => find.text('1 / 2').evaluate().isNotEmpty,
        what: 'image gallery rendered');
    // 真实滑动手势:左滑切到第二张(真机手势腿的自动化钉测)。
    await tester.drag(find.byType(PageView), const Offset(-400, 0));
    await waitUntil(tester, () => find.text('2 / 2').evaluate().isNotEmpty,
        what: 'swipe advances gallery page');
    await goBack(tester);
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isEmpty,
        what: 'image preview closed');

    // ---- 场景 3:PDF(pdfx 原生 PdfRenderer,版本寻址缓存落设备盘)。
    await tester.tap(nasTile('doc.pdf'));
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isNotEmpty,
        what: 'preview screen for doc.pdf');
    await waitUntil(tester,
        () => find.text('第 1 / 1 页').evaluate().isNotEmpty,
        what: 'pdf page number rendered by native renderer');
    await goBack(tester);
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isEmpty,
        what: 'pdf preview closed');

    // ---- 场景 4:音频(ExoPlayer 经 loopback 代理真实播放,位置推进)。
    await tester.tap(nasTile('tone.m4a'));
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isNotEmpty,
        what: 'preview screen for tone.m4a');
    await waitUntil(
      tester,
      () => mediaState(tester).debugPosition > Duration.zero,
      timeout: const Duration(seconds: 45),
      what: 'audio position advanced via ExoPlayer+proxy',
    );
    final audioAt = mediaState(tester).debugPosition;
    await waitReal(tester, const Duration(seconds: 1));
    expect(mediaState(tester).debugPosition, greaterThan(audioAt),
        reason: 'ExoPlayer must actually advance through the proxy stream');
    // seek 显式钉测(naslo-uk7o):点进度条 ~80% 处,内核位置真实跳变
    // (seek 触发内核按新偏移重发 Range 经代理,位置落进目标区间)。
    final sliderRect = tester.getRect(find.byType(Slider));
    await tester.tapAt(Offset(
      sliderRect.left + sliderRect.width * 0.8,
      sliderRect.center.dy,
    ));
    await waitReal(tester, const Duration(seconds: 1));
    final audioTotal = mediaState(tester).debugDuration.inMilliseconds;
    final seeked = mediaState(tester).debugPosition.inMilliseconds;
    expect(seeked, greaterThan(audioTotal * 50 ~/ 100),
        reason: 'seek to ~80% must land the kernel position past 50% '
            '(seeked=$seeked ms of $audioTotal ms)');
    await goBack(tester);
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isEmpty,
        what: 'audio preview closed');

    // ---- 场景 5:视频(画面 + 全屏切换,退出恢复 AppBar)。
    await tester.tap(nasTile('clip.mp4'));
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isNotEmpty,
        what: 'preview screen for clip.mp4');
    await waitUntil(
      tester,
      () => mediaState(tester).debugPosition > Duration.zero,
      timeout: const Duration(seconds: 45),
      what: 'video position advanced via ExoPlayer+proxy',
    );
    // 全屏切换在真机上有旋转/重建的过渡:按真实状态翻转有界等待,
    // 不假设固定帧数(图标翻到 fullscreen_exit = 面板状态已翻转)。
    await tester.tap(find.byIcon(Icons.fullscreen));
    await waitUntil(tester,
        () => find.byIcon(Icons.fullscreen_exit).evaluate().isNotEmpty,
        what: 'fullscreen state flipped');
    await waitUntil(tester, () => find.byType(AppBar).evaluate().isEmpty,
        what: 'fullscreen hides app bar');
    await tester.tap(find.byIcon(Icons.fullscreen_exit));
    await waitUntil(tester,
        () => find.byIcon(Icons.fullscreen).evaluate().isNotEmpty,
        what: 'fullscreen state restored');
    await waitUntil(tester,
        () => find.byType(AppBar).evaluate().isNotEmpty,
        what: 'exit restores app bar');
    await goBack(tester);
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isEmpty,
        what: 'video preview closed');

    // ---- 场景 6:Office 外部打开(真 WPS 在机):office 类不走预览屏,
    // 详情面 下载 → 设备 downloads 落盘 → 打开 → FileProvider+ACTION_VIEW
    // 走系统选择器(WPS 由宿主侧 uiautomator 点选,dumpsys 取前台证据)。
    await tester.tap(nasTile('doc.docx'));
    await waitUntil(tester, () => find.text('详情').evaluate().isNotEmpty,
        what: 'detail sheet for doc.docx');
    await tester.tap(find.text('下载'));
    await waitUntil(
      tester,
      () => File('${storageDir.path}/downloads/doc.docx').existsSync(),
      timeout: const Duration(seconds: 30),
      what: 'docx landed in device downloads',
    );
    // 「已下载到…」snack 会盖住「打开」钮(hit-test 未命中,tap 静默
    // 落空):清掉再点,点按必须真实落进按钮。
    ScaffoldMessenger.of(tester.element(find.byType(Scaffold).first))
        .clearSnackBars();
    await waitUntil(tester,
        () => find.text('打开').evaluate().isNotEmpty,
        what: 'open action appears after download');
    await tester.tap(find.text('打开'));
    // present() 走真实平台通道,chooser 由宿主轮询器取证(uiautomator
    // 点选 WPS + dumpsys 前台);这里保持进程存活给取证留窗口。
    await waitReal(tester, const Duration(seconds: 12));
  });
}
