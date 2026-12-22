// 文本装载与保存流钉测(naslo-sykx):真传输 + loopback 契约替身。
//
// 钉住的事实:
//  - 装载走 stat→read 观察链;baseToken 是 stat 的新鲜 token;
//  - 全文腿分层门(可编辑/只读)与严格 UTF-8(非法序列 = 拒绝冒充);
//  - BOM/行尾保真:装载剥离、保存回填,字节级对账;
//  - 抽样腿走预览面,截断标记如实;
//  - 保存三态:生效(新 token + 新字节)/ 409 冲突 / 失败保留内容。
import 'dart:convert' show utf8;
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/files/file_kind.dart';
import 'package:naslo_mobile/src/files/preview_content.dart';
import 'package:naslo_mobile/src/files/text_save.dart';

import '../helpers/fake_nasd.dart';

void main() {
  // 注意:不装 TestWidgetsFlutterBinding——flutter_test 的全局 HTTP mock
  // 会吞掉 loopback 真传输(seam 测试同款纪律,真 HttpClient 走真实
  // socket,HttpOverrides 无需介入:纯 dart test 无 mock)。
  late FakeNasd nasd;
  late NasdClient client;

  setUp(() async {
    nasd = FakeNasd();
  });

  tearDown(() async {
    await nasd.stop();
  });

  Future<void> start() async {
    final url = await nasd.start();
    client = NasdClient.connect(url);
    await client.login(loginName: 'admin', password: 'correct horse');
  }

  group('loadTextDocument', () {
    test('全文腿:stat→read,baseToken 是新鲜观察,内容逐字节一致', () async {
      const text = 'hello naslo\nsecond line';
      nasd.seedFile('docs/a.txt', utf8.encode(text));
      await start();

      final doc = await loadTextDocument(
        client: client,
        rootId: nasd.defaultFilesRootId,
        wirePath: 'docs/a.txt',
        tier: TextLoadTier.fullEditable,
      );
      expect(doc.content, text);
      expect(doc.baseToken, nasd.tokenFor('docs/a.txt'));
      expect(doc.hadBom, isFalse);
      expect(doc.lineEnding, TextLineEnding.lf);
      expect(doc.truncated, isFalse);
      expect(doc.size, utf8.encode(text).length);
    });

    test('CRLF 保真:装载归一 \\n,记录 crlf,保存回填 CRLF', () async {
      final bytes = utf8.encode('a\r\nb\r\n');
      nasd.seedFile('crlf.txt', bytes);
      await start();

      final doc = await loadTextDocument(
        client: client,
        rootId: nasd.defaultFilesRootId,
        wirePath: 'crlf.txt',
        tier: TextLoadTier.fullEditable,
      );
      expect(doc.content, 'a\nb\n');
      expect(doc.lineEnding, TextLineEnding.crlf);

      final out = encodeTextDocument(
        doc.content,
        hadBom: doc.hadBom,
        ending: doc.lineEnding,
      );
      expect(out, bytes);
    });

    test('BOM 保真:装载剥离,保存补回', () async {
      final bytes = <int>[0xEF, 0xBB, 0xBF, ...utf8.encode('内容')];
      nasd.seedFile('bom.txt', bytes);
      await start();

      final doc = await loadTextDocument(
        client: client,
        rootId: nasd.defaultFilesRootId,
        wirePath: 'bom.txt',
        tier: TextLoadTier.fullEditable,
      );
      expect(doc.hadBom, isTrue);
      expect(doc.content, '内容');

      final out = encodeTextDocument(
        doc.content,
        hadBom: doc.hadBom,
        ending: doc.lineEnding,
      );
      expect(out, bytes);
    });

    test('非法 UTF-8:strict 解码抛 FormatException(绝不冒充文本)', () async {
      nasd.seedFile('bin.txt', <int>[0x68, 0xFF, 0xFE, 0x00, 0x01]);
      await start();

      expect(
        () => loadTextDocument(
          client: client,
          rootId: nasd.defaultFilesRootId,
          wirePath: 'bin.txt',
          tier: TextLoadTier.fullEditable,
        ),
        throwsFormatException,
      );
    });

    test('抽样腿:走预览面,截断如实呈现', () async {
      final big = utf8.encode('x' * (262144 + 1024));
      nasd.seedFile('big.log', big);
      await start();

      final doc = await loadTextDocument(
        client: client,
        rootId: nasd.defaultFilesRootId,
        wirePath: 'big.log',
        tier: TextLoadTier.sampleOnly,
      );
      expect(doc.truncated, isTrue);
      expect(doc.content.length, 262144);
    });
  });

  group('saveTextDocument', () {
    test('生效:新版本证据回填(写后必观察),服务器字节被替换', () async {
      nasd.seedFile('docs/a.txt', utf8.encode('old'));
      await start();
      final stat = await client.filesStat(
        rootId: nasd.defaultFilesRootId,
        path: 'docs/a.txt',
      );

      final result = await saveTextDocument(
        client: client,
        rootId: nasd.defaultFilesRootId,
        wirePath: 'docs/a.txt',
        baseToken: stat.objectToken,
        content: 'new content',
        hadBom: false,
      );
      expect(result, isA<TextSaveCommitted>());
      final committed = result as TextSaveCommitted;
      expect(committed.result.size, utf8.encode('new content').length);
      // 新 token != 旧 token(版本推进)。
      expect(committed.result.objectToken, isNot(stat.objectToken));
      // 服务器字节确实是新内容(再读对账)。
      expect(nasd.fileBytes('docs/a.txt'), utf8.encode('new content'));
    });

    test('远端漂移:条件覆盖写 409 → CONFLICT,服务器字节零触碰', () async {
      nasd.seedFile('docs/a.txt', utf8.encode('v1'));
      await start();
      final staleToken = await client
          .filesStat(rootId: nasd.defaultFilesRootId, path: 'docs/a.txt')
          .then((s) => s.objectToken);
      // 另一端改了文件(代际推进)。
      nasd.seedFile('docs/a.txt', utf8.encode('changed elsewhere'));

      final result = await saveTextDocument(
        client: client,
        rootId: nasd.defaultFilesRootId,
        wirePath: 'docs/a.txt',
        baseToken: staleToken,
        content: 'my local edit',
        hadBom: false,
      );
      expect(result, isA<TextSaveConflict>());
      expect(nasd.fileBytes('docs/a.txt'), utf8.encode('changed elsewhere'));
    });

    test('传输失败 → FAILED(三态,不折叠成冲突)', () async {
      nasd.seedFile('docs/a.txt', utf8.encode('v1'));
      await start();
      final stat = await client.filesStat(
        rootId: nasd.defaultFilesRootId,
        path: 'docs/a.txt',
      );
      await nasd.stop();

      final result = await saveTextDocument(
        client: client,
        rootId: nasd.defaultFilesRootId,
        wirePath: 'docs/a.txt',
        baseToken: stat.objectToken,
        content: 'edit',
        hadBom: false,
      );
      expect(result, isA<TextSaveFailed>());
    });

    test('typed 拒绝(403 等)→ FAILED 且错误可呈现,不是冲突', () async {
      nasd.seedFile('docs/a.txt', utf8.encode('v1'));
      await start();
      final stat = await client.filesStat(
        rootId: nasd.defaultFilesRootId,
        path: 'docs/a.txt',
      );
      nasd.nextUpdateRefusal = {
        'status': 403,
        'code': 'PERMISSION_DENIED',
        'message': 'files: write denied by policy',
      };
      final result = await saveTextDocument(
        client: client,
        rootId: nasd.defaultFilesRootId,
        wirePath: 'docs/a.txt',
        baseToken: stat.objectToken,
        content: 'edit',
        hadBom: false,
      );
      expect(result, isA<TextSaveFailed>());
      final failed = result as TextSaveFailed;
      expect(failed.error, isA<Object>());
    });
  });

  group('loadImagePreview', () {
    test('预览面字节透传;内容嗅探不出的二进制 typed 422(类型由内容决定,'
        '不看文件名)', () async {
      nasd.previewBytes['pic/a.png'] = (
        mime: 'image/png',
        bytes: FakeNasd.tinyPng,
      );
      nasd.seedFile('pic/a.png', FakeNasd.tinyPng);
      // 真二进制(嗅探不出 image/*,也不是合法 UTF-8 文本)→ 422。
      nasd.seedFile('pic/blob.png', <int>[0x00, 0x01, 0xFF, 0xFE, 0xD8]);
      await start();

      final bytes = await loadImagePreview(
        client: client,
        rootId: nasd.defaultFilesRootId,
        wirePath: 'pic/a.png',
      );
      expect(bytes, FakeNasd.tinyPng);

      expect(
        () => loadImagePreview(
          client: client,
          rootId: nasd.defaultFilesRootId,
          wirePath: 'pic/blob.png',
        ),
        throwsA(
          isA<Object>().having(
            (e) => '$e',
            'typed UNSUPPORTED',
            contains('UNSUPPORTED'),
          ),
        ),
      );
    });

    test('扩展名说图片、内容是文本:服务端按内容出文本样例(不盲信扩展名)',
        () async {
      nasd.seedFile('tricky/png', utf8.encode('just text'));
      await start();
      final bytes = await loadImagePreview(
        client: client,
        rootId: nasd.defaultFilesRootId,
        wirePath: 'tricky/png',
      );
      expect(utf8.decode(bytes), 'just text');
    });
  });

  group('loadPdfCopy', () {
    test('版本寻址缓存:命中复用,版本推进后重下', () async {
      nasd.seedFile('docs/doc.pdf', List<int>.generate(64, (i) => i));
      await start();
      final root = nasd.defaultFilesRootId;
      const dir = '/tmp/naslo-pdf-test';

      final first = await loadPdfCopy(
        client: client,
        rootId: root,
        wirePath: 'docs/doc.pdf',
        cacheDir: dir,
      );
      expect(File(first).existsSync(), isTrue);
      expect(File(first).lengthSync(), 64);

      // 同版本二次装载:同一路径(缓存命中)。
      final second = await loadPdfCopy(
        client: client,
        rootId: root,
        wirePath: 'docs/doc.pdf',
        cacheDir: dir,
      );
      expect(second, first);

      // 版本推进:新缓存名,内容是新的。
      nasd.seedFile('docs/doc.pdf', List<int>.generate(32, (i) => i * 2));
      final third = await loadPdfCopy(
        client: client,
        rootId: root,
        wirePath: 'docs/doc.pdf',
        cacheDir: dir,
      );
      expect(third, isNot(first));
      expect(File(third).lengthSync(), 32);

      await Directory(dir).delete(recursive: true);
    });
  });
}
