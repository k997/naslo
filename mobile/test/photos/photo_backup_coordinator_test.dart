import 'dart:convert' show base64Encode, utf8;
import 'dart:io';

import 'package:flutter/foundation.dart'
    show TargetPlatform, debugDefaultTargetPlatformOverride;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/secure/nas_credential_vault.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/src/nas/nas_session.dart';
import 'package:naslo_mobile/src/photos/device_conditions.dart';
import 'package:naslo_mobile/src/photos/native_condition_probes.dart';
import 'package:naslo_mobile/src/photos/photo_backup_coordinator.dart';
import 'package:naslo_mobile/src/photos/photo_backup_runner.dart';
import 'package:naslo_mobile/src/photos/photo_backup_store.dart';
import 'package:naslo_mobile/src/photos/photo_source.dart';
import 'package:naslo_mobile/src/secure/secure_store.dart';
import 'package:naslo_mobile/ui/photos/photo_deps.dart';

import '../helpers/fake_nasd.dart';

/// The background photo-upload coordinator (naslo-qn3e): the REAL arm path
/// over a mocked platform channel and a fake session/vault. The pins:
///   - the platform's typed refusal is the verbatim answer and NOTHING is
///     armed (no fabricated capability);
///   - acceptance arms the mechanism and hands execution to the
///     background owner (the drain no longer depends on the screen);
///   - a dead session (no vault record / liveness refused) refuses the
///     background run - never uploads with an unproven identity;
///   - stop disarms (stopping is not deleting the queue);
///   - the conditions probe reports the REAL service fact
///     (budgetedBackground only while the service runs).
/// Real sockets for the ensure legs (naslo-jjmh): the destination-folder
/// ensure drives REAL stat/mkdir wire calls over the contract-pin fake,
/// so the binding must not replace HttpClient with the empty-400 mock.
class RealHttpWidgetsBinding extends AutomatedTestWidgetsFlutterBinding {
  @override
  bool get overrideHttpClient => false;
}

void main() {
  RealHttpWidgetsBinding();
  const channel = MethodChannel('test/naslo/photos-backup');
  const conditionsChannel = MethodChannel('test/naslo/conditions');
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  tearDown(() {
    messenger.setMockMethodCallHandler(channel, null);
    messenger.setMockMethodCallHandler(conditionsChannel, null);
  });

  late Directory dir;
  late PhotoBackupStore store;
  late NasSessionFactory factory;
  late NasCredentialVault vault;
  late NasRegistry registry;

  setUp(() async {
    dir = Directory.systemTemp.createTempSync('naslo-coordinator');
    store = photoBackupStoreInDir(dir.path);
    await store.load();
    factory = NasSessionFactory(httpClientFactory: HttpClient.new);
    vault = NasCredentialVault(InMemorySecureStore());
    registry = NasRegistry(store: _MemoryRegistryStore('[]'));
    await registry.load();
  });

  tearDown(() {
    factory.close('nas-1');
    store.dispose();
    if (dir.existsSync()) dir.deleteSync(recursive: true);
  });

  /// Opens a live session (the screen's bind step) so the coordinator's
  /// rehydration finds it — the same path the foreground screen uses.
  PhotoBackupCoordinator buildCoordinator({bool liveSession = true}) {
    final coordinator = PhotoBackupCoordinator(
        store: store,
        sessionFactory: factory,
        vault: vault,
        registry: registry,
        instanceId: 'nas-1',
        source: FakePhotoSource(),
        conditions: ExecutionConditions(
          background: BackgroundExecutionMode.unbound,
          power: const PowerState(powerSaveMode: null, unbound: true),
        ),
        powerProbe: _FakePowerProbe(),
        scratchDir: dir.path,
        channel: channel,
      );
    if (liveSession) {
      coordinator.bindLiveClient(
        factory.open(NasInstance(id: 'nas-1', name: 'nas', baseUrl: Uri.parse('http://127.0.0.1:1'))).client,
      );
    }
    return coordinator;
  }

  test('a platform refusal is verbatim and arms nothing', () async {
    messenger.setMockMethodCallHandler(channel, (call) async {
      if (call.method == 'start') {
        throw PlatformException(
          code: 'BACKUP_START_NOT_ALLOWED',
          message: 'the platform refused the background run',
        );
      }
      return null;
    });
    final coordinator = buildCoordinator();
    final refusal = await coordinator.ownerBackground();
    expect(refusal, 'the platform refused the background run');
    expect(coordinator.backgroundArmed, isFalse);
    expect(coordinator.owner, PhotoBackupOwner.screen);
    coordinator.dispose();
  });

  test('acceptance arms the mechanism and hands execution to the background owner', () async {
    messenger.setMockMethodCallHandler(channel, (call) async {
      if (call.method == 'start') return true;
      return null;
    });
    final coordinator = buildCoordinator();
    final refusal = await coordinator.ownerBackground();
    expect(refusal, isNull);
    expect(coordinator.backgroundArmed, isTrue);
    expect(coordinator.owner, PhotoBackupOwner.background);
    // The shared runner exists (one consumer by construction).
    expect(coordinator.runner, isA<PhotoBackupRunner>());
    await coordinator.stopBackground();
    expect(coordinator.backgroundArmed, isFalse);
    expect(coordinator.owner, PhotoBackupOwner.screen);
    coordinator.dispose();
  });

  test('a dead session refuses the background run (never an unproven identity)', () async {
    messenger.setMockMethodCallHandler(channel, (call) async => true);
    final coordinator = buildCoordinator(liveSession: false);
    // No vault record for nas-1: the rehydration refuses.
    final refusal = await coordinator.ownerBackground();
    expect(refusal, isNotNull);
    expect(coordinator.backgroundArmed, isFalse);
    coordinator.dispose();
  });

  test('the iOS handoff passes the local file plus the session facts, never the queue', () async {
    final nasd = FakeNasd();
    await nasd.start();
    try {
      final enqueued = <Map<String, Object?>>[];
      messenger.setMockMethodCallHandler(channel, (call) async {
        if (call.method == 'enqueue') {
          enqueued.add((call.arguments as Map).cast<String, Object?>());
          return true;
        }
        return null;
      });
      // A REAL live session over the contract-pin fake: the destination
      // folder ensure (naslo-jjmh) is a real stat/mkdir leg, so the
      // session must reach a server that answers it.
      final session = factory.open(
        NasInstance(id: 'nas-1', name: 'nas', baseUrl: nasd.url),
      );
      await session.client.login(loginName: 'admin', password: 'correct horse');
      // One queued row (the store is the fact source; the native side gets
      // only the handoff facts).
      final scratch = Directory('${dir.path}/scratch')..createSync();
      final local = File('${scratch.path}/photo.jpg')
        ..writeAsStringSync('jpeg-bytes');
      await store.enqueue(
        assetId: 'asset-1',
        fileName: 'photo.jpg',
        byteSize: local.lengthSync(),
        modifiedAtMs: 1,
        targetRootId: nasd.defaultFilesRootId,
        targetDirWire: 'photos',
      );
      final materializing = FakePhotoSource();
      materializing.setAccess(PhotoAccessState.granted);
      materializing.addAlbum('alb-1', 'album');
      materializing.addAsset(
        'alb-1',
        const PhotoAsset(
          id: 'asset-1',
          fileName: 'photo.jpg',
          byteSize: 10,
          modifiedAtMs: 1,
        ),
        local.path,
      );
      // Hand the coordinator a source that returns our local file.
      final iosCoordinator = PhotoBackupCoordinator(
        store: store,
        sessionFactory: factory,
        vault: vault,
        registry: registry,
        instanceId: 'nas-1',
        source: materializing,
        conditions: ExecutionConditions(
          background: BackgroundExecutionMode.unbound,
          power: const PowerState(powerSaveMode: null, unbound: true),
        ),
        powerProbe: _FakePowerProbe(),
        scratchDir: scratch.path,
        channel: channel,
      );
      iosCoordinator.bindLiveClient(session.client);
      final refusal = await iosCoordinator.enqueueBackground();
      expect(refusal, isNull);
      expect(enqueued, hasLength(1));
      expect(enqueued.single['taskId'], 'asset-1');
      expect(enqueued.single['targetRel'], 'photos/photo.jpg');
      // The session cookies are read under /api (the API's own scope) and
      // ride the bridge for the native tus legs.
      final apiUri = Uri.parse('${nasd.url}/api/');
      final expectedCsrf =
          session.client.jar.valueFor(apiUri, 'naslo_csrf') ?? '';
      expect(expectedCsrf, isNotEmpty);
      expect(enqueued.single['csrf'], expectedCsrf);
      expect(enqueued.single['cookie'], contains('naslo_session='));
      // The queue itself never crosses the bridge.
      expect(enqueued.single.containsKey('tasks'), isFalse);
      iosCoordinator.dispose();
    } finally {
      await nasd.stop();
    }
  });

  test('taskState reports settle the row through the store (never a fabricated publish)', () async {
    final coordinator = buildCoordinator();
    await store.enqueue(
      assetId: 'asset-2',
      fileName: 'p.jpg',
      byteSize: 10,
      modifiedAtMs: 1,
      targetRootId: 'spc-1',
      targetDirWire: 'photos',
    );
    await store.patch('asset-2',
        status: PhotoBackupStatus.active, sessionUid: 'tus-1');
    // An OS-reported end is never a publish proof: only the proven settle
    // path moves the row. Simulate the native 'interrupted' report.
    // Drive the coordinator's handler directly with the platform's report.
    await coordinator.onPlatformCallForTest(MethodCall('taskState', <String, Object?>{
      'taskId': 'asset-2',
      'state': 'interrupted',
      'reason': 'the window ended',
    }));
    // Interrupted keeps the row queued WITH its server anchors.
    final row = store.taskFor('asset-2')!;
    expect(row.status, PhotoBackupStatus.queued);
    expect(row.sessionUid, 'tus-1');
    coordinator.dispose();
  });

  test('the conditions probe reports the real service fact', () async {
    messenger.setMockMethodCallHandler(conditionsChannel, (call) async {
      if (call.method == 'backgroundMode') return {'mode': 'budgetedBackground'};
      return null;
    });
    final probe = NativeBackgroundExecutionProbe(channel: conditionsChannel);
    expect(await probe.inspect(), BackgroundExecutionMode.budgetedBackground);
    messenger.setMockMethodCallHandler(conditionsChannel, (call) async {
      if (call.method == 'backgroundMode') return {'mode': 'foregroundOnly'};
      return null;
    });
    expect(await probe.inspect(), BackgroundExecutionMode.foregroundOnly);
  });

  test('the iOS handoff ensures the destination folder before handing the '
      'row over (naslo-jjmh) - the native tus legs never meet an absent '
      'parent', () async {
    final nasd = FakeNasd();
    await nasd.start();
    try {
      final handoff = <Map<String, Object?>>[];
      messenger.setMockMethodCallHandler(channel, (call) async {
        if (call.method == 'enqueue') {
          handoff.add((call.arguments as Map).cast<String, Object?>());
          return true;
        }
        return null;
      });
      // A REAL live session over the contract-pin fake (the ensure legs
      // are actual stat/mkdir wire calls, not mocks of the client).
      final session = factory.open(
        NasInstance(id: 'nas-1', name: 'nas', baseUrl: nasd.url),
      );
      await session.client.login(loginName: 'admin', password: 'correct horse');
      final scratch = Directory('${dir.path}/scratch2')..createSync();
      final local = File('${scratch.path}/photo.jpg')
        ..writeAsStringSync('jpeg-bytes');
      final source = FakePhotoSource();
      source.setAccess(PhotoAccessState.granted);
      source.addAlbum('alb-1', 'album');
      source.addAsset(
        'alb-1',
        const PhotoAsset(
          id: 'asset-ios-1',
          fileName: 'photo.jpg',
          byteSize: 10,
          modifiedAtMs: 1,
        ),
        local.path,
      );
      final coordinator = PhotoBackupCoordinator(
        store: store,
        sessionFactory: factory,
        vault: vault,
        registry: registry,
        instanceId: 'nas-1',
        source: source,
        conditions: ExecutionConditions(
          background: BackgroundExecutionMode.unbound,
          power: const PowerState(powerSaveMode: null, unbound: true),
        ),
        powerProbe: _FakePowerProbe(),
        scratchDir: scratch.path,
        channel: channel,
      );
      coordinator.bindLiveClient(session.client);
      await store.enqueue(
        assetId: 'asset-ios-1',
        fileName: 'photo.jpg',
        byteSize: local.lengthSync(),
        modifiedAtMs: 1,
        targetRootId: nasd.defaultFilesRootId,
        targetDirWire: 'photos',
      );
      expect(nasd.fsDirs.contains('photos'), isFalse);

      final refusal = await coordinator.enqueueBackground();

      expect(refusal, isNull);
      expect(
        nasd.fsDirs.contains('photos'),
        isTrue,
        reason: 'the folder was ensured BEFORE the native handoff',
      );
      expect(handoff, hasLength(1));
      expect(handoff.single['targetRel'], 'photos/photo.jpg');
      coordinator.dispose();
    } finally {
      await nasd.stop();
    }
  });

  test(
    'the native two-key creation shape (no sha256) is refused typed — the '
    'iOS background leg must send the digest (naslo-yytc)',
    () async {
      final nasd = FakeNasd();
      await nasd.start();
      try {
        final session = factory.open(
          NasInstance(id: 'nas-1', name: 'nas', baseUrl: nasd.url),
        );
        await session.client.login(
            loginName: 'admin', password: 'correct horse');
        final apiUri = nasd.url.resolve('/api/v1/uploads/');
        final cookie = session.client.resourceCookieHeader(apiUri) ?? '';
        final csrf = session.client.jar.valueFor(apiUri, 'naslo_csrf') ?? '';

        // The shape TusBackgroundUploader.swift sent before the fix:
        // rootId + path, no digest. Pinned here so the wire contract
        // (and the fake that mirrors it) keeps refusing it typed — the
        // native leg can never drift back to a digest-less creation.
        String b64(String s) => base64Encode(utf8.encode(s));
        final http = HttpClient();
        try {
          final req = await http.openUrl('POST', apiUri);
          req.headers.set('Tus-Resumable', '1.0.0');
          req.headers.set('Upload-Length', '3');
          req.headers.set(
            'Upload-Metadata',
            'rootId ${b64(nasd.defaultFilesRootId)}'
            ',path ${b64('photos/a.jpg')}',
          );
          req.headers.set('Cookie', cookie);
          req.headers.set('X-CSRF-Token', csrf);
          final res = await req.close();
          final body = await utf8.decoder.bind(res).join();
          expect(res.statusCode, 422);
          expect(body, contains('SCHEMA_INVALID'));
          expect(body, contains('sha256'));
        } finally {
          http.close();
        }

        // The three-key shape (what the fixed native leg sends) is
        // accepted: same request plus the digest key.
        final http2 = HttpClient();
        try {
          final req = await http2.openUrl('POST', apiUri);
          req.headers.set('Tus-Resumable', '1.0.0');
          req.headers.set('Upload-Length', '3');
          req.headers.set(
            'Upload-Metadata',
            'rootId ${b64(nasd.defaultFilesRootId)}'
                ',path ${b64('photos/a.jpg')}'
                ',sha256 ${b64('a'.padRight(64, '0'))}',
          );
          req.headers.set('Cookie', cookie);
          req.headers.set('X-CSRF-Token', csrf);
          final res = await req.close();
          await res.drain<void>();
          expect(res.statusCode, 201,
              reason: 'the digest-bearing creation is accepted');
        } finally {
          http2.close();
        }
      } finally {
        await nasd.stop();
      }
    },
  );

  // naslo-21cc3:owner 切 background 时前台 runner 必须先在服务端 frontier
  // 停住,否则 enqueueBackground 取走的 queued 行仍被前台 drain 消费——同一
  // 资产两个 TUS 会话并发(双消费)。钉测:arm 时前台 drain 让出 queued 行。
  test(
    'arming the background run freezes the foreground drain before the '
    'handoff: no queued row is consumed twice (naslo-21cc3)',
    () async {
      debugDefaultTargetPlatformOverride = TargetPlatform.iOS;
      addTearDown(() => debugDefaultTargetPlatformOverride = null);
      final nasd = FakeNasd();
      await nasd.start();
      try {
        final enqueued = <String>[];
        messenger.setMockMethodCallHandler(channel, (call) async {
          if (call.method == 'enqueue') {
            enqueued.add((call.arguments as Map)['taskId']! as String);
            return true;
          }
          return null;
        });
        final session = factory.open(
          NasInstance(id: 'nas-1', name: 'nas', baseUrl: nasd.url),
        );
        await session.client.login(
            loginName: 'admin', password: 'correct horse');
        final scratch = Directory('${dir.path}/scratch-arm')..createSync();
        final source = FakePhotoSource();
        source.setAccess(PhotoAccessState.granted);
        source.addAlbum('alb-1', 'album');
        for (final id in ['asset-arm-1', 'asset-arm-2']) {
          final local = File('${scratch.path}/$id.jpg')
            ..writeAsBytesSync(List<int>.generate(200, (i) => (i * 7) % 251));
          source.addAsset(
            'alb-1',
            PhotoAsset(
              id: id,
              fileName: '$id.jpg',
              byteSize: 200,
              modifiedAtMs: 1,
            ),
            local.path,
          );
          await store.enqueue(
            assetId: id,
            fileName: '$id.jpg',
            byteSize: 200,
            modifiedAtMs: 1,
            targetRootId: nasd.defaultFilesRootId,
            targetDirWire: 'photos',
          );
        }
        final coordinator = PhotoBackupCoordinator(
          store: store,
          sessionFactory: factory,
          vault: vault,
          registry: registry,
          instanceId: 'nas-1',
          source: source,
          conditions: ExecutionConditions(
            background: BackgroundExecutionMode.unbound,
            power: const PowerState(powerSaveMode: null, unbound: true),
          ),
          powerProbe: _FakePowerProbe(),
          scratchDir: scratch.path,
          chunkSize: 64,
          channel: channel,
        );
        coordinator.bindLiveClient(session.client);
        addTearDown(coordinator.dispose);

        // A foreground leg is PROVABLY mid-air (chunk 2 waits on the fake
        // server) when the user arms the background run.
        nasd.armChunkHold(2);
        final draining = coordinator.runner.drain();
        await nasd.chunkHeld!.future;

        final arm = coordinator.ownerBackground();
        String? refusal;
        try {
          await pumpEventQueue();
          // The handoff has already flipped the owner gate (the pass yields
          // at the next chunk boundary) while the leg is still mid-air.
          expect(coordinator.owner, PhotoBackupOwner.background,
              reason: 'the owner handoff is explicit and takes effect before '
                  'the bridge is fed');
        } finally {
          nasd.releaseChunkHold();
          refusal = await arm;
          await draining;
        }

        expect(refusal, isNull);
        expect(coordinator.backgroundArmed, isTrue);
        expect(coordinator.owner, PhotoBackupOwner.background);
        expect(coordinator.runner.draining, isFalse,
            reason: 'the handoff barrier waited for the pass to yield');
        expect(
          nasd.uploads.length,
          1,
          reason: 'the stopped foreground leg is the ONLY tus session; without '
              'the barrier the drain consumes row 2 while the native side '
              'does too (two sessions for one asset)',
        );
        expect(
          enqueued.toSet(),
          {'asset-arm-1', 'asset-arm-2'},
          reason: 'the handoff receives every row still queued; the stopped '
              'leg itself is NOT re-consumed by the foreground pass (that '
              'was the double-consumption race)',
        );
        final stopped = store.taskFor('asset-arm-1')!;
        expect(stopped.status, PhotoBackupStatus.queued);
        expect(stopped.frontier, inInclusiveRange(1, 199));
        expect(stopped.sessionUid, isNotNull,
            reason: 'the paused leg keeps its server anchor in keep mode');
        expect(store.taskFor('asset-arm-2')!.status, PhotoBackupStatus.queued);

        // The owner gate holds for the whole handoff: a foreground drain
        // call (the screen resuming, a stray enqueue drain) must not open a
        // second consumer on the handed row while the native side walks it.
        await coordinator.runner.drain();
        expect(
          nasd.uploads.length,
          1,
          reason: 'a foreground pass during the background handoff is a '
              'no-op on the native row - the background owner holds it',
        );
        expect(store.taskFor('asset-arm-2')!.status, PhotoBackupStatus.queued);

        // The native receipt ends its ownership: the row is available
        // work again (the window ended with it still queued).
        await coordinator.onPlatformCallForTest(MethodCall('taskState', {
          'taskId': 'asset-arm-2',
          'state': 'interrupted',
          'reason': 'the window ended',
        }));
        expect(coordinator.owner, PhotoBackupOwner.background,
            reason: 'the receipt does not silently return ownership');
      } finally {
        await nasd.stop();
      }
    },
  );

  // naslo-hqiy0 ②:关页不再是停止入口后,显式停止必须真的停掉平台机制并
  // keep-pause 队列。会话结束(dispose)同样释放已 arm 的执行窗口。
  test('stopping the run disarms the platform mechanism and keep-pauses the '
      'queue; the session end releases an armed run too (naslo-hqiy0)',
      () async {
    final calls = <String>[];
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call.method);
      if (call.method == 'start') return true;
      return null;
    });
    final coordinator = buildCoordinator();
    await store.enqueue(
      assetId: 'asset-stop',
      fileName: 'p.jpg',
      byteSize: 10,
      modifiedAtMs: 1,
      targetRootId: 'spc-1',
      targetDirWire: 'photos',
    );
    expect(await coordinator.ownerBackground(), isNull);
    expect(coordinator.backgroundArmed, isTrue);
    await coordinator.stopBackground();
    expect(calls, containsAllInOrder(['start', 'stop']));
    expect(coordinator.backgroundArmed, isFalse);
    coordinator.dispose();
  });

  // naslo-hqiy0 ③:Dart 侧从不 invokeMethod('progress'),Android 通知恒
  // 「0 / 0」。钉测:settle 一行后,progress tick 带着队列事实落到平台。
  test('a settled row reports the queue counter to the platform '
      '(naslo-hqiy0 - the notification is no longer stuck at 0 / 0)',
      () async {
    final ticks = <Map<String, Object?>>[];
    messenger.setMockMethodCallHandler(channel, (call) async {
      if (call.method == 'start') return true;
      if (call.method == 'progress') {
        ticks.add((call.arguments as Map).cast<String, Object?>());
      }
      return null;
    });
    final coordinator = buildCoordinator();
    addTearDown(coordinator.dispose);
    await store.enqueue(
      assetId: 'asset-tick',
      fileName: 'p.jpg',
      byteSize: 10,
      modifiedAtMs: 1,
      targetRootId: 'spc-1',
      targetDirWire: 'photos',
    );
    expect(await coordinator.ownerBackground(), isNull);
    await coordinator.runner.drain();

    expect(ticks, isNotEmpty,
        reason: 'the completion observation must reach the platform');
    expect(ticks.last['total'], 1);
    expect(ticks.last['done'], 1,
        reason: 'one settled row of one row: the counter is from the queue '
            'facts, never an invented number');
  });

  // naslo-hqiy0 ①:drain 排空观察 = store.pendingCount == 0 时停后台机制。
  // 走会话级入口(页面关闭后队列仍由会话拥有),arm → 排空 → 自停。
  test('the session drain stops an armed mechanism once the queue is '
      'provably empty (naslo-hqiy0 ① - no eternal dataSync notification)',
      () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.android;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);
    final nasd = FakeNasd();
    await nasd.start();
    try {
      const appChannel = MethodChannel('dev.naslo/photos-backup');
      final calls = <String>[];
      messenger.setMockMethodCallHandler(appChannel, (call) async {
        calls.add(call.method);
        if (call.method == 'start') return true;
        return null;
      });
      addTearDown(
        () => messenger.setMockMethodCallHandler(appChannel, null),
      );
      final session = factory.open(
        NasInstance(id: 'nas-1', name: 'nas', baseUrl: nasd.url),
      );
      await session.client.login(
          loginName: 'admin', password: 'correct horse');
      final scratch = Directory('${dir.path}/scratch-turn')..createSync();
      final local = File('${scratch.path}/turn.jpg')
        ..writeAsBytesSync(List<int>.generate(200, (i) => (i * 7) % 251));
      final source = FakePhotoSource();
      source.setAccess(PhotoAccessState.granted);
      source.addAlbum('alb-1', 'album');
      source.addAsset(
        'alb-1',
        PhotoAsset(
          id: 'asset-turn',
          fileName: 'turn.jpg',
          byteSize: 200,
          modifiedAtMs: 1,
        ),
        local.path,
      );
      // A store of this test's own: the session runtime owns and disposes
      // it (the shared fixture store is the outer tearDown's to release).
      final turnDir = Directory('${dir.path}/queue-turn')..createSync();
      final turnStore = photoBackupStoreInDir(turnDir.path);
      final runtime = PhotoBackupSession(
        instance: NasInstance(
            id: 'nas-1', name: 'nas', baseUrl: nasd.url),
        client: session.client,
        storage:
            PhotoBackupStorage(store: turnStore, scratchDir: scratch.path),
        source: source,
        backgroundProbe: FakeBackgroundExecutionProbe(),
        powerProbe: _FakePowerProbe(),
        chunkSize: 64,
        sessionFactory: factory,
        vault: vault,
        registry: registry,
      );
      addTearDown(runtime.dispose);
      await runtime.ensureLoaded();
      await turnStore.enqueue(
        assetId: 'asset-turn',
        fileName: 'turn.jpg',
        byteSize: 200,
        modifiedAtMs: 1,
        targetRootId: nasd.defaultFilesRootId,
        targetDirWire: 'photos',
      );
      expect(await runtime.coordinator!.ownerBackground(), isNull);
      expect(runtime.coordinator!.backgroundArmed, isTrue);

      await runtime.drain();

      expect(turnStore.pendingCount, 0);
      expect(
          turnStore.taskFor('asset-turn')!.status, PhotoBackupStatus.committed);
      expect(calls, contains('stop'),
          reason: 'the drain completion observation stops the platform run');
      expect(runtime.coordinator!.backgroundArmed, isFalse);
    } finally {
      await nasd.stop();
    }
  });

  // naslo-0cx7x ②:登出/401 撞在途上传。_teardownLocal 在关传输前先
  // keep-pause 并 await 让出;否则 client.close(force) 让引擎抛
  // "Client is closed",整行被误标 failed。正确语义:保持 queued 带锚。
  test('a session teardown during an in-flight leg keeps the row queued '
      'with its server anchor (never a fabricated transport failure)',
      () async {
    final nasd = FakeNasd();
    await nasd.start();
    try {
      final session = factory.open(
        NasInstance(id: 'nas-1', name: 'nas', baseUrl: nasd.url),
      );
      await session.client.login(
          loginName: 'admin', password: 'correct horse');
      final scratch = Directory('${dir.path}/scratch-teardown')..createSync();
      final local = File('${scratch.path}/tear.jpg')
        ..writeAsBytesSync(List<int>.generate(200, (i) => (i * 7) % 251));
      final source = FakePhotoSource();
      source.setAccess(PhotoAccessState.granted);
      source.addAlbum('alb-1', 'album');
      source.addAsset(
        'alb-1',
        const PhotoAsset(
          id: 'asset-tear',
          fileName: 'tear.jpg',
          byteSize: 200,
          modifiedAtMs: 1,
        ),
        local.path,
      );
      final queueDir = Directory('${dir.path}/queue-teardown')..createSync();
      final teardownStore = photoBackupStoreInDir(queueDir.path);
      final runtime = PhotoBackupSession(
        instance: NasInstance(id: 'nas-1', name: 'nas', baseUrl: nasd.url),
        client: session.client,
        storage: PhotoBackupStorage(
            store: teardownStore, scratchDir: scratch.path),
        source: source,
        backgroundProbe: FakeBackgroundExecutionProbe(),
        powerProbe: _FakePowerProbe(),
        chunkSize: 64,
      );
      final sessions = PhotoBackupSessionRegistry()..attach(runtime);
      addTearDown(() => sessions.close('nas-1'));
      await runtime.ensureLoaded();
      await teardownStore.enqueue(
        assetId: 'asset-tear',
        fileName: 'tear.jpg',
        byteSize: 200,
        modifiedAtMs: 1,
        targetRootId: nasd.defaultFilesRootId,
        targetDirWire: 'photos',
      );

      // A leg is provably mid-air when the teardown starts.
      nasd.armChunkHold(2);
      final draining = runtime.drain();
      await nasd.chunkHeld!.future;

      // The teardown ordering: keep-pause FIRST (that is the flag which
      // tells the runner "our own transport close is a pause, not a server
      // verdict"), then the transport closes. The held chunk is still in
      // flight at that instant - exactly the logout/401 race - so its leg
      // dies from OUR close, not from anything the server said.
      sessions.pauseForTeardown('nas-1');
      session.close();
      nasd.releaseChunkHold();
      await draining;

      final row = teardownStore.taskFor('asset-tear')!;
      expect(row.status, PhotoBackupStatus.queued,
          reason: 'our own teardown is a pause, not an upload failure');
      expect(row.sessionUid, isNotNull,
          reason: 'the server session survives the logout; a resume re-opens '
              'it (the frontier field is a display copy - the server offset '
              'is the authority on the next HEAD)');
      expect(row.errorCode, isNull);
      expect(row.errorMessage, isNull);
      expect(row.localCode, isNull);
      expect(nasd.fsFiles['photos/tear.jpg'], isNull);
    } finally {
      await nasd.stop();
    }
  });

  // naslo-1p17n①:ownerBackground() 的 iOS 分支经 enqueueBackground() 提前
  // 返回,修前到不了 ownerBackground() 末尾的 setMethodCallHandler——native
  // 上传器的回执(taskState/sessionEventsFinished)找不到 Dart handler,行
  // 状态永不落库。钉测:iOS 平台形态下完整走 ownerBackground()(不是直调
  // enqueueBackground),成功后 native→Dart 回执必须能驱动行状态机。
  test('the iOS arm path leaves the native receipt handler registered (naslo-1p17n)', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.iOS;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);
    final nasd = FakeNasd();
    await nasd.start();
    try {
      messenger.setMockMethodCallHandler(channel, (call) async {
        if (call.method == 'enqueue') return true;
        return null;
      });
      final session = factory.open(
        NasInstance(id: 'nas-1', name: 'nas', baseUrl: nasd.url),
      );
      await session.client.login(loginName: 'admin', password: 'correct horse');
      final scratch = Directory('${dir.path}/scratch2')..createSync();
      final local = File('${scratch.path}/photo.jpg')
        ..writeAsStringSync('jpeg-bytes');
      await store.enqueue(
        assetId: 'asset-ios',
        fileName: 'photo.jpg',
        byteSize: local.lengthSync(),
        modifiedAtMs: 1,
        targetRootId: nasd.defaultFilesRootId,
        targetDirWire: 'photos',
      );
      final materializing = FakePhotoSource();
      materializing.setAccess(PhotoAccessState.granted);
      materializing.addAlbum('alb-1', 'album');
      materializing.addAsset(
        'alb-1',
        const PhotoAsset(
          id: 'asset-ios',
          fileName: 'photo.jpg',
          byteSize: 10,
          modifiedAtMs: 1,
        ),
        local.path,
      );
      final coordinator = PhotoBackupCoordinator(
        store: store,
        sessionFactory: factory,
        vault: vault,
        registry: registry,
        instanceId: 'nas-1',
        source: materializing,
        conditions: ExecutionConditions(
          background: BackgroundExecutionMode.unbound,
          power: const PowerState(powerSaveMode: null, unbound: true),
        ),
        powerProbe: _FakePowerProbe(),
        scratchDir: scratch.path,
        channel: channel,
      );
      coordinator.bindLiveClient(session.client);
      addTearDown(coordinator.dispose);
      final refusal = await coordinator.ownerBackground();
      expect(refusal, isNull, reason: 'the iOS arm path must succeed');
      expect(coordinator.backgroundArmed, isTrue);
      // native→Dart 回执经真实通道送达:taskState(failed) 必须驱动行状态
      // 机(修前 handler 未注册,回执被静默丢弃,行恒 queued)。
      final codec = const StandardMethodCodec();
      await messenger.handlePlatformMessage(
        channel.name,
        codec.encodeMethodCall(const MethodCall('taskState', {
          'taskId': 'asset-ios',
          'state': 'failed',
          'reason': 'test receipt',
        })),
            (ByteData? data) {},
      );
      final row = store.taskFor('asset-ios');
      expect(row, isNotNull, reason: 'the queued row must still exist');
      expect(row!.status, PhotoBackupStatus.failed,
          reason: 'the native receipt must reach the Dart state machine');
      expect(row.errorMessage, 'test receipt');
    } finally {
      await nasd.stop();
    }
  });
}

class _FakePowerProbe implements PowerStateProbe {
  @override
  Future<PowerState> inspect() async =>
      const PowerState(powerSaveMode: false, unbound: false);
}

class _MemoryRegistryStore implements NasRegistryStore {
  _MemoryRegistryStore(this._raw);

  final String _raw;

  @override
  Future<String?> load() async => _raw;

  @override
  Future<void> save(String json) async {}
}
