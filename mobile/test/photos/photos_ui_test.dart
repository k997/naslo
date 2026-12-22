/*
 * Photo backup queue widget flows (naslo-0t4.5.6, T5) against the
 * loopback contract-pin nasd over the REAL transport - the UI half of
 * the T5 discipline:
 *
 *   unbound build : the three honest fact cards render (access unbound /
 *                   foreground-only background / power unknown), picking
 *                   refuses typed - no fake picker, no fabricated states.
 *   granted flow  : seam picker -> queue row -> real five-step upload ->
 *                   committed; the server FS holds the published bytes.
 *   dedup         : re-selecting a committed asset notes it and never
 *                   double-enqueues.
 *   power save    : the injected ON observation pauses the queue with the
 *                   honest banner; nothing uploads.
 *   uncertain     : the row renders the verbatim 503 evidence and the
 *                   server-named CONFIRM channel settles it committed.
 *
 * Async-hosting notes carry over from test/files/files_ui_test.dart
 * (RealHttpWidgetsBinding, runAsync rounds for real sockets).
 */
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/naslo_app.dart';
import 'package:naslo_mobile/src/bio/local_unlock.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/src/nas/nas_session.dart';
import 'package:naslo_mobile/src/photos/device_conditions.dart';
import 'package:naslo_mobile/src/photos/photo_backup_store.dart';
import 'package:naslo_mobile/src/photos/photo_source.dart';
import 'package:naslo_mobile/src/secure/nas_credential_vault.dart';
import 'package:naslo_mobile/src/secure/secure_store.dart';
import 'package:naslo_mobile/ui/photos/photo_backup_screen.dart';
import 'package:naslo_mobile/ui/photos/photo_deps.dart';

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
  late Directory queueDir;
  late Directory assetDir;
  late FakePhotoSource? photoSource;
  FakePowerStateProbe? powerProbe;
  final List<NasSessionFactory> factories = [];

  /// Every queue store the composition minted (naslo-pf09t): the session
  /// owns ONE store per instance directory; a page reopen must not create a
  /// second writer over the same photo_backup.json.
  final List<PhotoBackupStore> storesCreated = [];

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

  /// Heavy settle for the drain flow (real five-step upload chains).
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
    if (queueDir.existsSync()) {
      await tester.runAsync(() => queueDir.delete(recursive: true));
    }
    if (assetDir.existsSync()) {
      await tester.runAsync(() => assetDir.delete(recursive: true));
    }
  }

  Future<void> addNas(WidgetTester tester) async {
    await tester.tap(find.byIcon(Icons.add));
    await tester.pump(const Duration(milliseconds: 350));
    await flush(tester, rounds: 4);
    await tester.enterText(
        find.widgetWithText(TextField, '地址(如 http://192.168.1.10:8090)'),
        nasd.url.toString());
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
    await tester.enterText(find.widgetWithText(TextField, '密码'), 'correct horse');
    await tester.tap(find.text('登录'));
    await settle(tester);
    await tester.enterText(find.widgetWithText(TextField, '两步验证码(6 位)'), '123456');
    await tester.tap(find.text('登录'));
    await settle(tester);
    // 壳落在文件 tab(底部导航);「概览」AppBar 标题随长 Hub 退役。
    expect(find.text('概览'), findsNothing);
    expect(find.text('我的'), findsOneWidget);
  }

  Future<void> bootAndLogin(WidgetTester tester) async {
    await tester.runAsync(() async {});
    await tester.runAsync(() => nasd.start());
    useTallViewport(tester);
    await tester.pumpWidget(NasloApp(dependencies: deps, locale: const Locale('zh')));
    await flush(tester, rounds: 4);
    await addNas(tester);
    await login(tester);
  }

  Future<void> openPhotos(WidgetTester tester) async {
    // 导航改造(naslo-wq1x):照片备份入口收进「我的」tab。
    await tester.tap(find.text('我的'));
    await settle(tester);
    await tester.tap(find.text('照片备份'));
    await settle(tester);
  }

  /// Leaves the backup page (pop its route) without leaving the home shell -
  /// the reopen path of naslo-pf09t. Popped through the widget's own
  /// navigator so the test never depends on back-button chrome or a
  /// transient snackbar's hit area.
  Future<void> closePhotos(WidgetTester tester) async {
    final page = find.byType(PhotoBackupScreen);
    expect(page, findsOneWidget, reason: 'the backup page is open');
    Navigator.of(tester.element(page)).pop();
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 600));
    await flush(tester, rounds: 8);
    expect(find.byType(PhotoBackupScreen), findsNothing);
  }

  /// Picks [names] from the seam picker sheet with the default target
  /// directory (photos/). The submit settles HEAVY: the enqueue's real
  /// index writes plus the automatic foreground drain (the real five-step
  /// upload chain) each need their own runAsync round. Asset names are
  /// scoped to the sheet - the queue behind it already renders row titles
  /// with the same names.
  Future<void> pickFromLibrary(WidgetTester tester, List<String> names) async {
    await tester.tap(find.text('从相册选择'));
    await settle(tester);
    for (final name in names) {
      await tester.tap(find.descendant(
        of: find.byType(BottomSheet),
        matching: find.text(name),
      ));
      await flush(tester, rounds: 2);
    }
    await tester.tap(find.descendant(
      of: find.byType(BottomSheet),
      matching: find.text('加入备份队列'),
    ));
    await settleHeavy(tester);
  }

  Future<PhotoAsset> seedAsset(
      WidgetTester tester, String id, String name) async {
    final content = List<int>.generate(200, (i) => (i * 7) % 251);
    final src = File('${assetDir.path}/$id.bin');
    await tester.runAsync(() => src.writeAsBytes(content));
    final asset = PhotoAsset(
      id: id,
      fileName: name,
      byteSize: content.length,
      modifiedAtMs: 1700000000000,
    );
    photoSource!.addAlbum('cam', '相机');
    photoSource!.addAsset('cam', asset, src.path);
    return asset;
  }

  setUp(() {
    nasd = FakeNasd(totpEnrolled: true);
    registryStore = MemoryRegistryStore();
    secure = InMemorySecureStore();
    unlock = FakeUnlock();
    photoSource = null;
    powerProbe = null;
    storesCreated.clear();
  });

  void buildDeps({bool boundSource = false}) {
    final dir = queueDir;
    final assets = assetDir;
    deps = NasloAppDependencies(
      registry: NasRegistry(store: registryStore),
      vault: NasCredentialVault(secure),
      sessions: newFactory(),
      unlockGate: UnlockGate(unlock: unlock, secure: secure),
      photoStoreResolver: (instance) async {
        final store = photoBackupStoreInDir(dir.path);
        storesCreated.add(store);
        return PhotoBackupStorage(
          store: store,
          scratchDir: '${assets.path}/scratch',
        );
      },
      // boundSource=false keeps the composition default: the UNBOUND
      // seam (typed refusal, honest copy) - exactly what ships.
      photoSource:
          boundSource ? (photoSource ?? FakePhotoSource()) : null,
      photoPowerProbe: powerProbe,
    );
  }

  // ---------------------------------------------------------------------
  // the unbound build renders three honest facts
  // ---------------------------------------------------------------------

  testWidgets('unbound build: access/background/power render as observed '
      'facts; picking refuses typed with no fake picker', (tester) async {
    queueDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-q')))!;
    assetDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-a')))!;
    buildDeps();
    await bootAndLogin(tester);
    await openPhotos(tester);

    // Access: the unbound seam is a first-class rendering, not an error.
    expect(find.text('照片权限'), findsOneWidget);
    expect(find.textContaining('本构建未绑定系统相册访问'), findsOneWidget);

    // Background: foreground-only, explicitly no unlimited promise.
    expect(find.text('后台执行'), findsOneWidget);
    expect(find.textContaining('不承诺无限后台执行'), findsOneWidget);

    // Power: unknown is rendered as unknown, never as a fabricated normal.
    expect(find.textContaining('未知(平台缝未绑定'), findsOneWidget);

    // The queue itself is real (persistent), just empty.
    expect(find.textContaining('队列为空'), findsOneWidget);

    // Picking refuses typed; no picker sheet is faked.
    await tester.tap(find.text('从相册选择'));
    await settle(tester);
    expect(find.text('选择照片'), findsNothing,
        reason: 'no fake picker for an unbound seam');
    expect(find.textContaining('本构建未绑定系统相册访问'), findsWidgets);

    await shutdown(tester);
  });

  // ---------------------------------------------------------------------
  // granted flow: pick -> queue -> real upload -> committed
  // ---------------------------------------------------------------------

  testWidgets('granted: pick enqueues once, drains to committed, and the '
      'server FS holds the published bytes', (tester) async {
    queueDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-q')))!;
    assetDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-a')))!;
    photoSource = FakePhotoSource();
    photoSource!.setAccess(PhotoAccessState.granted);
    powerProbe = FakePowerStateProbe();
    buildDeps(boundSource: true);
    await seedAsset(tester, 'asset-1', 'IMG_0001.jpg');
    await bootAndLogin(tester);
    await openPhotos(tester);

    // Access card flips to the observed granted fact.
    expect(find.text('已授权'), findsOneWidget);

    await pickFromLibrary(tester, ['IMG_0001.jpg']);

    // Enqueue note + the queued row (the persistent queue's surface).
    expect(find.textContaining('已加入备份队列 1 项'), findsOneWidget);
    expect(find.textContaining('等待上传'), findsOneWidget);

    // The foreground drain runs the real five steps.
    await settleHeavy(tester);
    expect(find.textContaining('已备份'), findsOneWidget);
    expect(nasd.fsFiles['photos/IMG_0001.jpg'], isNotNull);
    expect(nasd.uploads.length, 1);

    await shutdown(tester);
  });

  testWidgets('re-selecting a committed asset notes it and never '
      'double-enqueues', (tester) async {
    queueDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-q')))!;
    assetDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-a')))!;
    photoSource = FakePhotoSource();
    photoSource!.setAccess(PhotoAccessState.granted);
    powerProbe = FakePowerStateProbe();
    buildDeps(boundSource: true);
    await seedAsset(tester, 'asset-1', 'IMG_0001.jpg');
    await bootAndLogin(tester);
    await openPhotos(tester);

    await pickFromLibrary(tester, ['IMG_0001.jpg']);
    await settleHeavy(tester);
    expect(find.textContaining('已备份'), findsOneWidget);

    await pickFromLibrary(tester, ['IMG_0001.jpg']);

    expect(find.textContaining('已备份过'), findsOneWidget);
    expect(find.textContaining('已备份 ·'), findsOneWidget,
        reason: 'still exactly the one committed row');
    expect(nasd.uploads.length, 1, reason: 'no second upload session');

    await shutdown(tester);
  });

  // ---------------------------------------------------------------------
  // injected power save: the honest pause
  // ---------------------------------------------------------------------

  testWidgets('power save observed ON: the queue pauses with the honest '
      'banner and nothing uploads', (tester) async {
    queueDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-q')))!;
    assetDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-a')))!;
    photoSource = FakePhotoSource();
    photoSource!.setAccess(PhotoAccessState.granted);
    powerProbe = FakePowerStateProbe(
        state: const PowerState(powerSaveMode: true));
    buildDeps(boundSource: true);
    await seedAsset(tester, 'asset-1', 'IMG_0001.jpg');
    await bootAndLogin(tester);
    await openPhotos(tester);

    // The card renders the injected observation, verbatim copy.
    expect(find.textContaining('已开启:备份队列已暂停'), findsOneWidget);

    await pickFromLibrary(tester, ['IMG_0001.jpg']);
    await settleHeavy(tester);

    // The row stays queued; the banner names the system's real state.
    expect(find.textContaining('等待上传'), findsOneWidget);
    expect(find.textContaining('队列已暂停(节电模式'), findsOneWidget);
    expect(nasd.uploads, isEmpty,
        reason: 'a power-save observation stops the queue for real');

    await shutdown(tester);
  });

  // ---------------------------------------------------------------------
  // naslo-pf09t: the queue runtime is SESSION-scoped
  // ---------------------------------------------------------------------

  testWidgets('a page reopen reuses the SAME session runtime: no second '
      'store over photo_backup.json, no second drain, rows intact',
      (tester) async {
    queueDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-q')))!;
    assetDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-a')))!;
    photoSource = FakePhotoSource();
    photoSource!.setAccess(PhotoAccessState.granted);
    powerProbe = FakePowerStateProbe(
        state: const PowerState(powerSaveMode: true));
    buildDeps(boundSource: true);
    await seedAsset(tester, 'asset-p1', 'IMG_P1.jpg');
    await bootAndLogin(tester);
    await openPhotos(tester);

    // Power-save ON keeps the row queued (nothing uploads), so the reopen
    // provably happens while a queued row exists.
    await pickFromLibrary(tester, ['IMG_P1.jpg']);
    await settleHeavy(tester);
    expect(find.textContaining('等待上传'), findsOneWidget);
    expect(nasd.uploads, isEmpty);
    final firstStore = storesCreated.single;

    // Close + reopen the page: the runtime must be the SAME one (one
    // store, one writer, one runner over the same file).
    await closePhotos(tester);
    await openPhotos(tester);
    await settle(tester);

    expect(
      storesCreated,
      hasLength(1),
      reason: 'one session = one store: the page is a view, never an owner '
          '(a second store would persist the same photo_backup.json and the '
          'last writer would silently overwrite the other)',
    );
    expect(identical(storesCreated.single, firstStore), isTrue);
    expect(find.textContaining('等待上传'), findsOneWidget,
        reason: 'the queue the session already owns renders on the reopened '
            'page unchanged');
    expect(nasd.uploads, isEmpty,
        reason: 'reopening never resumes a queue the power gate keeps paused');

    await shutdown(tester);
  });

  testWidgets('a page close mid-upload leaves the ONE drain running: the '
      'row still settles committed and no second consumer appears',
      (tester) async {
    queueDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-q')))!;
    assetDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-a')))!;
    photoSource = FakePhotoSource();
    photoSource!.setAccess(PhotoAccessState.granted);
    powerProbe = FakePowerStateProbe();
    buildDeps(boundSource: true);
    await seedAsset(tester, 'asset-p2', 'IMG_P2.jpg');
    await bootAndLogin(tester);
    await openPhotos(tester);

    await pickFromLibrary(tester, ['IMG_P2.jpg']);
    // Close the page while the drain is (or just was) running; the
    // session-owned pass finishes the row on its own.
    await closePhotos(tester);
    await settleHeavy(tester);
    await openPhotos(tester);
    await settleHeavy(tester);

    expect(find.textContaining('已备份'), findsOneWidget);
    expect(nasd.uploads.length, 1,
        reason: 'one TUS session for the asset: the reopen never re-drained '
            'or re-uploaded it');
    expect(nasd.fsFiles['photos/IMG_P2.jpg'], isNotNull);

    await shutdown(tester);
  });

  testWidgets('a 503 commit renders the verbatim evidence; CONFIRM settles '
      'committed', (tester) async {
    queueDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-q')))!;
    assetDir = (await tester
        .runAsync(() => Directory.systemTemp.createTemp('naslo-t5-ui-a')))!;
    photoSource = FakePhotoSource();
    photoSource!.setAccess(PhotoAccessState.granted);
    powerProbe = FakePowerStateProbe();
    buildDeps(boundSource: true);
    await seedAsset(tester, 'asset-1', 'IMG_0001.jpg');
    nasd.failNextCommitWithUncertain = true;
    await bootAndLogin(tester);
    await openPhotos(tester);

    await pickFromLibrary(tester, ['IMG_0001.jpg']);
    await settleHeavy(tester);

    // First-class uncertain: the status label AND the verbatim refusal.
    expect(find.textContaining('结果未证实'), findsOneWidget);
    expect(find.textContaining('OPERATION_UNCERTAIN'), findsOneWidget);
    expect(find.textContaining('已备份'), findsNothing,
        reason: 'uncertainty is never rendered as success');

    await tester.tap(find.text('确认发布'));
    await settleHeavy(tester);

    expect(find.textContaining('已备份'), findsOneWidget);
    expect(nasd.fsFiles['photos/IMG_0001.jpg'], isNotNull);

    await shutdown(tester);
  });
}
