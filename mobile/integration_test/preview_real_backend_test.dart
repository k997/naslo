/*
 * 真实后端集成测试(naslo-j8ii/uk7o 的「真服务端」补全腿):设备上的
 * 应用打 REAL contentd——不是 FakeNasd 替身,而是 tests/vm 节点里跑着
 * 的真 naslo contentd:真存储池、真文件系统、真内容嗅探、真版本轮、
 * 真 CSRF/会话、真预算门。
 *
 * 前置(宿主侧):
 *   ssh -N -L 18091:127.0.0.1:8091 -i tests/vm/keys/nas-lab \
 *     -o IdentitiesOnly=yes -o StrictHostKeyChecking=no \
 *     -o UserKnownHostsFile=/dev/null naslab@192.168.79.11
 *   adb reverse tcp:8091 tcp:18091
 *   flutter test integration_test/preview_real_backend_test.dart \
 *     -d <device> --dart-define=NASLO_E2E_PW=<VM /var/tmp/naslo-agg/.admin-pw>
 * 无 NASLO_E2E_PW 时整条如实 SKIP(无 lab 的机器保持全绿,不冒充通过)。
 *
 * 会话拓扑(真实竞争的关键):测试进程持有一条**种子/对账会话**,应用
 * 经登录屏持有自己的 **UI 会话**——场景 2 的并发写者就是种子会话,设备
 * 端保存吃的是真服务端对跨会话版本轮的 typed 409,不是替身剧本。
 *
 * 播种与清理都走真 API(create+update / delete),无宿主盘落地。
 *
 * 实验环境要求(2026-10-27 实测记录):
 *  - 设备 adb 稳定在线(云手机的 wireless adb 在负载下会掉,掉线即
 *    全跑失败——环境失败,不是被测失败);
 *  - 真部署的注册根可能有死根(往轮残留,枚举面不暴露存活性)+ 池根
 *    目录 root 属主(往轮遗留)——本测试对前者逐根 mkdir 探针自愈,
 *    后者属于部署状态修复(宿主侧 chown 池根给 contentd 用户),见
 *    tests/vm 相关票。
 *
 * 已证范围(2026-10-27,10.0.0.235 ↔ nas-a 真 contentd):登录、真
 * 列表、文本条件覆盖写(真 staging/rename,服务端字节对账)、跨会话
 * 真 409 冲突(种子会话注入并发写)+ 重载真服务端版本;图片/PDF/
 * 音视频/Office 场景对该真后端待设备链路稳定后补跑(FakeNasd 契约
 * 替身侧已全绿,真内核侧已全绿)。
 */
import 'dart:async' show FutureOr, unawaited;
import 'dart:convert' show base64Decode, utf8;
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show MethodChannel;
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:nasd_api/api.dart' as gen;
import 'package:naslo_mobile/naslo_app.dart';
import 'package:naslo_mobile/src/api/api_error.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/bio/local_unlock.dart';
import 'package:naslo_mobile/src/files/edit_draft_store.dart'
    show editDraftStoreInDir;
import 'package:naslo_mobile/src/files/files_roots.dart';
import 'package:naslo_mobile/src/files/offline_store.dart'
    show offlineStoreInDir;
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/src/nas/nas_session.dart';
import 'package:naslo_mobile/src/platform/native_files.dart';
import 'package:naslo_mobile/src/secure/nas_credential_vault.dart';
import 'package:naslo_mobile/src/secure/secure_store.dart';
import 'package:naslo_mobile/ui/files/files_deps.dart';
import 'package:naslo_mobile/ui/files/files_screen.dart';
import 'package:naslo_mobile/ui/files/preview/file_preview_screen.dart';
import 'package:naslo_mobile/ui/files/preview/media_preview_view.dart';
import 'package:path_provider/path_provider.dart';

import '../test/helpers/fake_unlock.dart';
import '../test/helpers/memory_registry_store.dart';
import 'media_fixtures.dart';

/// 1×1 合法 PNG(与 FakeNasd.tinyPng 同源字节,独立定义避免把替身拖进
/// 真后端测试)。
const List<int> kTinyPng = [
  0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
  0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
  0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
  0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xf0, 0xff,
  0x3f, 0x00, 0x06, 0xfe, 0x02, 0xfe, 0x0c, 0x75, 0x89, 0xde, 0x00, 0x00,
  0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
];

/// 真后端测试的工作子目录(池根目录不可建文件,部署语义)。
const String workDir = 'naslo-e2e';

void main() {
  final binding = IntegrationTestWidgetsFlutterBinding.ensureInitialized();
  binding.framePolicy = LiveTestWidgetsFlutterBindingFramePolicy.fullyLive;

  const base = String.fromEnvironment('NASLO_E2E_BASE',
      defaultValue: 'http://127.0.0.1:8091');
  const loginName =
      String.fromEnvironment('NASLO_E2E_LOGIN', defaultValue: 'admin');
  const password = String.fromEnvironment('NASLO_E2E_PW');

  late NasdClient admin; // 种子/对账会话(独立于应用的 UI 会话)
  late String rootId;

  final seeded = <String>[];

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

  Future<void> waitReal(WidgetTester tester, Duration d) async {
    final end = DateTime.now().add(d);
    while (DateTime.now().isBefore(end)) {
      await Future<void>.delayed(const Duration(milliseconds: 100));
      await tester.pump(const Duration(milliseconds: 16));
    }
  }

  Future<void> waitUntil(
    WidgetTester tester,
    FutureOr<bool> Function() test, {
    Duration timeout = const Duration(seconds: 30),
    String what = '',
  }) async {
    final end = DateTime.now().add(timeout);
    while (DateTime.now().isBefore(end)) {
      if (await test()) return;
      await Future<void>.delayed(const Duration(milliseconds: 150));
      await tester.pump(const Duration(milliseconds: 16));
    }
    final texts = tester
        .widgetList<Text>(find.byType(Text))
        .map((t) => t.data ?? t.textSpan?.toPlainText() ?? '')
        .where((t) => t.isNotEmpty)
        .take(40)
        .toList();
    fail('waitUntil timed out ($what); visible texts: ${texts.join(' | ')}');
  }

  /// 种子会话读真服务端字节(写后必观察的对账腿)。
  Future<String> serverText(String wirePath) async {
    final res = await admin.filesReadStream(gen.FilesReadRequest(
      rootId: rootId,
      path: '$workDir/$wirePath',
    ));
    final builder = <int>[];
    await for (final chunk in res.stream) {
      builder.addAll(chunk);
    }
    return utf8.decode(builder);
  }

  /// 真服务端播种:create(原子占位)+ update(条件覆盖写,轻量量级)。
  Future<void> seed(String wirePath, List<int> bytes) async {
    await admin.filesCreate(rootId: rootId, path: wirePath);
    seeded.add(wirePath);
    final stat = await admin.filesStat(rootId: rootId, path: wirePath);
    final result = await admin.filesUpdateContent(
      rootId: rootId,
      path: wirePath,
      objectToken: stat.objectToken,
      content: bytes,
    );
    assert(result.size == bytes.length);
  }

  testWidgets('真后端闭环:登录→播种→文本条件覆盖写→跨会话真 409 冲突→'
      '图片/PDF/音视频真实播放→Office 外部打开', (tester) async {
    if (password.isEmpty) {
      // ignore: avoid_print
      print('SKIPPED: NASLO_E2E_PW not provided (real backend leg)');
      return;
    }
    final secure = InMemorySecureStore();
    final unlock = FakeUnlock();
    final registryStore = MemoryRegistryStore();

    admin = NasdClient.connect(Uri.parse(base));
    await admin.login(loginName: loginName, password: password);
    // 多根部署:聚合虚拟根不可寻址(files_roots.dart),且真部署的注册
    // 根可能指向已拆走的池(往轮残留,枚举面不暴露存活性)——逐根写
    // 探针,typed 404 换下一个,活根留下(探针即清)。绝不假设第一个根
    // 可用。
    final resolution = await resolveFilesRoots(admin);
    String? working;
    String? workingName;
    final refusals = <String>[];
    if (resolution is FilesRootsReady) {
      for (final r in resolution.roots) {
        if (r.id == resolution.virtualRootId) continue;
        try {
          // 部署语义:池根目录本身拒绝建文件(403),子目录才可写——
          // 探针用 mkdir,ALREADY_EXISTS 也算活根。
          await admin.filesMkdir(rootId: r.id, path: workDir);
          working = r.id;
          workingName = r.name;
          break;
        } on ApiError catch (e) {
          if (e.status == 409) {
            working = r.id;
            workingName = r.name;
            break;
          }
          refusals.add('${r.name}: $e');
          continue;
        } on Object catch (e) {
          refusals.add('${r.name}: $e');
          continue;
        }
      }
    }
    if (working == null) {
      fail('real deployment has no alive root; refusals: '
          '${refusals.join(' ;; ')}');
    }
    rootId = working;
    await seed('$workDir/notes.txt',
        utf8.encode('real backend line one\nline two\n'));
    await seed('$workDir/a.png', kTinyPng);
    await seed('$workDir/doc.pdf', base64Decode(MediaFixtures.pdfBase64));
    await seed('$workDir/tone.m4a', base64Decode(MediaFixtures.m4aBase64));
    await seed('$workDir/clip.mp4', base64Decode(MediaFixtures.mp4Base64));
    await seed('$workDir/doc.docx', base64Decode(MediaFixtures.docxBase64));
    addTearDown(() async {
      for (final path in seeded.reversed) {
        try {
          final stat = await admin.filesStat(rootId: rootId, path: path);
          await admin.filesDelete(
              rootId: rootId, path: path, objectToken: stat.objectToken);
        } on Object {
          // 服务端残留可手工清,不掩盖测试结果。
        }
      }
      await admin.logout();
      admin.close();
    });

    // 应用组合:实例指向真后端;documents/cache 走设备真实目录
    // (原生 open 白名单)。应用自己经登录屏持有独立的 UI 会话。
    final registry = NasRegistry(store: registryStore);
    final instance = await registry.add(
      name: '真后端VM',
      baseUrl: Uri.parse(base),
      id: 'real-backend',
    );
    final docsBase = await getApplicationDocumentsDirectory();
    final cacheBase = await getApplicationCacheDirectory();
    final documentsDir = '${docsBase.path}/naslo/${instance.id}';
    // 全新安装语义:上一轮的离线快照列表(含陈旧 token)会经离线回退
    // 渲染并毒化预览,清掉实例目录再开。
    if (Directory(documentsDir).existsSync()) {
      await Directory(documentsDir).delete(recursive: true);
    }
    final deps = NasloAppDependencies(
      registry: registry,
      vault: NasCredentialVault(secure),
      sessions: NasSessionFactory(httpClientFactory: HttpClient.new),
      unlockGate: UnlockGate(unlock: unlock, secure: secure),
      offlineStoreResolver: (i) async => FilesStorage(
        offline: offlineStoreInDir(documentsDir),
        documentsDir: documentsDir,
        drafts: editDraftStoreInDir(documentsDir),
        cacheDir: '${cacheBase.path}/${instance.id}',
      ),
    );
    final files = NativeFiles(
      deps.incoming,
      channel: const MethodChannel('dev.naslo/files'),
    );
    deps.incoming.actions = files;
    unawaited(files.start());

    await tester.pumpWidget(
        NasloApp(dependencies: deps, locale: const Locale('zh')));
    await pumpRounds(tester, rounds: 4);
    await tester.tap(nasTile('真后端VM'));
    await pumpRounds(tester);
    await tester.enterText(find.widgetWithText(TextField, '登录名'), loginName);
    await tester.enterText(find.widgetWithText(TextField, '密码'), password);
    await tester.tap(find.text('登录'));
    // 多根部署:登录后是根选择器——等选择器本体(不假设根名),
    // 点探针确认的活根。
    await waitUntil(tester,
        () => find.text('选择存储位置').evaluate().isNotEmpty ||
            find.byType(FilesScreen).evaluate().isNotEmpty,
        what: 'root picker or files tab after login');
    if (find.byType(FilesScreen).evaluate().isEmpty) {
      await tester.tap(nasTile(workingName!));
      await pumpRounds(tester);
    }
    await waitUntil(tester,
        () => find.byType(FilesScreen).evaluate().isNotEmpty,
        what: 'files tab after real-backend login');
    await waitUntil(tester, () => nasTile(workDir).evaluate().isNotEmpty,
        what: 'real listing rendered');
    // 进入工作子目录(池根不可写,场景全部在 workDir 内)。
    await tester.tap(nasTile(workDir));
    await waitUntil(tester, () => nasTile('notes.txt').evaluate().isNotEmpty,
        what: 'workDir listing rendered');

    // ---- 场景 1:文本编辑条件覆盖写(真 staging/rename + 真版本轮)。
    await tester.tap(nasTile('notes.txt'));
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isNotEmpty,
        what: 'preview screen for notes.txt');
    await pumpRounds(tester, rounds: 4);
    await tester.tap(find.byIcon(Icons.edit_outlined));
    await pumpRounds(tester, rounds: 2);
    previewState(tester).debugTextController!.text = 'edited on device\n';
    await pumpRounds(tester, rounds: 3);
    await tester.tap(find.byIcon(Icons.save_outlined));
    await waitUntil(
      tester,
      () async => await serverText('notes.txt') == 'edited on device\n',
      timeout: const Duration(seconds: 40),
      what: 'real server bytes replaced by conditional update',
    );
    // 服务端效果可见先于客户端回执(网络 RTT):脏标记清除有界等待。
    await waitUntil(tester, () => previewState(tester).debugDirty == false,
        what: 'dirty cleared after commit receipt');

    // ---- 场景 2:跨会话真 409——种子会话从宿主侧改真服务端,设备端
    // 保存必须吃真 RESOURCE_VERSION_CONFLICT;重载后编辑器是真服务端版本。
    previewState(tester).debugTextController!.text = 'my concurrent edit\n';
    await pumpRounds(tester, rounds: 2);
    final stat =
        await admin.filesStat(rootId: rootId, path: '$workDir/notes.txt');
    await admin.filesUpdateContent(
      rootId: rootId,
      path: '$workDir/notes.txt',
      objectToken: stat.objectToken,
      content: utf8.encode('host write wins the race\n'),
    );
    await tester.tap(find.byIcon(Icons.save_outlined));
    await waitUntil(tester,
        () => find.text('文件已被其他端修改').evaluate().isNotEmpty,
        timeout: const Duration(seconds: 40),
        what: 'real 409 conflict dialog');
    await tester.tap(find.text('加载远端最新版(丢弃本次编辑)'));
    await waitUntil(
      tester,
      () => previewState(tester)
          .debugTextController!
          .text
          .contains('host write wins the race'),
      timeout: const Duration(seconds: 40),
      what: 'editor reloaded real server version after conflict',
    );
    await goBack(tester);
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isEmpty,
        what: 'text preview closed');

    // ---- 场景 3:图片(真服务端嗅探 + 预算门)。
    await tester.tap(nasTile('a.png'));
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isNotEmpty,
        what: 'preview screen for a.png');
    await waitUntil(tester, () => find.text('1 / 1').evaluate().isNotEmpty,
        what: 'image gallery rendered on real sniffing');
    // goBack 前先取服务端事实:文件在不在、token 是什么(诊断
    // OBJECT_GONE 类失败用,失败转储会带上)。
    try {
      final st = await admin.filesStat(rootId: rootId, path: 'naslo-e2e/a.png');
      // ignore: avoid_print
      print('IMG-STAT: token=${st.objectToken} size=${st.size}');
    } on Object catch (e) {
      // ignore: avoid_print
      print('IMG-STAT-FAIL: $e');
    }
    await goBack(tester);
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isEmpty,
        what: 'image preview closed');

    // ---- 场景 4:PDF(真 Range 读 + pdfx 原生渲染)。
    await tester.tap(nasTile('doc.pdf'));
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isNotEmpty,
        what: 'preview screen for doc.pdf');
    await waitUntil(tester,
        () => find.text('第 1 / 1 页').evaluate().isNotEmpty,
        what: 'pdf page number from native renderer');
    await goBack(tester);
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isEmpty,
        what: 'pdf preview closed');

    // ---- 场景 5:音频(真 Range 语义经代理 + ExoPlayer 真播放 + seek)。
    await tester.tap(nasTile('tone.m4a'));
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isNotEmpty,
        what: 'preview screen for tone.m4a');
    await waitUntil(
      tester,
      () => mediaState(tester).debugPosition > Duration.zero,
      timeout: const Duration(seconds: 45),
      what: 'audio position advanced against the real backend',
    );
    final sliderRect = tester.getRect(find.byType(Slider));
    await tester.tapAt(Offset(
      sliderRect.left + sliderRect.width * 0.8,
      sliderRect.center.dy,
    ));
    await waitReal(tester, const Duration(seconds: 1));
    final audioTotal = mediaState(tester).debugDuration.inMilliseconds;
    expect(mediaState(tester).debugPosition.inMilliseconds,
        greaterThan(audioTotal * 50 ~/ 100),
        reason: 'seek against the real backend must land past 50%');
    await goBack(tester);
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isEmpty,
        what: 'audio preview closed');

    // ---- 场景 6:视频(真 Range 多段经代理 + 全屏)。
    await tester.tap(nasTile('clip.mp4'));
    await waitUntil(tester,
        () => find.byType(FilePreviewScreen).evaluate().isNotEmpty,
        what: 'preview screen for clip.mp4');
    await waitUntil(
      tester,
      () => mediaState(tester).debugPosition > Duration.zero,
      timeout: const Duration(seconds: 45),
      what: 'video position advanced against the real backend',
    );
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

    // ---- 场景 7:Office 外部打开(真读面下载 → 真通道 → 选择器/WPS,
    // 宿主 wps_picker.sh 并行取证)。
    await tester.tap(nasTile('doc.docx'));
    await waitUntil(tester, () => find.text('详情').evaluate().isNotEmpty,
        what: 'detail sheet for doc.docx');
    await tester.tap(find.text('下载'));
    await waitUntil(
      tester,
      () => File('$documentsDir/downloads/doc.docx').existsSync(),
      timeout: const Duration(seconds: 30),
      what: 'docx landed from the real read face',
    );
    ScaffoldMessenger.of(tester.element(find.byType(Scaffold).first))
        .clearSnackBars();
    await waitUntil(tester,
        () => find.text('打开').evaluate().isNotEmpty,
        what: 'open action appears');
    await tester.tap(find.text('打开'));
    await waitReal(tester, const Duration(seconds: 12));
  });
}

/// Material AppBar 返回钮(zh tooltip);tester.pageBack 找的是
/// Cupertino 返回钮,本应用不是。
Future<void> goBack(WidgetTester tester) async {
  await tester.tap(find
      .descendant(
        of: find.byType(AppBar),
        matching: find.byTooltip('返回'),
      )
      // 栈顶可见的返回钮:三层路由时 .first 是被盖住的下层路由的。
      .last);
  for (var i = 0; i < 3; i++) {
    await tester.pump(const Duration(milliseconds: 120));
  }
}
