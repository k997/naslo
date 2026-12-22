import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/files/upload_engine.dart';
import 'package:naslo_mobile/src/files/upload_resume_store.dart';
import '../helpers/fake_nasd.dart';

void main() {
  late Directory dir;
  setUp(
    () async =>
        dir = await Directory.systemTemp.createTemp('naslo-files-resume'),
  );
  tearDown(() async => dir.delete(recursive: true));

  test(
    'fresh store resumes one server session after a persisted mid-air pause',
    () async {
      final server = FakeNasd();
      await server.start();
      final client = NasdClient.connect(server.url);
      try {
        await client.login(loginName: 'admin', password: 'correct horse');
        final root = (await client.filesRoots()).roots.single.id;
        final file = File('${dir.path}/source.bin');
        final bytes = List<int>.generate(200, (n) => n);
        await file.writeAsBytes(bytes);
        final draft = UploadDraft(
          rootId: root,
          localPath: file.path,
          fileName: 'resumed.bin',
          targetDirWire: '',
        );
        final store = UploadResumeStore(dir.path);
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
            onProgress: (progress) {
              if (progress.phase == UploadPhase.transferring &&
                  progress.sent > 0) {
                stop = true;
              }
            },
          ),
          throwsA(isA<UploadPaused>()),
        );
        expect(server.uploads, hasLength(1));
        final anchor = UploadResumeStore(dir.path).read(draft)!;
        expect(UploadResumeStore(dir.path).list('other-root'), isEmpty);
        final result = await UploadEngine(client: client, chunkSize: 64).resume(
          draft,
          uid: anchor.uid,
          expectedDigest: anchor.digest,
          stopMode: UploadStopMode.keep,
        );
        expect(result, isA<UploadCommitted>());
        expect(server.uploads, hasLength(1));
        expect(server.fsFiles['resumed.bin'], bytes);
        store.remove(draft);
        expect(UploadResumeStore(dir.path).list(root), isEmpty);
        expect(
          await file.readAsBytes(),
          bytes,
          reason: 'bookmark deletion preserves source bytes',
        );
      } finally {
        client.close();
        await server.stop();
      }
    },
  );

  test(
    'corrupt bookmarks reject instead of silently creating a new session',
    () async {
      final store = UploadResumeStore(dir.path);
      store.directory.createSync(recursive: true);
      File(
        '${store.directory.path}/broken.json',
      ).writeAsStringSync('{"uid":"session"}');
      expect(() => store.list('root'), throwsFormatException);
    },
  );

  test('instance directories do not expose each other’s recovery anchors', () {
    final draft = UploadDraft(
      rootId: 'root',
      localPath: '${dir.path}/source',
      fileName: 'name.txt',
      targetDirWire: '',
    );
    final a = UploadResumeStore('${dir.path}/instance-a');
    a.save(UploadResumeAnchor(draft: draft, uid: 'uid', digest: 'a' * 64));
    expect(a.list('root'), hasLength(1));
    expect(UploadResumeStore('${dir.path}/instance-b').list('root'), isEmpty);
  });
}
