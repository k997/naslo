// 编辑草稿存储钉测(naslo-sykx):持久化、隔离键、损坏处理、全清。
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/files/edit_draft_store.dart';

void main() {
  late Directory dir;
  late EditDraftStore store;

  setUp(() async {
    dir = await Directory.systemTemp.createTemp('naslo-drafts');
    store = editDraftStoreInDir(dir.path);
    await store.load();
  });

  tearDown(() async {
    if (await dir.exists()) {
      await dir.delete(recursive: true);
    }
  });

  test('写后必观察:writeDraft 落盘并可读回(重启实例后仍在)', () async {
    await store.writeDraft(
      rootId: 'spc-1',
      path: 'docs/a.txt',
      fileName: 'a.txt',
      baseToken: 'tok:docs/a.txt:3',
      content: 'hello draft',
    );
    // 新实例(模拟进程重启)从盘上恢复。
    final fresh = editDraftStoreInDir(dir.path);
    await fresh.load();
    final draft = fresh.draftFor('spc-1', 'docs/a.txt');
    expect(draft, isNotNull);
    expect(draft!.baseToken, 'tok:docs/a.txt:3');
    expect(draft.fileName, 'a.txt');
    expect(await fresh.readDraft(draft), 'hello draft');
  });

  test('同键覆盖:旧草稿被替换,不产生第二份', () async {
    await store.writeDraft(
      rootId: 'spc-1',
      path: 'docs/a.txt',
      fileName: 'a.txt',
      baseToken: 'tok:1',
      content: 'v1',
    );
    await store.writeDraft(
      rootId: 'spc-1',
      path: 'docs/a.txt',
      fileName: 'a.txt',
      baseToken: 'tok:1',
      content: 'v2',
    );
    final draft = store.draftFor('spc-1', 'docs/a.txt');
    expect(await store.readDraft(draft!), 'v2');
  });

  test('隔离:rootId+path 键控,不同根/路径互不可见', () async {
    await store.writeDraft(
      rootId: 'spc-1',
      path: 'docs/a.txt',
      fileName: 'a.txt',
      baseToken: 'tok:1',
      content: 'one',
    );
    await store.writeDraft(
      rootId: 'spc-2',
      path: 'docs/a.txt',
      fileName: 'a.txt',
      baseToken: 'tok:2',
      content: 'two',
    );
    expect(
      await store.readDraft(store.draftFor('spc-1', 'docs/a.txt')!),
      'one',
    );
    expect(
      await store.readDraft(store.draftFor('spc-2', 'docs/a.txt')!),
      'two',
    );
    expect(store.draftFor('spc-3', 'docs/a.txt'), isNull);
  });

  test('release 删除内容与记录;release 未存在的键是幂等空操作', () async {
    await store.writeDraft(
      rootId: 'spc-1',
      path: 'a.txt',
      fileName: 'a.txt',
      baseToken: 'tok:1',
      content: 'x',
    );
    await store.release('spc-1', 'a.txt');
    expect(store.draftFor('spc-1', 'a.txt'), isNull);
    await store.release('spc-1', 'a.txt'); // 幂等
    expect(store.draftFor('spc-1', 'a.txt'), isNull);
  });

  test('blob 损坏时 readDraft 返回 null 并清记录(损坏不冒充可恢复)', () async {
    final draft = await store.writeDraft(
      rootId: 'spc-1',
      path: 'a.txt',
      fileName: 'a.txt',
      baseToken: 'tok:1',
      content: 'x',
    );
    await File('${dir.path}/editor-drafts/blobs/${draft.blobFile}')
        .delete();
    expect(await store.readDraft(draft), isNull);
    expect(store.draftFor('spc-1', 'a.txt'), isNull);
  });

  test('clearAll 删 blob 与索引(登出缝)', () async {
    await store.writeDraft(
      rootId: 'spc-1',
      path: 'a.txt',
      fileName: 'a.txt',
      baseToken: 'tok:1',
      content: 'secret work',
    );
    await store.clearAll();
    final fresh = editDraftStoreInDir(dir.path);
    await fresh.load();
    expect(fresh.drafts, isEmpty);
  });

  test('索引损坏(非 JSON)按空库恢复,不抛', () async {
    await store.writeDraft(
      rootId: 'spc-1',
      path: 'a.txt',
      fileName: 'a.txt',
      baseToken: 'tok:1',
      content: 'x',
    );
    await File(
      '${dir.path}/editor-drafts/index.json',
    ).writeAsString('not json {');
    final fresh = editDraftStoreInDir(dir.path);
    await fresh.load();
    expect(fresh.drafts, isEmpty);
  });
}
