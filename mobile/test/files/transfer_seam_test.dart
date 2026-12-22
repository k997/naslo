/*
 * Files/transfer seam pins (naslo-0t4.5.4; root resolution by naslo-i6yt)
 * against the loopback contract-pin nasd - the seam-layer half of the T4
 * discipline:
 *
 *   roots       : the enumeration face (FilesRootsView shape) is the ONLY
 *                 root source - the resolved id rides every read-plane
 *                 request and the upload create body, verbatim.
 *   browse      : cursor echoed VERBATIM, limit validation, the 410
 *                 family typed and distinguishable, pagination restart.
 *   upload      : tus creation metadata, streamed PATCH ranges, HEAD offset
 *                 authority, the one-correction frontier rule, typed
 *                 refusals, ambiguous final offset, and explicit
 *                 adjudication without a private session GET.
 *   download    : stat->read observation chain, Range windows with
 *                 Content-Range pins, byte-exact reassembly, typed
 *                 refusals, partial kept + bytesDone on stop.
 */
import 'dart:convert' show base64Decode, jsonDecode, utf8;
import 'dart:io' show Directory, File;

import 'package:crypto/crypto.dart' show sha256;
import 'package:flutter_test/flutter_test.dart';
import 'package:nasd_api/api.dart' as gen;
import 'package:naslo_mobile/src/api/api_error.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/files/download_runner.dart';
import 'package:naslo_mobile/src/files/upload_engine.dart';

import '../helpers/fake_nasd.dart';

void main() {
  late FakeNasd nasd;
  late NasdClient client;
  late Directory scratch;

  /// The session-resolved root: obtained through the enumeration face in
  /// setUp exactly the way the client resolves it (naslo-i6yt) - never a
  /// client-side literal. The fake's registered id is deliberately not
  /// any historical pin, so a surviving literal would 404 loudly.
  late String rootId;

  setUp(() async {
    nasd = FakeNasd();
    await nasd.start();
    client = NasdClient.connect(nasd.url);
    scratch = await Directory.systemTemp.createTemp('naslo-t4-seam');
    await client.login(loginName: 'admin', password: 'correct horse');
    rootId = (await client.filesRoots()).roots.single.id;
  });

  tearDown(() async {
    client.close();
    await nasd.stop();
    await scratch.delete(recursive: true);
  });

  group('files/roots (resolution face pins, naslo-i6yt)', () {
    test('the enumeration answers the registered roots + the aggregate '
        'marker; the client resolves the addressable root from it', () async {
      final view = await client.filesRoots();
      expect(view.virtualRootId, 'vroot:aggregate');
      expect(view.roots, hasLength(1));
      expect(view.roots.single.id, nasd.defaultFilesRootId);
      expect(view.roots.single.name, '数据盘');
      expect(view.roots.single.nestedUnder, isNull);
    });

    test('a typed refusal of the enumeration surfaces verbatim (never a '
        'fabricated default root)', () async {
      nasd.nextRootsRefusal = {
        'status': 403,
        'code': 'PERMISSION_DENIED',
        'message': 'files: roots denied by policy',
      };
      await expectLater(
        client.filesRoots(),
        throwsA(
          isA<ApiError>()
              .having((e) => e.status, 'status', 403)
              .having((e) => e.code, 'code', gen.ApiErrorCode.PERMISSION_DENIED)
              .having(
                (e) => e.message,
                'message',
                'files: roots denied by policy',
              ),
        ),
      );
    });

    test('the RESOLVED rootId rides the tus creation metadata (the write plane '
        'no longer carries any literal)', () async {
      final src = File('${scratch.path}/rooted.txt');
      await src.writeAsString('rooted');
      final result = await UploadEngine(client: client).run(
        UploadDraft(
          rootId: rootId,
          localPath: src.path,
          fileName: 'rooted.txt',
          targetDirWire: '',
        ),
      );
      expect(result, isA<UploadCommitted>());
      final createReq = nasd.lastWhere(
        (r) => r.method == 'POST' && r.path == '/api/v1/uploads/',
      )!;
      final metadata = <String, String>{};
      for (final item in createReq.header('upload-metadata')!.split(',')) {
        final pair = item.trim().split(RegExp(r'\s+'));
        metadata[pair.first] = utf8.decode(base64Decode(pair.last));
      }
      expect(metadata['rootId'], nasd.defaultFilesRootId);
      expect(nasd.uploads.values.single.rootId, nasd.defaultFilesRootId);
      // The historical pin would be refused by the registered-root gate.
      expect(nasd.defaultFilesRootId, isNot('data'));
    });
  });

  group('browse (files/list pins)', () {
    test('cursor echoes verbatim; pages append strictly after; complete pins '
        'the boundary', () async {
      for (var i = 0; i < 5; i++) {
        nasd.seedFile('f-$i.txt', utf8.encode('content-$i'));
      }
      final page1 = await client.filesList(rootId: rootId, limit: 2);
      expect(page1.entries.map((e) => e.name).toList(), ['f-0.txt', 'f-1.txt']);
      expect(page1.complete, isFalse);
      expect(page1.nextCursor, isNotNull);

      // The cursor goes back BYTE-FOR-BYTE (no client-side reshaping).
      final page2 = await client.filesList(
        rootId: rootId,
        limit: 2,
        cursor: page1.nextCursor,
      );
      final req = nasd.lastWhere(
        (r) => r.method == 'POST' && r.path == '/api/v1/files/list',
      )!;
      expect(jsonDecode(req.body)['cursor'], page1.nextCursor);
      expect(page2.entries.map((e) => e.name).toList(), ['f-2.txt', 'f-3.txt']);

      final page3 = await client.filesList(
        rootId: rootId,
        limit: 2,
        cursor: page2.nextCursor,
      );
      expect(page3.entries.map((e) => e.name).toList(), ['f-4.txt']);
      expect(page3.complete, isTrue);
      expect(
        page3.nextCursor,
        isNull,
        reason: 'a Complete page carries no cursor (contract bug otherwise)',
      );
    });

    test(
      'limit outside 1..500 is a typed schema refusal, never clamped',
      () async {
        await expectLater(
          client.filesList(rootId: rootId, limit: 501),
          throwsA(
            isA<ApiError>()
                .having((e) => e.status, 'status', 422)
                .having((e) => e.code, 'code', gen.ApiErrorCode.SCHEMA_INVALID)
                .having(
                  (e) => e.message,
                  'message',
                  'files: limit must be between 1 and 500',
                ),
          ),
        );
      },
    );

    test('an unhonorable cursor answers 410 RESCAN_REQUIRED (typed)', () async {
      nasd.refuseListCursorWithRescan = true;
      await expectLater(
        client.filesList(rootId: rootId, cursor: 'cur:f-9|'),
        throwsA(
          isA<ApiError>()
              .having((e) => e.status, 'status', 410)
              .having((e) => e.code, 'code', gen.ApiErrorCode.RESCAN_REQUIRED),
        ),
      );
    });
  });

  group('files/read (download legs)', () {
    test('Range windows reassemble byte-exact; Content-Range pins; progress '
        'from streamed bytes', () async {
      final content = utf8.encode('0123456789abcdefghij'); // 20 bytes
      nasd.seedFile('docs/d.bin', content);
      final stat = await client.filesStat(rootId: rootId, path: 'docs/d.bin');

      final dest = '${scratch.path}/d.bin.part';
      final runner = DownloadRunner(client: client, windowBytes: 8);
      final progress = <int>[];
      final result = await runner.run(
        DownloadDraft(
          rootId: rootId,
          dirWire: 'docs',
          fileName: 'd.bin',
          destPath: dest,
          objectToken: stat.objectToken,
        ),
        onProgress: (p) => progress.add(p.received),
      );

      expect(result, isA<DownloadCommitted>());
      expect(await File(dest).readAsBytes(), content);

      // Three windows: bytes=0-7 / 8-15 / 16-19, each answered 206.
      final readReqs = nasd.log
          .where((r) => r.method == 'POST' && r.path == '/api/v1/files/read')
          .toList();
      expect(readReqs.map((r) => jsonDecode(r.body)['range']).toList(), [
        'bytes=0-7',
        'bytes=8-15',
        'bytes=16-19',
      ]);
      expect(progress.last, 20);
      expect(progress, everyElement(lessThanOrEqualTo(20)));
    });

    test('a stat-stale token drifts typed (410 OBJECT_DRIFTED), bytes never '
        'flow', () async {
      nasd.seedFile('docs/e.txt', utf8.encode('v1'));
      final stat = await client.filesStat(rootId: rootId, path: 'docs/e.txt');
      // The observed object is replaced between stat and read.
      nasd.seedFile('docs/e.txt', utf8.encode('v2-completely-different'));

      final dest = '${scratch.path}/e.txt.part';
      final result = await DownloadRunner(client: client).run(
        DownloadDraft(
          rootId: rootId,
          dirWire: 'docs',
          fileName: 'e.txt',
          destPath: dest,
          objectToken: stat.objectToken,
        ),
      );

      final failure = result as DownloadFailed;
      final e = failure.error as ApiError;
      expect(e.status, 410);
      expect(e.code, gen.ApiErrorCode.OBJECT_DRIFTED);
      expect(
        File(dest).existsSync(),
        isFalse,
        reason: 'no window ran; no bytes landed',
      );
    });

    test('missing object answers the plain 404 shape verbatim', () async {
      final result = await DownloadRunner(client: client).run(
        DownloadDraft(
          rootId: rootId,
          dirWire: '',
          fileName: 'absent.bin',
          destPath: '${scratch.path}/absent.part',
        ),
      );
      final e = (result as DownloadFailed).error as ApiError;
      expect(e.status, 404);
      expect(e.code, gen.ApiErrorCode.NOT_FOUND);
      expect(e.message, 'files: no such object');
    });

    test(
      'stop keeps the partial and reports bytesDone (the resume anchor)',
      () async {
        final content = utf8.encode('0123456789abcdefghij');
        nasd.seedFile('docs/s.bin', content);
        final dest = '${scratch.path}/s.bin.part';
        final runner = DownloadRunner(client: client, windowBytes: 8);
        var windows = 0;
        final result = await runner.run(
          DownloadDraft(
            rootId: rootId,
            dirWire: 'docs',
            fileName: 's.bin',
            destPath: dest,
          ),
          shouldStop: () => ++windows > 1,
        );
        final failure = result as DownloadFailed;
        expect(
          failure.bytesDone,
          8,
          reason: 'exactly the first window is durable',
        );
        expect(await File(dest).length(), 8);
      },
    );

    test(
      'a fresh (non-resume) run over a stale .part overwrites it, never '
      'appends (naslo-o3wr)',
      () async {
        final content = utf8.encode('0123456789abcdefghij');
        nasd.seedFile('docs/r.bin', content);
        final dest = '${scratch.path}/r.bin.part';
        // First leg interrupted mid-window: 8 durable bytes in the .part,
        // exactly the state the UI leaves behind on failure.
        final runner = DownloadRunner(client: client, windowBytes: 8);
        var windows = 0;
        await runner.run(
          DownloadDraft(
            rootId: rootId,
            dirWire: 'docs',
            fileName: 'r.bin',
            destPath: dest,
          ),
          shouldStop: () => ++windows > 1,
        );
        expect(await File(dest).length(), 8);

        // User retries through the UI path: same fixed .part name,
        // startFrom defaults to 0 (no caller passes a resume anchor).
        // The retry must produce the WHOLE file — appending the fresh
        // bytes onto the stale partial would yield 8+20 bytes renamed to
        // "done" and reported committed.
        final result = await runner.run(
          DownloadDraft(
            rootId: rootId,
            dirWire: 'docs',
            fileName: 'r.bin',
            destPath: dest,
          ),
        );
        expect(result, isA<DownloadCommitted>());
        expect(await File(dest).readAsBytes(), content);
      },
    );

    test(
      'a window delivered in many stream chunks reassembles byte-exact '
      '(per-chunk progress accumulates; naslo-25vl)',
      () async {
        // 40 KiB in 1 KiB server-side slices with an 8 MiB window: ONE
        // window, forty chunks. A runner that reports start + last-chunk
        // length instead of the window accumulation re-reads from a wrong
        // offset while the sink already appended every chunk — duplicated,
        // misordered, oversized output that still reports committed.
        final content = List<int>.generate(
          40 * 1024,
          (i) => i & 0xff,
        );
        nasd.seedFile('docs/multi.bin', content);
        nasd.readChunkBytes = 1024;
        final dest = '${scratch.path}/multi.bin.part';
        final progress = <int>[];
        final result = await DownloadRunner(client: client).run(
          DownloadDraft(
            rootId: rootId,
            dirWire: 'docs',
            fileName: 'multi.bin',
            destPath: dest,
          ),
          onProgress: (p) => progress.add(p.received),
        );

        expect(result, isA<DownloadCommitted>());
        final committed = result as DownloadCommitted;
        expect(committed.bytesWritten, content.length);
        expect(await File(dest).readAsBytes(), content);
        final readReqs = nasd.log
            .where((r) => r.method == 'POST' && r.path == '/api/v1/files/read')
            .toList();
        expect(
          readReqs.map((r) => jsonDecode(r.body)['range']).toList(),
          ['bytes=0-${content.length - 1}'],
          reason: 'one window covers the whole file; no offset churn',
        );
        expect(progress.last, content.length);
        expect(progress, isNot(contains(greaterThan(content.length))));
      },
    );
  });

  group('upload tus orchestration', () {
    test('creates with declared SHA-256 and streams PATCH ranges; progress '
        'comes from server offsets and publish is visible', () async {
      final content = utf8.encode('hello nasd transfer plane!');
      final src = File('${scratch.path}/hello.txt');
      await src.writeAsBytes(content);

      final engine = UploadEngine(client: client, chunkSize: 8);
      final progress = <int>[];
      final result = await engine.run(
        UploadDraft(
          rootId: rootId,
          localPath: src.path,
          fileName: 'hello.txt',
          targetDirWire: 'docs',
        ),
        onProgress: (p) => progress.add(p.sent),
      );

      final committed = result as UploadCommitted;
      expect(committed.result.publishedPath, 'docs/hello.txt');
      expect(nasd.fsFiles['docs/hello.txt'], content);
      expect(progress, contains(0), reason: 'initial HEAD reports offset 0');
      expect(progress.last, content.length);

      final create = nasd.lastWhere(
        (r) => r.method == 'POST' && r.path == '/api/v1/uploads/',
      )!;
      expect(create.header('tus-resumable'), '1.0.0');
      expect(create.header('upload-length'), '${content.length}');
      final metadata = <String, String>{};
      for (final item in create.header('upload-metadata')!.split(',')) {
        final pair = item.trim().split(RegExp(r'\s+'));
        metadata[pair.first] = utf8.decode(base64Decode(pair.last));
      }
      expect(metadata, {
        'rootId': rootId,
        'path': 'docs/hello.txt',
        'sha256': sha256.convert(content).toString(),
      });

      final patches = nasd.log
          .where(
            (r) => r.method == 'PATCH' && r.path == '/api/v1/uploads/upl-1',
          )
          .toList();
      expect(patches.map((r) => r.header('upload-offset')).toList(), [
        '0',
        '8',
        '16',
        '24',
      ]);
      expect(
        patches.every(
          (r) =>
              r.header('tus-resumable') == '1.0.0' &&
              r.header('content-type') == 'application/offset+octet-stream',
        ),
        isTrue,
      );
      expect(patches.expand((r) => r.rawBody).toList(), content);
      expect(
        nasd.log.where(
          (r) => r.path.startsWith('/api/v1/uploads/') && r.method == 'GET',
        ),
        isEmpty,
      );
      expect(
        nasd.log.where(
          (r) => RegExp(
            r'^/api/v1/uploads/[^/]+/(chunk|commit|abort)$',
          ).hasMatch(r.path),
        ),
        isEmpty,
      );
    });

    test(
      'zero-byte file publishes inline at creation, with no HEAD or PATCH',
      () async {
        final src = File('${scratch.path}/empty.txt');
        await src.writeAsBytes(const <int>[]);
        final result = await UploadEngine(client: client, chunkSize: 8).run(
          UploadDraft(
            rootId: rootId,
            localPath: src.path,
            fileName: 'empty.txt',
            targetDirWire: '',
          ),
        );
        expect(result, isA<UploadCommitted>());
        expect(nasd.fsFiles['empty.txt'], isEmpty);
        expect(nasd.log.where((r) => r.method == 'PATCH'), isEmpty);
        expect(nasd.log.where((r) => r.method == 'HEAD'), isEmpty);
        expect(nasd.uploads.values.single.state, 'COMMITTED');
      },
    );

    test(
      'abort sends tus DELETE and the terminated resource is 404 at HEAD',
      () async {
        final src = File('${scratch.path}/stopped.bin');
        await src.writeAsBytes(utf8.encode('stop before first patch'));
        final engine = UploadEngine(client: client, chunkSize: 8);

        await expectLater(
          engine.run(
            UploadDraft(
              rootId: rootId,
              localPath: src.path,
              fileName: 'stopped.bin',
              targetDirWire: '',
            ),
            shouldStop: () => true,
          ),
          throwsA(
            isA<UploadLocalError>().having((e) => e.code, 'code', 'stopped'),
          ),
        );

        final uid = nasd.uploads.keys.single;
        final deletion = nasd.lastWhere(
          (r) => r.method == 'DELETE' && r.path == '/api/v1/uploads/$uid',
        );
        expect(deletion, isNotNull);
        expect(deletion!.header('tus-resumable'), '1.0.0');
        expect(nasd.log.where((r) => r.method == 'PATCH'), isEmpty);
        expect(nasd.uploads[uid]!.state, 'ABORTED');

        await expectLater(
          client.tusHead(uid),
          throwsA(
            isA<TusUploadError>()
                .having((e) => e.status, 'status', 404)
                .having((e) => e.code, 'code', 'NOT_FOUND'),
          ),
        );
        await expectLater(
          client.tusPatch(uid: uid, file: src, offset: 0, length: 8),
          throwsA(
            isA<TusUploadError>()
                .having((e) => e.status, 'status', 404)
                .having((e) => e.code, 'code', 'NOT_FOUND'),
          ),
        );
      },
    );

    test('CHUNK_OFFSET_CONFLICT: one HEAD correction continues from the '
        'server frontier', () async {
      final content = utf8.encode('A' * 20);
      final src = File('${scratch.path}/resume.bin');
      await src.writeAsBytes(content);
      nasd.failNextChunkWithConflict = true;

      final result = await UploadEngine(client: client, chunkSize: 8).run(
        UploadDraft(
          rootId: rootId,
          localPath: src.path,
          fileName: 'resume.bin',
          targetDirWire: '',
        ),
      );
      expect(result, isA<UploadCommitted>());
      expect(nasd.fsFiles['resume.bin'], content);
      final uploadRequests = nasd.log.where(
        (r) =>
            r.path.startsWith('/api/v1/uploads/') &&
            r.path != '/api/v1/uploads/',
      );
      expect(
        uploadRequests.where((r) => r.method == 'HEAD').length,
        2,
        reason: 'one initial HEAD and one conflict correction',
      );
      expect(uploadRequests.where((r) => r.method == 'GET'), isEmpty);
      expect(
        uploadRequests
            .where((r) => r.method == 'PATCH')
            .map((r) => r.header('upload-offset')),
        ['0', '0', '8', '16'],
      );
    });

    test('tusd ERR_MISMATCHED_OFFSET after a concurrent frontier advance '
        'also corrects from HEAD once', () async {
      final content = utf8.encode('C' * 20);
      final src = File('${scratch.path}/concurrent.bin');
      await src.writeAsBytes(content);
      nasd.advanceFrontierBeforeNextPatch = 8;

      final result = await UploadEngine(client: client, chunkSize: 8).run(
        UploadDraft(
          rootId: rootId,
          localPath: src.path,
          fileName: 'concurrent.bin',
          targetDirWire: '',
        ),
      );
      expect(result, isA<UploadCommitted>());
      expect(nasd.fsFiles['concurrent.bin'], content);
      final uploadRequests = nasd.log.where(
        (r) =>
            r.path.startsWith('/api/v1/uploads/') &&
            r.path != '/api/v1/uploads/',
      );
      expect(uploadRequests.where((r) => r.method == 'HEAD').length, 2);
      expect(
        uploadRequests
            .where((r) => r.method == 'PATCH')
            .map((r) => r.header('upload-offset')),
        ['0', '8', '16'],
      );
      expect(uploadRequests.where((r) => r.method == 'GET'), isEmpty);
    });

    test(
      'a SECOND conflict fails the leg typed - never a blind retry loop',
      () async {
        final src = File('${scratch.path}/twice.bin');
        await src.writeAsBytes(utf8.encode('B' * 20));
        nasd.conflictEveryChunk = true;

        final result = await UploadEngine(client: client, chunkSize: 8).run(
          UploadDraft(
            rootId: rootId,
            localPath: src.path,
            fileName: 'twice.bin',
            targetDirWire: '',
          ),
        );
        final failed = result as UploadFailed;
        final e = failed.error as TusUploadError;
        expect(e.code, 'CHUNK_OFFSET_CONFLICT');
        expect(e.status, 409);
        expect(nasd.fsFiles.containsKey('twice.bin'), isFalse);
        nasd.conflictEveryChunk = false;
      },
    );

    test('TARGET_OCCUPIED renders the server answer verbatim, local file '
        'untouched', () async {
      final src = File('${scratch.path}/occ.txt');
      await src.writeAsBytes(utf8.encode('occupied'));
      nasd.occupiedTargets.add('occ.txt');

      final result = await UploadEngine(client: client, chunkSize: 8).run(
        UploadDraft(
          rootId: rootId,
          localPath: src.path,
          fileName: 'occ.txt',
          targetDirWire: '',
        ),
      );
      final e = (result as UploadFailed).error as TusUploadError;
      expect(e.status, 409);
      expect(e.code, 'TARGET_OCCUPIED');
      expect(e.message, 'upload: target path already holds an object');
      expect(await src.readAsString(), 'occupied');
    });

    test('publish window: 503 retains the UID and server message; only an '
        'explicit user decision adjudicates it', () async {
      final src = File('${scratch.path}/uncertain.bin');
      await src.writeAsBytes(utf8.encode('U' * 12));
      nasd.failNextCommitWithUncertain = true;

      final result = await UploadEngine(client: client, chunkSize: 8).run(
        UploadDraft(
          rootId: rootId,
          localPath: src.path,
          fileName: 'uncertain.bin',
          targetDirWire: '',
        ),
      );
      final uncertain = result as UploadUncertain;
      expect(uncertain.uid, 'upl-1');
      expect(
        uncertain.session,
        isNull,
        reason: 'tus HEAD has no session-state projection',
      );
      expect(uncertain.code, 'OPERATION_UNCERTAIN');
      expect(uncertain.message, contains('COMMIT_UNCERTAIN'));
      expect(
        nasd.fsFiles.containsKey('uncertain.bin'),
        isFalse,
        reason: 'the fake publishes only on settlement',
      );
      expect(
        nasd.log.where(
          (r) => r.path.startsWith('/api/v1/uploads/') && r.method == 'GET',
        ),
        isEmpty,
      );

      final confirmed = await UploadEngine(
        client: client,
      ).adjudicate(uncertain.uid!, confirm: true);
      expect(confirmed.state, gen.UploadSessionViewStateEnum.COMMITTED);
      expect(nasd.fsFiles['uncertain.bin'], utf8.encode('U' * 12));

      nasd.failNextCommitWithUncertain = true;
      final result2 = await UploadEngine(client: client, chunkSize: 8).run(
        UploadDraft(
          rootId: rootId,
          localPath: src.path,
          fileName: 'abandon.bin',
          targetDirWire: '',
        ),
      );
      final uncertain2 = result2 as UploadUncertain;
      final aborted = await UploadEngine(
        client: client,
      ).adjudicate(uncertain2.uid!, confirm: false);
      expect(aborted.state, gen.UploadSessionViewStateEnum.ABORTED);
      expect(nasd.fsFiles.containsKey('abandon.bin'), isFalse);
    });

    test('zero-byte creation 503 retains Location and allows explicit '
        'adjudication without replaying creation', () async {
      final src = File('${scratch.path}/empty-uncertain.txt');
      await src.writeAsBytes(const <int>[]);
      nasd.failNextCommitWithUncertain = true;

      final result = await UploadEngine(client: client).run(
        UploadDraft(
          rootId: rootId,
          localPath: src.path,
          fileName: 'empty-uncertain.txt',
          targetDirWire: '',
        ),
      );
      final uncertain = result as UploadUncertain;
      expect(uncertain.uid, 'upl-1');
      expect(uncertain.code, 'OPERATION_UNCERTAIN');
      expect(
        nasd.log.where(
          (r) => r.method == 'POST' && r.path == '/api/v1/uploads/',
        ),
        hasLength(1),
      );
      expect(
        nasd.log.where((r) => r.method == 'HEAD' || r.method == 'PATCH'),
        isEmpty,
      );

      final confirmed = await UploadEngine(
        client: client,
      ).adjudicate(uncertain.uid!, confirm: true);
      expect(confirmed.state, gen.UploadSessionViewStateEnum.COMMITTED);
      expect(nasd.fsFiles['empty-uncertain.txt'], isEmpty);
    });

    test('lost creation response is UNCERTAIN without a UID and creation is '
        'never replayed', () async {
      final src = File('${scratch.path}/lost-create.txt');
      await src.writeAsBytes(const <int>[]);
      nasd.dropNextTusCreateResponse = true;

      final result = await UploadEngine(client: client).run(
        UploadDraft(
          rootId: rootId,
          localPath: src.path,
          fileName: 'lost-create.txt',
          targetDirWire: '',
        ),
      );
      final uncertain = result as UploadUncertain;
      expect(uncertain.uid, isNull);
      expect(uncertain.code, 'UPLOAD_CREATION_UNCERTAIN');
      expect(uncertain.message, contains('no automatic retry'));
      expect(
        nasd.log.where(
          (r) => r.method == 'POST' && r.path == '/api/v1/uploads/',
        ),
        hasLength(1),
      );
      expect(
        nasd.log.where((r) => r.method == 'HEAD' || r.method == 'PATCH'),
        isEmpty,
      );
      expect(
        nasd.uploads.values.single.state,
        'COMMITTED',
        reason:
            'the server may have completed creation before the response was lost',
      );
    });

    test(
      'restart at Upload-Length stays UNCERTAIN for committed and '
      'COMMIT_UNCERTAIN resources; explicit CONFIRM reads current state',
      () async {
        final src = File('${scratch.path}/restart.bin');
        final content = utf8.encode('final offset ambiguity');
        await src.writeAsBytes(content);
        final draft = UploadDraft(
          rootId: rootId,
          localPath: src.path,
          fileName: 'restart.bin',
          targetDirWire: '',
        );
        final digest = sha256.convert(content).toString();

        final committed =
            await UploadEngine(client: client, chunkSize: 8).run(draft)
                as UploadCommitted;
        final committedUid = committed.result.uid;
        final committedRevision = nasd.uploads[committedUid]!.revision;
        var mark = nasd.log.length;
        final committedResume = await UploadEngine(
          client: client,
          chunkSize: 8,
        ).resume(draft, uid: committedUid, expectedDigest: digest);
        expect(committedResume, isA<UploadUncertain>());
        expect((committedResume as UploadUncertain).uid, committedUid);
        expect(nasd.log.skip(mark).map((r) => r.method), ['HEAD']);
        final confirmedCommitted = await UploadEngine(
          client: client,
        ).adjudicate(committedUid, confirm: true);
        expect(
          confirmedCommitted.state,
          gen.UploadSessionViewStateEnum.COMMITTED,
        );
        expect(
          nasd.uploads[committedUid]!.revision,
          committedRevision,
          reason: 'CONFIRM on COMMITTED is an idempotent read-back',
        );

        nasd.failNextCommitWithUncertain = true;
        final uncertainResult = await UploadEngine(client: client, chunkSize: 8)
            .run(
              UploadDraft(
                rootId: rootId,
                localPath: src.path,
                fileName: 'restart-uncertain.bin',
                targetDirWire: '',
              ),
            );
        final initialUncertain = uncertainResult as UploadUncertain;
        final uncertainUid = initialUncertain.uid!;
        mark = nasd.log.length;
        final uncertainResume = await UploadEngine(client: client, chunkSize: 8)
            .resume(
              UploadDraft(
                rootId: rootId,
                localPath: src.path,
                fileName: 'restart-uncertain.bin',
                targetDirWire: '',
              ),
              uid: uncertainUid,
              expectedDigest: digest,
            );
        expect(uncertainResume, isA<UploadUncertain>());
        expect((uncertainResume as UploadUncertain).uid, uncertainUid);
        expect(nasd.log.skip(mark).map((r) => r.method), ['HEAD']);
        expect(nasd.fsFiles.containsKey('restart-uncertain.bin'), isFalse);
        final confirmedUncertain = await UploadEngine(
          client: client,
        ).adjudicate(uncertainUid, confirm: true);
        expect(
          confirmedUncertain.state,
          gen.UploadSessionViewStateEnum.COMMITTED,
        );
        expect(nasd.fsFiles['restart-uncertain.bin'], content);
      },
    );

    test('a vanished local file dies locally BEFORE any server call', () async {
      await expectLater(
        UploadEngine(client: client).run(
          UploadDraft(
            rootId: rootId,
            localPath: '${scratch.path}/ghost.bin',
            fileName: 'ghost.bin',
            targetDirWire: '',
          ),
        ),
        throwsA(isA<UploadLocalError>()),
      );
      expect(nasd.log.where((r) => r.path == '/api/v1/uploads/'), isEmpty);
    });

    test('an invalid file name is refused before any server call', () async {
      final src = File('${scratch.path}/tmp');
      await src.writeAsString('x');
      await expectLater(
        UploadEngine(client: client).run(
          UploadDraft(
            rootId: rootId,
            localPath: src.path,
            fileName: 'a/b.txt',
            targetDirWire: '',
          ),
        ),
        throwsA(isA<UploadLocalError>()),
      );
      expect(nasd.log.where((r) => r.path == '/api/v1/uploads/'), isEmpty);
    });
  });
}
