// 媒体 loopback 代理缝测(naslo-6jv1):真传输 + loopback 契约替身。
//
// 钉住的事实(spec 红线逐条):
//  - 206 + Content-Range 字节正确;open-ended Range 翻译成读面显式闭区间;
//  - 无 lease / 错 lease 一律 404,且不发任何上游读;
//  - 上游 410(OBJECT_GONE)按原状态码 + 信封透传;
//  - 越界 Range 本地 416(Content-Range: bytes */size);
//  - 每会话 lease 随机;close 后端口不可连(写后必观察);
//  - stat 先行:条目 token 陈旧时按详情面同款 replan 一次。
// 注意:不装 TestWidgetsFlutterBinding——flutter_test 的全局 HTTP mock
// 会吞掉 loopback 真传输(缝测同款纪律)。
import 'dart:io';
import 'dart:typed_data' show BytesBuilder;

import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/files/media_proxy.dart';

import '../helpers/fake_nasd.dart';

void main() {
  late FakeNasd nasd;
  late NasdClient client;

  // 64 KiB 可寻址媒体字节(伪随机模式,切片断言不歧义)。
  final mediaBytes = List<int>.generate(64 * 1024, (i) => i & 0xFF);

  setUp(() async {
    nasd = FakeNasd();
    nasd.seedFile('media/song.mp3', mediaBytes);
    final url = await nasd.start();
    client = NasdClient.connect(url);
    await client.login(loginName: 'admin', password: 'correct horse');
  });

  tearDown(() async {
    client.close();
    await nasd.stop();
  });

  Future<MediaStreamProxy> startProxy({String? objectToken}) async {
    final proxy = MediaStreamProxy(
      client: client,
      rootId: nasd.defaultFilesRootId,
      wirePath: 'media/song.mp3',
      contentType: 'audio/mpeg',
      objectToken: objectToken,
    );
    await proxy.open();
    return proxy;
  }

  /// 原生 HttpClient 直连代理(loopback 真传输)。
  Future<HttpClientResponse> request(
    Uri url, {
    String method = 'GET',
    String? range,
  }) async {
    final http = HttpClient();
    final req = await http.openUrl(method, url);
    if (range != null) req.headers.set('Range', range);
    final res = await req.close();
    addTearDown(http.close);
    return res;
  }

  Future<List<int>> body(HttpClientResponse res) async {
    final builder = BytesBuilder(copy: false);
    await for (final chunk in res) {
      builder.add(chunk);
    }
    return builder.takeBytes();
  }

  int readCalls() =>
      nasd.log.where((r) => r.path == '/api/v1/files/read').length;

  test('206 + Content-Range:切片字节逐字节正确', () async {
    final proxy = await startProxy();
    final res = await request(proxy.contentUrl, range: 'bytes=100-199');
    expect(res.statusCode, 206);
    expect(res.headers.value('content-range'), 'bytes 100-199/${mediaBytes.length}');
    expect(res.headers.value('accept-ranges'), 'bytes');
    expect(res.headers.value('content-type'), 'audio/mpeg');
    expect(await body(res), mediaBytes.sublist(100, 200));
    await proxy.close();
  });

  test('open-ended Range 翻译为读面显式闭区间(不转发 a- 形状)', () async {
    final proxy = await startProxy();
    final res = await request(proxy.contentUrl, range: 'bytes=65500-');
    expect(res.statusCode, 206);
    expect(res.headers.value('content-range'),
        'bytes 65500-${mediaBytes.length - 1}/${mediaBytes.length}');
    expect(await body(res), mediaBytes.sublist(65500));
    final read = nasd.lastWhere((r) => r.path == '/api/v1/files/read')!;
    expect(read.body, contains('"range":"bytes=65500-${mediaBytes.length - 1}"'));
    await proxy.close();
  });

  test('bytes=a-b 的 end 越界被钳到 size-1(上游永远收到合法形状)', () async {
    final proxy = await startProxy();
    final res = await request(proxy.contentUrl, range: 'bytes=100-999999');
    expect(res.statusCode, 206);
    expect(await body(res), mediaBytes.sublist(100));
    await proxy.close();
  });

  test('后缀 Range bytes=-N 翻译为显式闭区间', () async {
    final proxy = await startProxy();
    final res = await request(proxy.contentUrl, range: 'bytes=-10');
    expect(res.statusCode, 206);
    expect(await body(res), mediaBytes.sublist(mediaBytes.length - 10));
    final read = nasd.lastWhere((r) => r.path == '/api/v1/files/read')!;
    expect(
      read.body,
      contains('"range":"bytes=${mediaBytes.length - 10}-${mediaBytes.length - 1}"'),
    );
    await proxy.close();
  });

  test('无 Range 头按 200 全量(逐块转发)', () async {
    final proxy = await startProxy();
    final res = await request(proxy.contentUrl);
    expect(res.statusCode, 200);
    expect(res.headers.value('content-type'), 'audio/mpeg');
    expect(await body(res), mediaBytes);
    await proxy.close();
  });

  test('无 lease / 错 lease 一律 404,且不发上游读', () async {
    final proxy = await startProxy();
    final before = readCalls();
    final bare = Uri.parse(
      'http://127.0.0.1:${proxy.port}/content',
    );
    final wrongLease = Uri.parse(
      'http://127.0.0.1:${proxy.port}/${'a' * 32}/content',
    );
    for (final url in [bare, wrongLease]) {
      final res = await request(url);
      expect(res.statusCode, 404, reason: '$url');
      final text = await body(res);
      expect(text, isNotEmpty);
    }
    expect(readCalls(), before);
    await proxy.close();
  });

  test('上游 410 OBJECT_GONE 按原状态码 + 信封透传', () async {
    final proxy = await startProxy();
    nasd.fsFiles.remove('media/song.mp3'); // 对象消失(token 仍指向它)
    final res = await request(proxy.contentUrl, range: 'bytes=0-99');
    expect(res.statusCode, 410);
    final text = String.fromCharCodes(await body(res));
    expect(text, contains('OBJECT_GONE'));
    await proxy.close();
  });

  test('越界 Range 本地 416:Content-Range bytes */size,不发上游读', () async {
    final proxy = await startProxy();
    final before = readCalls();
    final res = await request(
      proxy.contentUrl,
      range: 'bytes=${mediaBytes.length}-',
    );
    expect(res.statusCode, 416);
    expect(res.headers.value('content-range'), 'bytes */${mediaBytes.length}');
    expect(readCalls(), before); // 确定性语义不消费上游预算
    await proxy.close();
  });

  test('HEAD 按 stat 事实应答,不发内容读', () async {
    final proxy = await startProxy();
    final before = readCalls();
    final res = await request(proxy.contentUrl, method: 'HEAD');
    expect(res.statusCode, 200);
    expect(res.headers.value('content-length'), '${mediaBytes.length}');
    expect(readCalls(), before);
    final ranged = await request(proxy.contentUrl, method: 'HEAD', range: 'bytes=0-9');
    expect(ranged.statusCode, 206);
    expect(ranged.headers.value('content-range'),
        'bytes 0-9/${mediaBytes.length}');
    await proxy.close();
  });

  test('stat 先行:陈旧条目 token 拒 410 后 replan 一次,播放不受阻', () async {
    final stale = nasd.tokenFor('media/song.mp3');
    nasd.seedFile('media/song.mp3', mediaBytes); // 世代 +1:token 变陈旧
    final proxy = await startProxy(objectToken: stale);
    expect(proxy.size, mediaBytes.length);
    final res = await request(proxy.contentUrl, range: 'bytes=0-9');
    expect(res.statusCode, 206);
    expect(await body(res), mediaBytes.sublist(0, 10));
    await proxy.close();
  });

  test('close 后端口不可连(写后必观察);重复 close 幂等', () async {
    final proxy = await startProxy();
    final port = proxy.port;
    expect(proxy.isClosed, isFalse);
    await proxy.close();
    await proxy.close();
    expect(proxy.isClosed, isTrue);
    // 端口真的关了:新连接必须被拒(重试几轮回避 TIME-WAIT 抖动)。
    Object? lastError;
    for (var i = 0; i < 10; i++) {
      try {
        final socket = await Socket.connect(
          InternetAddress.loopbackIPv4,
          port,
          timeout: const Duration(milliseconds: 300),
        );
        socket.destroy();
        lastError = null; // 意外连通:再试(内核 keep-alive 收尾竞态)
      } on Object catch (e) {
        lastError = e;
        break;
      }
      await Future<void>.delayed(const Duration(milliseconds: 100));
    }
    expect(lastError, isNotNull, reason: 'port $port must refuse connections');
  });

  test('代理只绑 loopback 随机端口', () async {
    final proxy = await startProxy();
    expect(proxy.contentUrl.host, '127.0.0.1');
    expect(proxy.port, isNot(0));
    // 随机性:同一文件的第二个会话拿到不同 lease(不共享持久 URL)。
    final other = await startProxy();
    expect(other.port, isNot(proxy.port));
    expect(
      other.contentUrl.pathSegments.first,
      isNot(proxy.contentUrl.pathSegments.first),
    );
    await other.close();
    await proxy.close();
  });
}
