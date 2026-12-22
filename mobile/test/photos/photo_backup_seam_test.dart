/*
 * Photo backup queue seam pins (naslo-0t4.5.6, T5) against the loopback
 * contract-pin nasd - the queue layer over the REUSED T4 engine:
 *
 *   persistence : the queue index survives a "process death" (a fresh
 *                 store over the same directory reloads rows and anchors
 *                 field-for-field; tri-state outcomes never fold).
 *   resume leg  : a mid-air pause keeps the SERVER session (keep mode);
 *                 a fresh process reopens THE SAME session - create is
 *                 never replayed - and continues from the SERVER
 *                 frontier; a session the server closed is a proven fact
 *                 with ONE bounded re-create per pass, never a blind
 *                 loop; drifted asset bytes refuse typed (asset-changed),
 *                 a vanished asset refuses typed (asset-gone).
 *   uncertain   : a 503 commit parks the row UNCERTAIN with the server
 *                 evidence; CONFIRM settles committed.
 *   three honest: power-save ON pauses the queue (observed, injected),
 *                 OFF re-observation resumes; hygiene - the persisted
 *                 index can never carry credential material
 *                 (PushContentPolicy detector on the on-disk bytes).
 *
 * The deterministic mid-leg halt is FakeNasd.armChunkHold (no sleeps).
 */
import 'dart:convert' show jsonDecode;
import 'dart:io' show Directory, File;

import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/photos/device_conditions.dart';
import 'package:naslo_mobile/src/photos/photo_backup_runner.dart';
import 'package:naslo_mobile/src/photos/photo_backup_store.dart';
import 'package:naslo_mobile/src/photos/photo_source.dart';
import 'package:naslo_mobile/src/push/push_content_policy.dart'
    show PushContentPolicy, SensitiveContentClass;

import '../helpers/fake_nasd.dart';

void main() {
  late FakeNasd nasd;
  late NasdClient client;
  late Directory scratch; // asset source files + engine scratch
  late Directory queueDir; // the per-instance queue index directory
  late FakePhotoSource source;
  late FakePowerStateProbe powerProbe;
  late PhotoBackupStore store;
  late PhotoBackupRunner runner;

  /// 200 deterministic bytes -> 64+64+64+8: four chunks at the 64-byte
  /// test budget, small enough to hold any chunk mid-air.
  List<int> bytes200() => List<int>.generate(200, (i) => (i * 7) % 251);

  Future<PhotoAsset> seedAsset({
    String id = 'asset-1',
    String name = 'IMG_0001.jpg',
    List<int>? bytes,
  }) async {
    final content = bytes ?? bytes200();
    final src = File('${scratch.path}/src-$id.bin');
    await src.writeAsBytes(content);
    final asset = PhotoAsset(
      id: id,
      fileName: name,
      byteSize: content.length,
      modifiedAtMs: 1700000000000,
    );
    source.addAlbum('cam', '相机');
    source.addAsset('cam', asset, src.path);
    return asset;
  }

  Future<void> enqueueAsset(PhotoAsset asset, {String dir = 'photos'}) async =>
      store.enqueue(
        assetId: asset.id,
        fileName: asset.fileName,
        byteSize: asset.byteSize,
        modifiedAtMs: asset.modifiedAtMs,
        // Resolved through the enumeration face, exactly like the UI
        // (naslo-i6yt); the fake's registered root is never a client
        // literal.
        targetRootId: (await client.filesRoots()).roots.single.id,
        targetDirWire: dir,
      );

  PhotoBackupRunner newRunner(PhotoBackupStore forStore) => PhotoBackupRunner(
    store: forStore,
    client: client,
    source: source,
    conditions: ExecutionConditions(
      background: BackgroundExecutionMode.unbound,
      power: const PowerState(powerSaveMode: null, unbound: true),
    ),
    powerProbe: powerProbe,
    scratchDir: '${scratch.path}/scratch',
    chunkSize: 64,
  );

  /// The process-death composite: nothing in memory survives - a fresh
  /// store over the SAME directory plus a fresh runner.
  (PhotoBackupStore, PhotoBackupRunner) reborn() {
    final store2 = photoBackupStoreInDir(queueDir.path);
    return (store2, newRunner(store2));
  }

  /// Pause the running drain at a PROVEN mid-air point: chunk [nth] waits
  /// on the fake server, the test flips the user pause, releases. The
  /// leg stops cooperatively in keep mode (session + frontier intact).
  Future<void> pauseMidAir(PhotoBackupRunner r, {int atChunk = 2}) async {
    nasd.armChunkHold(atChunk);
    final draining = r.drain();
    await nasd.chunkHeld!.future;
    r.pause(PhotoQueuePause.user);
    nasd.releaseChunkHold();
    await draining;
  }

  setUp(() async {
    nasd = FakeNasd();
    await nasd.start();
    client = NasdClient.connect(nasd.url);
    scratch = await Directory.systemTemp.createTemp('naslo-t5-assets');
    queueDir = await Directory.systemTemp.createTemp('naslo-t5-queue');
    source = FakePhotoSource();
    source.setAccess(PhotoAccessState.granted);
    powerProbe = FakePowerStateProbe();
    store = photoBackupStoreInDir(queueDir.path);
    await store.load();
    runner = newRunner(store);
    await client.login(loginName: 'admin', password: 'correct horse');
  });

  tearDown(() async {
    client.close();
    await nasd.stop();
    await scratch.delete(recursive: true);
    await queueDir.delete(recursive: true);
  });

  group('persistent queue basics', () {
    test('a fresh enqueue runs the five steps and lands committed with the '
        'published anchor', () async {
      final asset = await seedAsset();
      await enqueueAsset(asset);
      expect(store.pendingCount, 1);

      await runner.drain();

      final row = store.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.committed);
      expect(row.publishedPath, 'photos/IMG_0001.jpg');
      expect(nasd.fsFiles['photos/IMG_0001.jpg'], bytes200());
      expect(store.pendingCount, 0);
    });

    test(
      'rows and anchors reload field-for-field; tri-state never folds',
      () async {
        final a = await seedAsset(id: 'asset-a', name: 'A.jpg');
        final b = await seedAsset(id: 'asset-b', name: 'B.jpg');
        final c = await seedAsset(id: 'asset-c', name: 'C.jpg');
        await enqueueAsset(a);
        await enqueueAsset(b);
        await enqueueAsset(c);
        await store.patch(
          a.id,
          status: PhotoBackupStatus.committed,
          publishedPath: 'photos/A.jpg',
        );
        await store.patch(
          b.id,
          status: PhotoBackupStatus.uncertain,
          sessionUid: 'upl-x',
          errorCode: 'OPERATION_UNCERTAIN',
          errorMessage: 'upload: commit outcome unproven',
        );
        await store.patch(
          c.id,
          status: PhotoBackupStatus.failed,
          localCode: PhotoQueueLocalCodes.assetGone,
        );

        final (store2, _) = reborn();
        await store2.load();

        final ra = store2.taskFor(a.id)!;
        expect(ra.status, PhotoBackupStatus.committed);
        expect(ra.publishedPath, 'photos/A.jpg');
        final rb = store2.taskFor(b.id)!;
        expect(
          rb.status,
          PhotoBackupStatus.uncertain,
          reason: 'UNCERTAIN reloads as UNCERTAIN, never folded',
        );
        expect(rb.sessionUid, 'upl-x');
        expect(rb.errorCode, 'OPERATION_UNCERTAIN');
        expect(rb.errorMessage, 'upload: commit outcome unproven');
        final rc = store2.taskFor(c.id)!;
        expect(rc.status, PhotoBackupStatus.failed);
        expect(rc.localCode, PhotoQueueLocalCodes.assetGone);
      },
    );

    test('a row left active by a process death normalizes to queued with '
        'its anchor intact', () async {
      final asset = await seedAsset();
      await enqueueAsset(asset);
      await store.patch(
        asset.id,
        status: PhotoBackupStatus.active,
        sessionUid: 'upl-9',
        digest: 'deadbeef',
        frontier: 64,
      );

      final (store2, runner2) = reborn();
      await store2.load();
      await runner2.normalizeAfterRestart();

      final row = store2.taskFor(asset.id)!;
      expect(
        row.status,
        PhotoBackupStatus.queued,
        reason: 'nothing is running right now; queued is the honest state',
      );
      expect(row.sessionUid, 'upl-9');
      expect(row.digest, 'deadbeef');
      expect(row.frontier, 64);
    });

    test('a legacy row without a resolved root refuses typed on the create '
        'leg - no root is ever guessed (naslo-i6yt)', () async {
      final asset = await seedAsset();
      // Hand-persist the OLD index shape (pre-naslo-i6yt: no targetRootId,
      // no session anchor - a create leg, not a resume leg).
      await File('${queueDir.path}/photo_backup.json').writeAsString(
        '{"tasks":[{"assetId":"${asset.id}","fileName":"${asset.fileName}",'
        '"byteSize":${asset.byteSize},"modifiedAtMs":${asset.modifiedAtMs},'
        '"targetDirWire":"photos","enqueuedAt":"2026-01-01T00:00:00.000Z"}]}',
      );
      final (store2, runner2) = reborn();
      await store2.load();

      await runner2.drain();

      final row = store2.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.failed);
      expect(row.localCode, PhotoQueueLocalCodes.rootUnresolved);
      expect(
        nasd.log.where((r) => r.path == '/api/v1/uploads/'),
        isEmpty,
        reason: 'the create never ran: there is no root to name',
      );
    });
  });

  group('the cross-process resume leg', () {
    test(
      'mid-air pause keeps the server session; a fresh process reopens '
      'THE SAME session from the server frontier (create never replayed)',
      () async {
        final asset = await seedAsset();
        await enqueueAsset(asset);

        await pauseMidAir(runner);

        final paused = store.taskFor(asset.id)!;
        expect(paused.status, PhotoBackupStatus.queued);
        expect(paused.sessionUid, isNotNull);
        expect(paused.digest, isNotNull);
        expect(
          paused.frontier,
          inInclusiveRange(1, 199),
          reason: 'the anchor is a server-confirmed frontier, not the total',
        );
        expect(nasd.uploads.length, 1);
        expect(
          nasd.uploads.values.single.frontier,
          paused.frontier,
          reason: 'the row anchor mirrors the SERVER frontier',
        );

        // ---- process death: fresh store + fresh runner over the same dir
        final (store2, runner2) = reborn();
        await store2.load();
        await runner2.drain();

        expect(
          nasd.uploads.length,
          1,
          reason:
              'the resume leg reopens THE SAME session; create is never '
              'replayed against a live session',
        );
        final row = store2.taskFor(asset.id)!;
        expect(row.status, PhotoBackupStatus.committed);
        expect(nasd.fsFiles['photos/IMG_0001.jpg'], bytes200());
        expect(nasd.uploads.values.single.bytes, bytes200());
      },
    );

    test('a session the server closed (idle GC) is a proven fact: revert '
        'to queued and re-create exactly once, then commit', () async {
      final asset = await seedAsset();
      await enqueueAsset(asset);
      await pauseMidAir(runner);

      // The server's idle-GC sweep closes the abandoned session.
      nasd.uploads[store.taskFor(asset.id)!.sessionUid!]!.state = 'ABORTED';

      final (store2, runner2) = reborn();
      await store2.load();
      await runner2.drain();

      expect(
        nasd.uploads.length,
        2,
        reason: 'one closed session -> ONE bounded re-create',
      );
      final row = store2.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.committed);
      expect(nasd.fsFiles['photos/IMG_0001.jpg'], bytes200());
    });

    test('a pause during the re-created leg stops the pass - the row '
        'already had its one re-create (no blind loop)', () async {
      final asset = await seedAsset();
      await enqueueAsset(asset);
      await pauseMidAir(runner);
      nasd.uploads[store.taskFor(asset.id)!.sessionUid!]!.state = 'ABORTED';

      final (store2, runner2) = reborn();
      await store2.load();
      // The terminated resource is 404 at HEAD, so the first PATCH belongs
      // to the bounded re-created leg.
      nasd.armChunkHold(1);
      final draining = runner2.drain();
      await nasd.chunkHeld!.future;
      expect(
        nasd.uploads.length,
        2,
        reason: 'the re-created session exists and is mid-air',
      );
      runner2.pause(PhotoQueuePause.user);
      nasd.releaseChunkHold();
      await draining;

      expect(
        nasd.uploads.length,
        2,
        reason:
            'the pass stops after the re-created leg pauses again - '
            'never a blind re-create loop',
      );
      final row = store2.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.queued);
      expect(
        row.sessionUid,
        nasd.uploads.keys.last,
        reason: 'the row carries the LIVE second session as its anchor',
      );
      expect(runner2.pauseReason, PhotoQueuePause.user);
    });

    test('asset bytes drifted since the session opened: typed local '
        'refusal (asset-changed), nothing new sent', () async {
      final asset = await seedAsset();
      await enqueueAsset(asset);
      await pauseMidAir(runner);
      final uid = store.taskFor(asset.id)!.sessionUid!;
      final stagedBefore = nasd.uploads[uid]!.bytes.length;

      // The asset changed on-device between the pause and the resume.
      await File(
        source.sourceOf(asset.id),
      ).writeAsBytes(List<int>.generate(200, (i) => 255 - i));

      final (store2, runner2) = reborn();
      await store2.load();
      await runner2.drain();

      final row = store2.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.failed);
      expect(row.localCode, PhotoQueueLocalCodes.assetChanged);
      expect(
        nasd.uploads.length,
        1,
        reason: 'no re-create, no foreign upload into the live session',
      );
      expect(
        nasd.uploads[uid]!.bytes.length,
        stagedBefore,
        reason: 'the server holds only the bytes confirmed before',
      );
      expect(nasd.fsFiles['photos/IMG_0001.jpg'], isNull);
    });

    test('asset gone from the library: typed local refusal (asset-gone), '
        'zero server traffic', () async {
      final asset = await seedAsset();
      await enqueueAsset(asset);
      await File(source.sourceOf(asset.id)).delete();

      await runner.drain();

      final row = store.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.failed);
      expect(row.localCode, PhotoQueueLocalCodes.assetGone);
      expect(nasd.uploads, isEmpty);
    });
  });

  group('uncertain outcome', () {
    test('a 503 commit parks the row UNCERTAIN with the server evidence; '
        'the user CONFIRM settles committed', () async {
      final asset = await seedAsset(id: 'asset-u', name: 'U.jpg');
      await enqueueAsset(asset);
      nasd.failNextCommitWithUncertain = true;

      await runner.drain();

      final row = store.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.uncertain);
      expect(row.sessionUid, isNotNull);
      expect(row.errorCode, 'OPERATION_UNCERTAIN');
      expect(
        nasd.fsFiles['photos/U.jpg'],
        isNull,
        reason: 'nothing is claimed committed before it is proven',
      );

      await runner.adjudicate(asset.id, confirm: true);

      final settled = store.taskFor(asset.id)!;
      expect(settled.status, PhotoBackupStatus.committed);
      expect(settled.publishedPath, 'photos/U.jpg');
      expect(nasd.fsFiles['photos/U.jpg'], bytes200());
    });
  });

  group('honest conditions', () {
    test(
      'power-save observed ON pauses the drain untouched; re-observation '
      'of OFF resumes; a user resume never overrides the power fact',
      () async {
        final asset = await seedAsset();
        await enqueueAsset(asset);
        powerProbe.state = const PowerState(powerSaveMode: true);

        await runner.drain();

        expect(runner.pauseReason, PhotoQueuePause.powerSaver);
        expect(store.taskFor(asset.id)!.status, PhotoBackupStatus.queued);
        expect(nasd.uploads, isEmpty);
        expect(
          runner.conditions.power.powerSaveMode,
          isTrue,
          reason: 'the observed fact landed on the rendered conditions',
        );

        // A user resume does NOT clear an observed power pause.
        runner.resumeByUser();
        expect(runner.pauseReason, PhotoQueuePause.powerSaver);
        expect(nasd.uploads, isEmpty);

        // Re-observation (power save off) lets the drain run to the end.
        powerProbe.state = const PowerState(powerSaveMode: false);
        await runner.drain();
        expect(store.taskFor(asset.id)!.status, PhotoBackupStatus.committed);
        expect(nasd.uploads.length, 1);
      },
    );

    test(
      'the app leaving the foreground stops the leg at the server frontier '
      '(keep mode); the foreground drain resumes THE SAME session',
      () async {
        final asset = await seedAsset();
        await enqueueAsset(asset);

        // Mid-air backgrounding: chunk 2 waits on the server, the app
        // leaves, the leg stops cooperatively - the session and its
        // frontier stay server-side facts.
        nasd.armChunkHold(2);
        final draining = runner.drain();
        await nasd.chunkHeld!.future;
        runner.pauseOnBackground();
        nasd.releaseChunkHold();
        await draining;

        expect(runner.pauseReason, PhotoQueuePause.backgrounded);
        final row = store.taskFor(asset.id)!;
        expect(
          row.status,
          PhotoBackupStatus.queued,
          reason: 'nothing is running while the app is backgrounded',
        );
        expect(row.sessionUid, isNotNull,
            reason: 'the anchor rides along: the resume re-opens the SAME session');
        expect(row.digest, isNotNull);
        expect(
          row.frontier,
          inInclusiveRange(1, 199),
          reason: 'the leg stopped at a server-confirmed frontier, not the total',
        );
        expect(
          nasd.uploads.values.single.frontier,
          row.frontier,
          reason: 'the row anchor mirrors the SERVER frontier',
        );

        // Returning to the foreground clears the pause and the drain
        // continues from the server frontier - create is never replayed.
        final createsBefore =
            nasd.log.where((r) => r.path == '/api/v1/uploads/').length;
        runner.resumeFromBackground();
        expect(runner.pauseReason, PhotoQueuePause.none);
        await runner.drain();

        expect(store.taskFor(asset.id)!.status, PhotoBackupStatus.committed);
        expect(nasd.fsFiles['photos/IMG_0001.jpg'], bytes200());
        expect(
          nasd.log.where((r) => r.path == '/api/v1/uploads/').length,
          createsBefore,
          reason: 'the same session continued; no second create',
        );
      },
    );

    test(
      'a background pause never overrides a user or power-save pause',
      () async {
        final asset = await seedAsset();
        await enqueueAsset(asset);
        // A user pause stands: backgrounding and returning change nothing.
        runner.pause(PhotoQueuePause.user);
        runner.pauseOnBackground();
        expect(runner.pauseReason, PhotoQueuePause.user);
        runner.resumeFromBackground();
        expect(
          runner.pauseReason,
          PhotoQueuePause.user,
          reason: 'a foreground return does not clear a user pause',
        );
        runner.resumeByUser();

        // An observed power-save pause stands the same way: the drain
        // entry re-observes power, the background transitions do not
        // touch it.
        powerProbe.state = const PowerState(powerSaveMode: true);
        await runner.drain();
        expect(runner.pauseReason, PhotoQueuePause.powerSaver);
        runner.pauseOnBackground();
        expect(runner.pauseReason, PhotoQueuePause.powerSaver);
        runner.resumeFromBackground();
        expect(runner.pauseReason, PhotoQueuePause.powerSaver);
        expect(nasd.uploads, isEmpty);
      },
    );
  });

  group('hygiene', () {
    test('the persisted index never carries credential material '
        '(PushContentPolicy detector on the on-disk bytes)', () async {
      final asset = await seedAsset();
      await enqueueAsset(asset);
      nasd.failNextCommitWithUncertain = true;
      await runner.drain(); // an uncertain row: the richest row shape

      final raw = await File(
        '${queueDir.path}/photo_backup.json',
      ).readAsString();
      // Sanity: the row DOES carry display metadata that is path-like -
      // that class stays inside the authenticated app surface (this
      // feature produces no OS notification in v1).
      expect(PushContentPolicy.inspect(raw), SensitiveContentClass.filePath);
      // The pinned concern: credential material has NO field it could
      // ever ride through.
      expect(raw.contains('naslo_session'), isFalse);
      expect(raw.contains('naslo_csrf'), isFalse);
      expect(
        PushContentPolicy.inspect(raw) ==
            SensitiveContentClass.credentialMaterial,
        isFalse,
      );
    });
  });

  // naslo-jjmh: the destination-folder ensure. The server never
  // auto-creates directories and fail-closes a publish into an absent
  // parent (SCHEMA_INVALID on the final PATCH), so the runner ensures the
  // folder before ANY leg - idempotent, typed on refusal, never swallowed.
  group('the destination-folder ensure (naslo-jjmh)', () {
    int mkdirCount() =>
        nasd.log.where((r) => r.path == '/api/v1/files/mkdir').length;

    int firstMkdirAt() =>
        nasd.log.indexWhere((r) => r.path == '/api/v1/files/mkdir');

    int firstCreateAt() =>
        nasd.log.indexWhere((r) => r.path == '/api/v1/uploads/');

    test('the folder already exists: the ensure stat-hits with zero writes '
        '(idempotent - no duplicate mkdir, no repeat error)', () async {
      final rootId = (await client.filesRoots()).roots.single.id;
      await client.filesMkdir(rootId: rootId, path: 'photos');
      final mkdirsBefore = mkdirCount();
      final asset = await seedAsset();
      await enqueueAsset(asset);

      await runner.drain();

      final row = store.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.committed);
      expect(
        mkdirCount(),
        mkdirsBefore,
        reason: 'the stat observed the folder: no second mkdir was issued',
      );
      expect(nasd.fsFiles['photos/IMG_0001.jpg'], bytes200());
    });

    test('the folder is missing at the first backup (the prefilled-photos '
        'bug): the ensure creates it BEFORE the tus create, the backup '
        'lands committed', () async {
      final asset = await seedAsset();
      await enqueueAsset(asset);

      await runner.drain();

      final row = store.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.committed);
      expect(firstMkdirAt(), inInclusiveRange(0, firstCreateAt() - 1),
          reason: 'the folder exists before any upload leg starts');
      expect(nasd.fsFiles['photos/IMG_0001.jpg'], bytes200());
    });

    test('a multi-level destination is created level by level (the mkdir '
        'verb is single-level)', () async {
      final asset = await seedAsset();
      await enqueueAsset(asset, dir: 'backups/camera');

      await runner.drain();

      expect(store.taskFor(asset.id)!.status, PhotoBackupStatus.committed);
      final levels = nasd.log
          .where((r) => r.path == '/api/v1/files/mkdir')
          .map((r) => (jsonDecode(r.body) as Map)['path'])
          .toList();
      expect(levels, ['backups', 'backups/camera']);
      expect(nasd.fsFiles['backups/camera/IMG_0001.jpg'], bytes200());
    });

    test('a folder deleted between the enqueue and the run is re-ensured '
        '(the second timing): created again, the backup lands committed',
        () async {
      final rootId = (await client.filesRoots()).roots.single.id;
      await client.filesMkdir(rootId: rootId, path: 'photos');
      final asset = await seedAsset();
      await enqueueAsset(asset);
      // The folder vanishes after the selection, before the drain runs.
      nasd.fsDirs.remove('photos');

      await runner.drain();

      final row = store.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.committed);
      expect(nasd.fsDirs.contains('photos'), isTrue);
      expect(nasd.fsFiles['photos/IMG_0001.jpg'], bytes200());
    });

    test('the ensure creation is refused: the row fails typed with the '
        'verbatim refusal next to the local code, nothing staged',
        () async {
      final asset = await seedAsset();
      await enqueueAsset(asset);
      nasd.nextWriteRefusal = {
        'status': 403,
        'code': 'PERMISSION_DENIED',
        'message': 'files: the root is read-only',
      };

      await runner.drain();

      final row = store.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.failed);
      expect(row.localCode, PhotoQueueLocalCodes.targetDirUnavailable);
      expect(row.errorCode, 'PERMISSION_DENIED');
      expect(row.errorMessage, 'files: the root is read-only');
      expect(
        nasd.uploads,
        isEmpty,
        reason: 'no leg ran into a known-absent folder',
      );
    });

    test('a file holding the destination path refuses typed - the '
        'ALREADY_EXISTS digest never accepts a non-directory', () async {
      final asset = await seedAsset();
      await enqueueAsset(asset);
      nasd.seedFile('photos', <int>[1, 2, 3]);

      await runner.drain();

      final row = store.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.failed);
      expect(row.localCode, PhotoQueueLocalCodes.targetDirUnavailable);
      expect(
        row.errorCode,
        isNull,
        reason: 'a local shape fact: no server refusal to carry',
      );
      expect(nasd.uploads, isEmpty);
    });

    test('a retry after the storage heals re-ensures and commits', () async {
      final asset = await seedAsset();
      await enqueueAsset(asset);
      nasd.nextWriteRefusal = {
        'status': 403,
        'code': 'PERMISSION_DENIED',
        'message': 'files: the root is read-only',
      };
      await runner.drain();
      expect(store.taskFor(asset.id)!.status, PhotoBackupStatus.failed);

      await runner.retry(asset.id);

      final row = store.taskFor(asset.id)!;
      expect(row.status, PhotoBackupStatus.committed);
      expect(row.localCode, isNull);
      expect(row.errorCode, isNull);
      expect(nasd.fsFiles['photos/IMG_0001.jpg'], bytes200());
    });
  });
}
