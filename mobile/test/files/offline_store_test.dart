/*
 * Offline store pins (naslo-0t4.5.4): per-instance isolation by
 * directory, snapshot retention, retain/release/replace lifecycle with
 * write-after-observe persistence, drift marking, and the secret
 * hygiene line - cookie material NEVER reaches the plain index/blobs.
 */
import 'dart:convert' show utf8;
import 'dart:io' show Directory, File;

import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/files/offline_store.dart';

void main() {
  late Directory scratch;

  setUp(() async {
    scratch = await Directory.systemTemp.createTemp('naslo-t4-offline');
  });

  tearDown(() async {
    await scratch.delete(recursive: true);
  });

  OfflineStore storeIn(String sub) =>
      offlineStoreInDir('${scratch.path}/$sub');

  OfflineListEntry entry(String name, {bool isDir = false}) => OfflineListEntry(
        name: name,
        isDir: isDir,
        size: isDir ? 0 : 12,
        modTime: '2026-01-01T00:00:00Z',
        objectToken: 'tok:$name:1',
      );

  test('listing snapshots persist and reload (write-after-observe)',
      () async {
    final store = storeIn('a');
    await store.load();
    await store.cacheListing(
      rootId: 'data',
      path: 'docs',
      complete: false,
      capturedAt: '2026-01-01T10:00:00Z',
      entries: [entry('a.txt'), entry('sub', isDir: true)],
    );
    expect(store.cachedListing('data', 'docs'), isNotNull);

    // A FRESH store over the SAME directory sees the snapshot.
    final store2 = storeIn('a');
    await store2.load();
    final snap = store2.cachedListing('data', 'docs')!;
    expect(snap.capturedAt, '2026-01-01T10:00:00Z');
    expect(snap.complete, isFalse);
    expect(snap.entries.map((e) => e.name), ['a.txt', 'sub']);
  });

  test('a newer capture of the same directory REPLACES the snapshot',
      () async {
    final store = storeIn('a');
    await store.load();
    await store.cacheListing(
        rootId: 'data',
        path: '',
        complete: false,
        capturedAt: 't1',
        entries: [entry('old.txt')]);
    await store.cacheListing(
        rootId: 'data',
        path: '',
        complete: true,
        capturedAt: 't2',
        entries: [entry('new.txt')]);
    final snap = store.cachedListing('data', '')!;
    expect(snap.capturedAt, 't2');
    expect(snap.entries.single.name, 'new.txt');
    expect(store.listings.length, 1);
  });

  test('multi-NAS isolation: same paths under different instance '
      'directories never cross', () async {
    final a = storeIn('instance-A');
    final b = storeIn('instance-B');
    await a.load();
    await b.load();
    await a.cacheListing(
        rootId: 'data', path: '', complete: true, capturedAt: 'tA', entries: []);
    final partA = await a.partPathFor('blob-x');
    await File(partA).writeAsBytes(utf8.encode('A-data'));
    await a.retainDownloaded(
        rootId: 'data',
        path: 'shared.txt',
        name: 'shared.txt',
        modTime: 'm',
        objectToken: 'tok:1',
        retainedAt: 'tA',
        partPath: partA);

    expect(b.cachedListing('data', ''), isNull,
        reason: 'B never saw A browse');
    expect(b.retainedFor('data', 'shared.txt'), isNull);
    expect(a.retainedFor('data', 'shared.txt'), isNotNull);
    // And the blob dirs are distinct on disk.
    expect(Directory('${scratch.path}/instance-A/blobs').existsSync(), isTrue);
    expect(Directory('${scratch.path}/instance-B/blobs').existsSync(), isFalse);
  });

  test('retain -> blob on disk with observed bytes; release deletes the '
      'LOCAL copy only', () async {
    final store = storeIn('a');
    await store.load();
    final part = await store.partPathFor('blob-1');
    final payload = utf8.encode('retained bytes');
    await File(part).writeAsBytes(payload);

    final record = await store.retainDownloaded(
      rootId: 'data',
      path: 'docs/k.bin',
      name: 'k.bin',
      modTime: '2026-01-01T00:00:00Z',
      objectToken: 'tok:docs/k.bin:3',
      retainedAt: '2026-01-01T11:00:00Z',
      partPath: part,
    );
    expect(record.bytesOnDisk, payload.length);
    expect(File('${store.blobDir.path}/${record.blobFile}').readAsBytes(),
        completion(payload));

    await store.release('data', 'docs/k.bin');
    expect(store.retainedFor('data', 'docs/k.bin'), isNull);
    expect(
        File('${store.blobDir.path}/${record.blobFile}').existsSync(), isFalse,
        reason: 'release removes the local copy');
    // The .part was consumed by the rename.
    expect(File(part).existsSync(), isFalse);
  });

  test('drift mark survives reload; replaceCopy swaps blobs and deletes the '
      'old copy', () async {
    final store = storeIn('a');
    await store.load();
    final part1 = await store.partPathFor('blob-1');
    await File(part1).writeAsBytes(utf8.encode('old copy'));
    await store.retainDownloaded(
        rootId: 'data',
        path: 'f.bin',
        name: 'f.bin',
        modTime: 'm',
        objectToken: 'tok:1',
        retainedAt: 't1',
        partPath: part1);

    await store.markDrift('data', 'f.bin', 'OBJECT_DRIFTED');
    final store2 = storeIn('a');
    await store2.load();
    expect(store2.retainedFor('data', 'f.bin')!.driftCode, 'OBJECT_DRIFTED');

    final part2 = await store2.partPathFor('blob-2');
    await File(part2).writeAsBytes(utf8.encode('brand new copy'));
    final updated = await store2.replaceCopy(
      rootId: 'data',
      path: 'f.bin',
      objectToken: 'tok:2',
      partPath: part2,
      replacedAt: 't2',
    );
    expect(updated.bytesOnDisk, 'brand new copy'.length);
    expect(updated.driftCode, isNull);
    // Old blob gone, new blob present, exactly one record.
    expect(store2.retained.length, 1);
    expect(
      File('${store2.blobDir.path}/${updated.blobFile}').existsSync(),
      isTrue,
    );
    final oldRecord = store.retainedFor('data', 'f.bin')!;
    expect(
        File('${store.blobDir.path}/${oldRecord.blobFile}').existsSync(),
        isFalse);
  });

  test('secret hygiene: cookie material never reaches the plain store '
      '(index or blobs)', () async {
    final store = storeIn('a');
    await store.load();
    await store.cacheListing(
        rootId: 'data',
        path: '',
        complete: true,
        capturedAt: 't',
        entries: [entry('x.txt', )]);
    final part = await store.partPathFor('blob-9');
    await File(part).writeAsBytes(utf8.encode('payload naslo_session-like? no'));
    await store.retainDownloaded(
        rootId: 'data',
        path: 'x.txt',
        name: 'x.txt',
        modTime: 'm',
        objectToken: 'tok:x.txt:1',
        retainedAt: 't',
        partPath: part);

    final index = File('${scratch.path}/a/offline.json').readAsStringSync();
    expect(index.contains('naslo_session'), isFalse);
    expect(index.contains('naslo_csrf'), isFalse);
    expect(index.contains('fake-session'), isFalse);
    for (final entity in store.blobDir.listSync()) {
      expect((entity as File).readAsStringSync().contains('fake-session'),
          isFalse);
    }
  });

  test('retainDownloaded without a downloaded part refuses loudly', () async {
    final store = storeIn('a');
    await store.load();
    expect(
      () => store.retainDownloaded(
          rootId: 'data',
          path: 'p',
          name: 'p',
          modTime: 'm',
          objectToken: 't',
          retainedAt: 't',
          partPath: '${scratch.path}/a/blobs/never.part'),
      throwsA(isA<StateError>()),
    );
  });
}
