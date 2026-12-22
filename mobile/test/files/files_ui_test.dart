/*
 * T4 closed loop as widget tests (naslo-0t4.5.4; root resolution by
 * naslo-i6yt): the key paths per block against the loopback contract-pin
 * nasd, over the REAL transport:
 *
 *   roots     : entry resolves the root from the enumeration face -
 *               single root direct; several by name (the picker) with the
 *               CHOSEN id on the wire; refused/unreachable presented
 *               typed, no entry, no guessed root.
 *   browse    : success + navigation/detail / typed refusal verbatim /
 *               in-session offline fallback (stale snapshot banner,
 *               transport down after entry).
 *   upload    : incoming-share seam -> five-step committed / typed
 *               TARGET_OCCUPIED verbatim.
 *   download  : detail-sheet download lands in the documents dir /
 *               offline retention visible on the offline screen and
 *               releasable.
 *
 * Async-hosting notes carry over from test/widget_test.dart (FakeAsync
 * zones, runAsync rounds for real sockets, RealHttpWidgetsBinding).
 */
import 'dart:convert' show jsonDecode;
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/naslo_app.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/bio/local_unlock.dart';
import 'package:naslo_mobile/src/files/incoming_files.dart';
import 'package:naslo_mobile/src/files/upload_engine.dart';
import 'package:naslo_mobile/src/files/upload_resume_store.dart';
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
import 'package:naslo_mobile/ui/files/offline_screen.dart';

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
    tester.view.physicalSize = const Size(800, 1200);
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

  /// Heavy settle for transfer flows: every REAL async step (file op or
  /// loopback round trip) in the FakeAsync zone needs its own runAsync
  /// round + a microtask flush, and the five-step upload/download chains
  /// are a dozen steps deep. (The wire pins themselves live in the seam
  /// tests, which run without FakeAsync.)
  Future<void> settleHeavy(WidgetTester tester) async {
    for (var i = 0; i < 30; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 60)),
      );
      await flush(tester, rounds: 4);
    }
  }

  Finder nasTile(String name) => find.widgetWithText(ListTile, name);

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

  /// Full A1 login (TOTP enrolled) -> home.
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
    // 壳落在文件 tab(底部导航;「概览」AppBar 标题随长 Hub 一并退役)。
    expect(find.text('概览'), findsNothing);
    expect(find.text('文件'), findsWidgets);
  }

  /// Enters the Files browser. 导航改造(naslo-wq1x)后文件 tab 是壳的
  /// 默认落点,挂载即解析——这里等解析结果落地:单根=FilesScreen /
  /// 多根=内联选择器 / 拒绝或不可达=就地错误面板。
  Future<void> openFiles(WidgetTester tester) async {
    final resolved = find.byType(FilesScreen);
    final picker = find.text('选择存储位置');
    final pane = find.text('重试');
    final empty = find.text('当前账户没有任何可用存储(服务端如实空态)');
    for (var i = 0; i < 40; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 120)),
      );
      await flush(tester, rounds: 2);
      if (resolved.evaluate().isNotEmpty ||
          picker.evaluate().isNotEmpty ||
          pane.evaluate().isNotEmpty ||
          empty.evaluate().isNotEmpty) {
        await settle(tester);
        return;
      }
    }
    fail('files tab never resolved ( neither picker nor screen nor pane )');
  }

  /// 底部导航切 tab(经 NavigationBar 内的标签定位,避开与页面标题重名)。
  Future<void> switchTab(WidgetTester tester, String label) async {
    await tester.tap(find.descendant(
      of: find.byType(NavigationBar),
      matching: find.text(label),
    ));
    await settleHeavy(tester);
  }

  /// Boot + composition + login. [storage] seeds the fake FS first.
  Future<void> bootAndLogin(
    WidgetTester tester, {
    Map<String, List<int>> files = const {},
    List<String> dirs = const ['docs'],
  }) async {
    await tester.runAsync(() async {});
    await tester.runAsync(() => nasd.start());
    for (final e in files.entries) {
      nasd.seedFile(e.key, e.value);
    }
    for (final d in dirs) {
      nasd.seedDir(d);
    }
    useTallViewport(tester);
    await tester.pumpWidget(
      NasloApp(dependencies: deps, locale: const Locale('zh')),
    );
    await flush(tester, rounds: 4);
    await addNas(tester);
    await login(tester);
  }

  setUp(() {
    nasd = FakeNasd(totpEnrolled: true);
    registryStore = MemoryRegistryStore();
    secure = InMemorySecureStore();
    unlock = FakeUnlock();
  });

  /// Per-test deps: storageDir is created in the test body (runAsync) and
  /// handed to the resolver closure.
  void buildDeps() {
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

  // ---------------------------------------------------------------------
  // browse
  // ---------------------------------------------------------------------

  testWidgets('browse success: entries render, navigation descends, detail '
      'sheet stats fresh', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-t4-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(
      tester,
      files: {
        'root.txt': 'at root'.codeUnits,
        'docs/hello.txt': 'hello docs'.codeUnits,
      },
    );
    await openFiles(tester);

    // Root listing shows the seeded dir and file.
    expect(find.widgetWithText(ListTile, 'docs'), findsOneWidget);
    expect(find.widgetWithText(ListTile, 'root.txt'), findsOneWidget);
    expect(find.text('已列完整目录'), findsOneWidget);

    // Descend into docs/.
    await tester.tap(find.widgetWithText(ListTile, 'docs'));
    await settle(tester);
    expect(find.text('/docs'), findsOneWidget);
    expect(find.widgetWithText(ListTile, 'hello.txt'), findsOneWidget);

    // Detail: fresh stat projection (path/size lines). naslo-sykx:
    // hello.txt is previewable now, so the detail sheet rides the preview
    // screen's overflow menu (详情) - same sheet, one hop deeper.
    await tester.tap(find.widgetWithText(ListTile, 'hello.txt'));
    await settle(tester);
    await tester.tap(find.byIcon(Icons.more_vert));
    await settle(tester);
    await tester.tap(find.text('详情'));
    await settle(tester);
    expect(find.text('详情'), findsOneWidget);
    expect(find.textContaining('路径: docs/hello.txt'), findsOneWidget);
    expect(find.textContaining('大小: 10 B'), findsOneWidget);
    await shutdown(tester);
  });

  testWidgets('browse typed refusal renders the server answer VERBATIM, no '
      'fallback masquerade', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-t4-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(tester);
    nasd.nextListRefusal = {
      'status': 403,
      'code': 'PERMISSION_DENIED',
      'message': 'files: permission denied by policy',
    };
    await openFiles(tester);

    expect(find.textContaining('服务器拒绝 PERMISSION_DENIED'), findsOneWidget);
    expect(
      find.textContaining('files: permission denied by policy'),
      findsOneWidget,
    );
    expect(
      find.textContaining('离线缓存'),
      findsNothing,
      reason: 'a server ANSWER is never masked with the offline snapshot',
    );
    await shutdown(tester);
  });

  testWidgets('roots enumeration unreachable at entry refuses typed; the '
      'cached snapshot stays reachable mid-session under the resolved root', (
    tester,
  ) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-t4-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(
      tester,
      files: {'docs/cached.txt': 'seen while online'.codeUnits},
    );
    await openFiles(tester);
    expect(find.widgetWithText(ListTile, 'docs'), findsOneWidget);

    // (1) In-session: transport dies AFTER entry - the root is already
    // resolved, so the listing falls back to the snapshot explicitly
    // labelled stale (the T4 offline discipline, alive and well).
    await tester.runAsync(() => nasd.stop());
    await tester.fling(find.byType(ListView).first, const Offset(0, 600), 1200);
    await settleHeavy(tester);
    expect(find.textContaining('离线缓存'), findsOneWidget);
    expect(
      find.widgetWithText(ListTile, 'docs'),
      findsOneWidget,
      reason: 'the cached snapshot renders, explicitly stale',
    );

    // (2) 离开再回来(tab 保活):已解析的会话不因切 tab 丢失——传输死亡
    // 期间不做新的猜测式解析,快照原样可达(旧长 Hub 架构的「重进被拒」
    // 语义随入口提升为常驻 tab 而消失:入口只发生一次)。
    await tester.pumpAndSettle();
    await switchTab(tester, '我的');
    await switchTab(tester, '文件');
    expect(
      find.byType(FilesScreen),
      findsOneWidget,
      reason: 'the resolved session persists across tab switches',
    );
    expect(
      find.widgetWithText(ListTile, 'docs'),
      findsOneWidget,
      reason: 'the cached snapshot is still reachable under the resolved root',
    );
    await shutdown(tester);
  });

  testWidgets('multi-root: entry presents the registered roots by name and '
      'the session runs under the CHOSEN root', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-t4-ui'),
    ))!;
    buildDeps();
    // 导航改造后文件 tab 挂载即解析:双根必须在登录前就位(旧流程点卡片
    // 才解析,允许登录后补种)。
    nasd.fileRootRows.add({'id': 'spc-fake-2', 'name': '备份盘'});
    await bootAndLogin(tester, files: {'root.txt': 'x'.codeUnits});

    await openFiles(tester);
    // The picker, not a listing: both roots by name, server order kept.
    expect(find.text('选择存储位置'), findsOneWidget);
    expect(find.widgetWithText(ListTile, '数据盘'), findsOneWidget);
    expect(find.widgetWithText(ListTile, '备份盘'), findsOneWidget);
    expect(find.byType(FilesScreen), findsNothing);

    await tester.tap(find.text('备份盘'));
    await settle(tester);

    expect(find.widgetWithText(ListTile, 'root.txt'), findsOneWidget);
    final listReq = nasd.lastWhere(
      (r) => r.method == 'POST' && r.path == '/api/v1/files/list',
    )!;
    expect(
      jsonDecode(listReq.body)['rootId'],
      'spc-fake-2',
      reason: 'every request of this Files session carries the CHOSEN root',
    );
    await shutdown(tester);
  });

  testWidgets('roots enumeration refused at entry renders the server answer '
      'verbatim', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-t4-ui'),
    ))!;
    buildDeps();
    // 挂载即解析:拒绝注入先于登录(旧流程点卡片才解析,允许后注)。
    nasd.nextRootsRefusal = {
      'status': 403,
      'code': 'PERMISSION_DENIED',
      'message': 'files: roots denied by policy',
    };
    await bootAndLogin(tester);
    await openFiles(tester);

    expect(find.textContaining('服务器拒绝 PERMISSION_DENIED'), findsOneWidget);
    expect(
      find.textContaining('files: roots denied by policy'),
      findsOneWidget,
    );
    expect(find.byType(FilesScreen), findsNothing);
    await shutdown(tester);
  });

  // ---------------------------------------------------------------------
  // upload (incoming share seam)
  // ---------------------------------------------------------------------

  testWidgets('share-to-NAS flow: incoming file uploads through the five '
      'steps and commits', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-t4-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(tester);

    // The platform share binding delivers here; the Files screen picks it
    // up and opens the upload sheet.
    final incomingFile = File('${storageDir.path}/shared-photo.txt');
    await tester.runAsync(() => incomingFile.writeAsString('shared payload'));
    deps.incoming.deliver(
      IncomingFile(path: incomingFile.path, displayName: 'shared-photo.txt'),
    );

    await openFiles(tester);
    await settle(tester);
    expect(find.text('上传到 /'), findsOneWidget);
    expect(find.widgetWithText(ListTile, 'shared-photo.txt'), findsOneWidget);

    await tester.tap(find.text('开始上传'));
    await settleHeavy(tester);
    expect(find.textContaining('COMMITTED'), findsOneWidget);
    expect(find.textContaining('发布路径: shared-photo.txt'), findsOneWidget);
    expect(
      nasd.fsFiles['shared-photo.txt'],
      'shared payload'.codeUnits,
      reason: 'the publish is visible in the (fake) FS',
    );
    await shutdown(tester);
  });

  testWidgets(
    'warm share delivery opens the upload sheet once on the active Files screen',
    (tester) async {
      storageDir = (await tester.runAsync(
        () => Directory.systemTemp.createTemp('naslo-t4-ui'),
      ))!;
      buildDeps();
      await bootAndLogin(tester);
      await openFiles(tester);
      final source = File('${storageDir.path}/warm.txt');
      await tester.runAsync(() => source.writeAsString('warm share'));
      deps.incoming.deliver(
        IncomingFile(path: source.path, displayName: 'warm.txt'),
      );
      await settle(tester);
      expect(find.text('warm.txt'), findsOneWidget);
      expect(deps.incoming.pending, isEmpty);
      await tester.tap(find.text('开始上传'));
      await settleHeavy(tester);
      expect(nasd.fsFiles['warm.txt'], 'warm share'.codeUnits);
      await shutdown(tester);
    },
  );

  testWidgets(
    'resume against a server-closed session: refusal verbatim, bookmark '
    'cleared (fresh create next, never a dead-uid retry)',
    (tester) async {
      storageDir = (await tester.runAsync(
        () => Directory.systemTemp.createTemp('naslo-t4-ui'),
      ))!;
      buildDeps();
      await bootAndLogin(tester);

      // Fixture: pause a REAL upload mid-transfer in keep mode and persist
      // the bookmark exactly as the sheet's own wiring does ({uid, digest}
      // at session-open time). Deterministic - the stop is cooperative.
      final store = UploadResumeStore(storageDir.path);
      var rootId = '';
      await tester.runAsync(() async {
        final client = NasdClient.connect(nasd.url);
        try {
          await client.login(
            loginName: 'admin',
            password: 'correct horse',
            totp: '123456',
          );
          rootId = (await client.filesRoots()).roots.single.id;
          final file = File('${storageDir.path}/paused-source.bin');
          final bytes = List<int>.generate(200, (n) => n);
          await file.writeAsBytes(bytes);
          final draft = UploadDraft(
            rootId: rootId,
            localPath: file.path,
            fileName: 'paused.bin',
            targetDirWire: '',
          );
          final engine = UploadEngine(client: client, chunkSize: 64);
          engine.onSessionOpened = (uid, digest) => store.save(
            UploadResumeAnchor(draft: draft, uid: uid, digest: digest),
          );
          var stop = false;
          await expectLater(
            engine.run(
              draft,
              stopMode: UploadStopMode.keep,
              shouldStop: () => stop,
              onProgress: (p) {
                if (p.phase == UploadPhase.transferring && p.sent > 0) {
                  stop = true;
                }
              },
            ),
            throwsA(isA<UploadPaused>()),
          );
        } finally {
          client.close();
        }
      });

      await openFiles(tester);
      // Server-side closure between sessions: idle GC / ABANDON - the
      // session the bookmark points at is GONE.
      await tester.runAsync(() async {
        nasd.uploads.clear();
      });
      await tester.runAsync(() async {
        expect(store.list(rootId), hasLength(1));
      });

      // Resume entry -> sheet -> continue upload against the dead session.
      await tester.tap(find.byTooltip('继续上传'));
      await settle(tester);
      await tester.tap(find.text('paused.bin'));
      await settle(tester);
      await tester.tap(find.text('继续上传'));
      await settleHeavy(tester);

      // The typed refusal renders verbatim. A HEAD response carries no
      // body (HTTP), so the observable refusal is the client's typed
      // NOT_FOUND mapping with the bare status fact.
      expect(
        find.textContaining('服务器拒绝 NOT_FOUND — HTTP 404'),
        findsOneWidget,
      );
      await tester.runAsync(() async {
        expect(store.list(rootId), isEmpty);
      });
      await shutdown(tester);
    },
  );

  testWidgets('upload typed failure: TARGET_OCCUPIED renders verbatim, no '
      'silent retry', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-t4-ui'),
    ))!;
    buildDeps();
    await bootAndLogin(tester);
    nasd.occupiedTargets.add('shared-photo.txt');

    final incomingFile = File('${storageDir.path}/shared-photo.txt');
    await tester.runAsync(() => incomingFile.writeAsString('payload'));
    deps.incoming.deliver(
      IncomingFile(path: incomingFile.path, displayName: 'shared-photo.txt'),
    );

    await openFiles(tester);
    await settle(tester);
    await tester.tap(find.text('开始上传'));
    await settleHeavy(tester);

    expect(find.textContaining('服务器拒绝 TARGET_OCCUPIED'), findsOneWidget);
    expect(
      find.textContaining('upload: target path already holds an object'),
      findsOneWidget,
    );
    expect(nasd.fsFiles.containsKey('shared-photo.txt'), isFalse);
    await shutdown(tester);
  });

  // ---------------------------------------------------------------------
  // download + offline retention
  // ---------------------------------------------------------------------

  testWidgets('download lands in the documents dir; retention shows on the '
      'offline screen; release removes the local copy only', (tester) async {
    storageDir = (await tester.runAsync(
      () => Directory.systemTemp.createTemp('naslo-t4-ui'),
    ))!;
    buildDeps();
    final payload = 'download me'.codeUnits;
    await bootAndLogin(tester, files: {'docs/dl.txt': payload});
    await openFiles(tester);
    await tester.tap(find.widgetWithText(ListTile, 'docs'));
    await settle(tester);
    await tester.tap(find.widgetWithText(ListTile, 'dl.txt'));
    await settle(tester);

    // naslo-sykx: dl.txt is previewable now, so the detail sheet rides the
    // preview screen's overflow menu (详情) - same sheet, one hop deeper.
    await tester.tap(find.byIcon(Icons.more_vert));
    await settle(tester);
    await tester.tap(find.text('详情'));
    await settle(tester);

    // (1) plain download -> documents dir via the system seam.
    await tester.tap(find.text('下载'));
    await settleHeavy(tester);
    final downloaded = File('${storageDir.path}/downloads/dl.txt');
    expect(
      await tester.runAsync(() => downloaded.readAsString()),
      'download me',
    );

    // (2) retention -> blob + index, visible on the offline screen.
    await tester.tap(find.text('离线保留'));
    await settleHeavy(tester);
    // Close the detail sheet (tap outside its area = the modal barrier),
    // pop the preview screen (naslo-sykx: dl.txt opens the preview now),
    // then open the offline screen from the files app bar.
    await tester.tapAt(const Offset(20, 20));
    await tester.pump(const Duration(milliseconds: 400));
    await flush(tester, rounds: 4);
    await tester.tap(find.byTooltip('返回'));
    await settle(tester);
    await tester.tap(
      find.descendant(
        of: find.byType(AppBar),
        matching: find.byIcon(Icons.offline_pin_outlined),
      ),
    );
    await settle(tester);
    Finder offlineList() => find.descendant(
      of: find.byType(OfflineScreen),
      matching: find.text('dl.txt'),
    );
    expect(find.text('离线保留的文件'), findsOneWidget);
    expect(offlineList(), findsOneWidget);

    // (3) release: the LOCAL copy is gone, the server object untouched.
    await tester.tap(find.byIcon(Icons.delete_outline).last);
    await settleHeavy(tester);
    expect(
      offlineList(),
      findsNothing,
      reason: 'the released record leaves the offline screen',
    );
    final offlineIndex = File('${storageDir.path}/offline.json');
    final index = await tester.runAsync(() => offlineIndex.readAsString());
    // The listing SNAPSHOT for /docs still mentions dl.txt (browsed
    // metadata, by design); the RETAINED record must be gone.
    final parsed = (jsonDecode(index!) as Map<String, Object?>)['retained'];
    expect(
      parsed,
      isEmpty,
      reason: 'release removes the retained record, keeps the server object',
    );
    expect(
      nasd.fsFiles['docs/dl.txt'],
      payload,
      reason: 'release never touches the server object',
    );
    await shutdown(tester);
  });

  // -------------------------------------------------------------------------
  // naslo-tijz write plane: real verbs over the real transport against the
  // loopback contract-pin nasd. Refusals are the server's verbatim typed
  // text; the listing reloads only after an effect actually landed.
  // -------------------------------------------------------------------------
  group('write plane (naslo-tijz)', () {
    testWidgets('new folder: dialog → mkdir → the created dir lists', (
      tester,
    ) async {
      storageDir = (await tester.runAsync(
        () => Directory.systemTemp.createTemp('naslo-t4-write'),
      ))!;
      buildDeps();
      await bootAndLogin(
        tester,
        files: {'root.txt': 'x'.codeUnits},
        dirs: const [],
      );
      await openFiles(tester);

      await tester.tap(find.byIcon(Icons.create_new_folder_outlined));
      await settle(tester);
      expect(find.text('创建文件夹'), findsOneWidget);
      await tester.enterText(find.byType(TextField), 'docs');
      await tester.tap(find.text('确定'));
      await settle(tester);

      // The server-side effect is real (the fake FS owns the truth) and the
      // status copy reports the completed verb - never an accepted-but-
      // unfinished state.
      expect(nasd.fsDirs.contains('docs'), isTrue);
      expect(find.text('创建文件夹完成。'), findsOneWidget);
      await settleHeavy(tester);
      expect(find.widgetWithText(ListTile, 'docs'), findsOneWidget);
      await shutdown(tester);
    });

    testWidgets('new folder refusal renders the server answer VERBATIM', (
      tester,
    ) async {
      storageDir = (await tester.runAsync(
        () => Directory.systemTemp.createTemp('naslo-t4-write'),
      ))!;
      buildDeps();
      nasd.nextWriteRefusal = {
        'status': 409,
        'code': 'ALREADY_EXISTS',
        'message': 'files: the target already exists: docs',
      };
      await bootAndLogin(
        tester,
        files: {'root.txt': 'x'.codeUnits},
        dirs: const [],
      );
      await openFiles(tester);

      await tester.tap(find.byIcon(Icons.create_new_folder_outlined));
      await settle(tester);
      await tester.enterText(find.byType(TextField), 'docs');
      await tester.tap(find.text('确定'));
      await settleHeavy(tester);

      expect(nasd.fsDirs.contains('docs'), isFalse);
      expect(
        find.textContaining('files: the target already exists: docs'),
        findsOneWidget,
      );
      await shutdown(tester);
    });

    testWidgets('rename: entry menu → rename → the listing follows', (
      tester,
    ) async {
      storageDir = (await tester.runAsync(
        () => Directory.systemTemp.createTemp('naslo-t4-write'),
      ))!;
      buildDeps();
      await bootAndLogin(tester, files: {'root.txt': 'x'.codeUnits});
      await openFiles(tester);

      await tester.longPress(find.widgetWithText(ListTile, 'root.txt'));
      await settle(tester);
      await tester.tap(find.text('重命名'));
      await settle(tester);
      expect(find.text('重命名'), findsWidgets);
      await tester.enterText(find.byType(TextField), 'renamed.txt');
      await tester.tap(find.text('确定'));
      await settleHeavy(tester);

      expect(nasd.fsFiles.containsKey('renamed.txt'), isTrue);
      expect(nasd.fsFiles.containsKey('root.txt'), isFalse);
      expect(find.widgetWithText(ListTile, 'renamed.txt'), findsOneWidget);
      await shutdown(tester);
    });

    testWidgets('delete: entry menu → confirm → the object is gone', (
      tester,
    ) async {
      storageDir = (await tester.runAsync(
        () => Directory.systemTemp.createTemp('naslo-t4-write'),
      ))!;
      buildDeps();
      await bootAndLogin(tester, files: {'root.txt': 'x'.codeUnits});
      await openFiles(tester);

      await tester.longPress(find.widgetWithText(ListTile, 'root.txt'));
      await settle(tester);
      await tester.tap(find.text('删除'));
      await settle(tester);
      // The confirmation dialog carries the irreversible-warning copy.
      expect(find.textContaining('永久删除'), findsOneWidget);
      await tester.tap(find.text('删除').last);
      await settleHeavy(tester);

      expect(nasd.fsFiles.containsKey('root.txt'), isFalse);
      expect(find.widgetWithText(ListTile, 'root.txt'), findsNothing);
      await shutdown(tester);
    });
  });
}
