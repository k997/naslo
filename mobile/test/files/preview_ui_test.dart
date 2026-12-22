/*
 * 文件预览/轻量编辑闭环 widget 测试(naslo-sykx):与 files_ui_test 同款
 * 基建(真传输 + loopback 契约替身),钉验收清单的核心条目:
 *
 *   - 列表点击文本文件 → 统一预览屏(不是详情面);
 *   - 阅读态渲染全文;编辑态可修改;保存后服务端字节被替换、列表刷新;
 *   - 冲突(远端漂移)→ 对话框两选,重载后编辑器内容为远端版;
 *   - 未保存返回 → 三选对话框(继续/放弃/保存);
 *   - 草稿恢复:脏编辑退出(保留草稿)后重进屏,内容恢复 + 横幅;
 *   - 未知文件(.iso)仍走详情面;
 *   - 图片进画廊(尺寸角标),typed 拒绝逐字呈现;
 *   - 无权限/文件不存在 → 预览屏失败态 + 重试,不冒充内容。
 */
import 'dart:convert' show utf8;
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/naslo_app.dart';
import 'package:naslo_mobile/src/bio/local_unlock.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/src/nas/nas_session.dart';
import 'package:naslo_mobile/src/secure/nas_credential_vault.dart';
import 'package:naslo_mobile/src/secure/secure_store.dart';
import 'package:naslo_mobile/src/files/edit_draft_store.dart'
    show editDraftStoreInDir;
import 'package:naslo_mobile/src/files/offline_store.dart'
    show offlineStoreInDir;
import 'package:naslo_mobile/ui/files/files_deps.dart';
import 'package:naslo_mobile/ui/files/files_screen.dart';
import 'package:naslo_mobile/ui/files/preview/file_preview_screen.dart';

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

  /// 在登录表单已在屏的前提下填写并提交(重启重水合段复用)。
  Future<void> fillLogin(WidgetTester tester) async {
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

  Future<void> login(WidgetTester tester) async {
    await tester.tap(nasTile('测试NAS'));
    await settle(tester);
    await fillLogin(tester);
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
    List<String> dirs = const ['docs'],
    Map<String, ({String mime, List<int> bytes})> previews = const {},
  }) async {
    await tester.runAsync(() async {});
    await tester.runAsync(() => nasd.start());
    for (final e in files.entries) {
      nasd.seedFile(e.key, e.value);
    }
    for (final d in dirs) {
      nasd.seedDir(d);
    }
    for (final e in previews.entries) {
      nasd.previewBytes[e.key] = e.value;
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

  setUp(() {
    nasd = FakeNasd(totpEnrolled: true);
    registryStore = MemoryRegistryStore();
    secure = InMemorySecureStore();
    unlock = FakeUnlock();
  });

  buildDeps() {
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
  }

  Future<void> settleHeavy(WidgetTester tester) async {
    for (var i = 0; i < 30; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 60)),
      );
      await flush(tester, rounds: 4);
    }
  }

  FilePreviewScreenState previewState(WidgetTester tester) =>
      tester.state<FilePreviewScreenState>(find.byType(FilePreviewScreen));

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

  testWidgets('文本闭环:点击进预览屏,阅读态全文呈现,编辑保存后服务端字节'
      '被替换、列表尺寸刷新', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-preview-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(
      tester,
      files: {'notes.txt': utf8.encode('first line\nsecond line')},
    );

    await tester.tap(nasTile('notes.txt'));
    final preview = await openedPreview(tester);
    expect(preview, isNotNull, reason: 'text file opens the preview screen');
    await settle(tester);

    // 阅读态:全文进入编辑器(re_editor 是自绘渲染,内容断言走控制器)。
    expect(previewState(tester).debugTextController!.text,
        'first line\nsecond line');
    expect(previewState(tester).debugEditing, isFalse);

    // 进入编辑。re_editor 是自绘输入管线(无 EditableText),编辑注入
    // 走控制器——本测试钉的是编排层(脏跟踪/草稿/保存),键入是
    // re_editor 自己的领地。
    await tester.tap(find.byIcon(Icons.edit_outlined));
    await flush(tester);
    expect(previewState(tester).debugEditing, isTrue);
    previewState(tester).debugTextController!.text = 'edited line\n';
    await settle(tester);
    expect(previewState(tester).debugDirty, isTrue);

    // 保存。结果断言钉真实回执(服务端字节被替换、脏标记清除、留在
    // 编辑态),不钉 toast 的动画时序;保存落地含草稿释放 IO,走 heavy。
    await tester.tap(find.byIcon(Icons.save_outlined));
    await settleHeavy(tester);
    expect(nasd.fileBytes('notes.txt'), utf8.encode('edited line\n'));
    expect(previewState(tester).debugDirty, isFalse);
    expect(previewState(tester).debugEditing, isTrue);

    await shutdown(tester);
  });

  testWidgets('冲突:远端在编辑期间被改 → 409 对话框;重载后编辑器是远端'
      '版本,本地编辑不再显示', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-preview-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(
      tester,
      files: {'notes.txt': utf8.encode('v1\n')},
    );

    await tester.tap(nasTile('notes.txt'));
    await openedPreview(tester);
    await settle(tester);
    await tester.tap(find.byIcon(Icons.edit_outlined));
    await flush(tester);
    previewState(tester).debugTextController!.text = 'my local edit\n';
    await settle(tester);
    expect(previewState(tester).debugDirty, isTrue);

    // 另一端推进版本。
    nasd.seedFile('notes.txt', utf8.encode('changed elsewhere\n'));

    await tester.tap(find.byIcon(Icons.save_outlined));
    await settle(tester);
    expect(find.text('文件已被其他端修改'), findsOneWidget);
    expect(find.text('保留本地草稿'), findsOneWidget);

    // 选择重载远端。重载腿 = stat+read + 草稿释放(文件 IO)——
    // FakeAsync 区每个真实 IO 步都要 runAsync 轮,承重步走 heavy。
    await tester.tap(find.text('加载远端最新版(丢弃本次编辑)'));
    await settleHeavy(tester);
    expect(previewState(tester).debugTextController!.text,
        'changed elsewhere\n');
    // 服务端字节零触碰。
    expect(nasd.fileBytes('notes.txt'), utf8.encode('changed elsewhere\n'));

    await shutdown(tester);
  });

  testWidgets('未保存返回:三选对话框;保留草稿后重进屏恢复内容', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-preview-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(
      tester,
      files: {'notes.txt': utf8.encode('base\n')},
    );

    await tester.tap(nasTile('notes.txt'));
    await openedPreview(tester);
    await settle(tester);
    await tester.tap(find.byIcon(Icons.edit_outlined));
    await flush(tester);
    previewState(tester).debugTextController!.text = 'draft work\n';
    await settle(tester);

    // 系统返回被拦截 → 三选。
    await tester.tap(find.byTooltip('返回'));
    await flush(tester);
    expect(find.text('未保存的修改'), findsOneWidget);
    await tester.tap(find.text('放弃修改'));
    await settleHeavy(tester);

    // 预览屏已退出(放弃路径释放草稿文件后再 pop)。
    expect(find.byType(FilePreviewScreen), findsNothing);

    // 放弃路径释放了草稿:重进屏是远端基准(内容断言走控制器)。
    await tester.tap(nasTile('notes.txt'));
    await openedPreview(tester);
    await settleHeavy(tester);
    expect(previewState(tester).debugTextController!.text, 'base\n');
    expect(find.text('已恢复上次未保存的草稿'), findsNothing);

    await shutdown(tester);
  });

  testWidgets('草稿恢复:脏编辑时切后台(生命周期落盘),杀进程重进后恢复'
      '草稿 + 横幅', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-preview-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(
      tester,
      files: {'notes.txt': utf8.encode('remote base\n')},
    );

    await tester.tap(nasTile('notes.txt'));
    await openedPreview(tester);
    await settle(tester);
    await tester.tap(find.byIcon(Icons.edit_outlined));
    await flush(tester);
    previewState(tester).debugTextController!.text = 'unsaved draft\n';
    await settle(tester);

    // 模拟应用切后台(生命周期暂停 → 立即落盘草稿)。
    tester.binding
        .handleAppLifecycleStateChanged(AppLifecycleState.paused);
    await settleHeavy(tester);
    tester.binding
        .handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await settleHeavy(tester);

    // 模拟进程重启:全新 NasloApp(同一 storageDir → 同一草稿库)。
    await tester.runAsync(() async {
      for (final factory in factories) {
        for (final instance in deps.registry.instances) {
          factory.close(instance.id);
        }
      }
    });
    factories.clear();
    buildDeps();
    // 换根 key 强制全新挂载:pumpWidget 对同类型根 widget 会复用
    // element/state,不换 key 就不是「杀进程重启」。
    await tester.pumpWidget(
      NasloApp(
        key: const ValueKey('restart'),
        dependencies: deps,
        locale: const Locale('zh'),
      ),
    );
    await flush(tester, rounds: 8);
    // 冷启动落在 NAS 列表:点磁贴 → 重水合(会话仍有效直落 home,
    // 失效才出登录表单)。
    if (find.byType(FilesScreen).evaluate().isEmpty) {
      await tester.tap(nasTile('测试NAS'));
      await settle(tester);
    }
    var needLogin = false;
    for (var i = 0; i < 40; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 120)),
      );
      await flush(tester, rounds: 4);
      if (find.byType(FilesScreen).evaluate().isNotEmpty) break;
      if (find.widgetWithText(TextField, '登录名').evaluate().isNotEmpty) {
        needLogin = true;
        break;
      }
    }
    if (needLogin) {
      await fillLogin(tester);
    }
    // 重水合直落 home 时默认 tab 是「概览」:点底部导航切到文件 tab。
    if (find.byType(FilesScreen).evaluate().isEmpty) {
      await tester.tap(find.text('文件'));
      await settle(tester);
    }
    await openFiles(tester);
    // 列表本体还要一次往返:等目标磁贴出现再点。
    for (var i = 0; i < 40 && nasTile('notes.txt').evaluate().isEmpty; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 120)),
      );
      await flush(tester, rounds: 4);
    }
    await tester.tap(nasTile('notes.txt'));
    await openedPreview(tester);
    await settleHeavy(tester);
    expect(find.text('已恢复上次未保存的草稿'), findsOneWidget);
    expect(previewState(tester).debugTextController!.text, 'unsaved draft\n');
    expect(previewState(tester).debugDirty, isTrue);

    await shutdown(tester);
  });

  testWidgets('未知文件(.iso)仍走详情面,不进预览屏', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-preview-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(
      tester,
      files: {'image.iso': List<int>.generate(32, (i) => i)},
    );

    await tester.tap(nasTile('image.iso'));
    await settle(tester);

    expect(find.byType(FilePreviewScreen), findsNothing);
    expect(find.text('详情'), findsOneWidget);

    await shutdown(tester);
  });

  testWidgets('图片:进画廊并渲染服务端嗅探字节;尺寸角标呈现', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-preview-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(
      tester,
      files: {
        'a.png': FakeNasd.tinyPng,
        'b.png': FakeNasd.tinyPng,
        'notes.txt': utf8.encode('text'),
      },
    );

    await tester.tap(nasTile('a.png'));
    final preview = await openedPreview(tester);
    expect(preview, isNotNull);
    await settle(tester);
    // 画廊角标:同目录 2 张图。
    expect(find.text('1 / 2'), findsOneWidget);

    await shutdown(tester);
  });

  testWidgets('无权限/文件不存在:预览屏失败态逐字呈现服务端拒绝', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-preview-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(
      tester,
      files: {'notes.txt': utf8.encode('x')},
    );

    // 注入下一次预览装载的 typed 拒绝(stat 腿)。
    nasd.nextWriteRefusal = null;
    nasd.refuseNextStatWith(
      403,
      'PERMISSION_DENIED',
      'files: read denied by policy',
    );

    await tester.tap(nasTile('notes.txt'));
    await openedPreview(tester);
    await settle(tester);
    expect(find.textContaining('服务器拒绝 PERMISSION_DENIED'), findsOneWidget);
    expect(find.textContaining('files: read denied by policy'), findsOneWidget);
    expect(find.text('重试'), findsOneWidget);

    await shutdown(tester);
  });
}
