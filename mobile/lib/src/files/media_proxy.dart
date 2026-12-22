/*
 * 媒体播放访问适配(naslo-6jv1):应用内 loopback HTTP 代理,把播放器内核
 * (video_player 只会发 GET + 标准 Range 头)翻译到 Core 的 POST 读面
 * (POST /api/v1/files/read,JSON body 单段 Range;contract:
 * internal/api/files.go)。
 *
 * 安全边界(spec 红线,逐条落实):
 *  - 只绑 InternetAddress.loopbackIPv4 + 随机端口(bind port 0);
 *  - 路径携带每会话随机 lease 令牌(Random.secure,32 hex):无令牌/
 *    错令牌一律 404——绝不生成持久有效的 Token URL;
 *  - 每个上游请求都经 NasdClient 发起(POST,会话 Cookie/CSRF 逐请求
 *    注入,服务端逐请求授权);代理自身不缓存任何凭据;
 *  - 生命周期绑定预览屏:close() 关闭 HttpServer,不做任何持久化;
 *    close 之后端口不可连(写后必观察由缝测断言)。
 *
 * Range 翻译:stat 先行取得尺寸与新鲜 objectToken,把播放器的
 * bytes=a- / bytes=a-b / bytes=-N 翻译成读面显式闭区间 bytes=a-e:
 *  - 显式闭区间消费了 stat 尺寸,上游永远收到合法形状(start<=end);
 *  - start 越过尺寸的头按 416 本地应答(Content-Range: bytes * / size)。
 *    这是 HTTP 语义的确定性结论(Range 头 + 刚观察到的资源尺寸),不是
 *    编造服务端事实;转发反而会变成 422(start>end 形状非法),谎报
 *    请求形状。其余拒绝(410/403/404/401…)一律按上游原状态码 + 信封
 *    原文透传,代理不改写服务器的话。
 *  - 无 Range 头按 200 全量(裁决:读面本就支持无 Range 整读,播放器
 *    初次探测与音频文件都走小请求,拒绝全量会让部分内核初始化失败;
 *    代理逐块转发,不整读进内存)。
 *  - 语法不认识的 Range 头(多段/非 bytes 单位)按 RFC 7233 §3.1 忽略,
 *    按 200 全量,不自作聪明替内核决定。
 */

import 'dart:async';
import 'dart:convert' show jsonEncode;
import 'dart:io';
import 'dart:math' show Random;

import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';

/// 一条绑定单个媒体对象会话的 loopback 代理。[open] 完成 stat 观察 +
/// 端口绑定后,[contentUrl] 才可用。
class MediaStreamProxy {
  MediaStreamProxy({
    required NasdClient client,
    required this.rootId,
    required this.wirePath,
    required this.contentType,
    String? objectToken,
  }) : _client = client,
       _entryToken = objectToken;

  final NasdClient _client;
  final String rootId;
  final String wirePath;

  /// 播放器内核的内容类型提示(按扩展名推导的表现提示,如 video/mp4;
  /// 内核据此选择解封装器——loopback 路径不携带文件名,必须显式给)。
  final String contentType;

  /// 列表条目自带的观察(可能是陈旧捕获);open 时 stat 拒 410 则按
  /// 详情面同款补一次无 token 的重观察(服务端文档化的 replan)。
  final String? _entryToken;

  HttpServer? _server;
  String? _lease;
  int _size = 0;
  String _statToken = '';
  bool _closed = false;

  /// stat 观察到的对象字节数(open 后有效)。
  int get size => _size;

  /// 代理是否仍在服务(close 后永远 false)。
  bool get isClosed => _closed;

  int get port => _server?.port ?? 0;

  /// 播放器内核要打开的 URL(loopback + lease 令牌路径;无凭据)。
  Uri get contentUrl {
    final server = _server;
    if (server == null || _lease == null) {
      throw StateError('media proxy: open() must complete before contentUrl');
    }
    return Uri.parse(
      'http://${InternetAddress.loopbackIPv4.address}:${server.port}'
      '/$_lease/content',
    );
  }

  /// stat 先行(新鲜 token + 尺寸),再绑定 loopback 随机端口。typed
  /// 拒绝(ApiError)原样上抛,由预览屏按 formatRefusal 呈现。
  Future<void> open() async {
    gen.FilesStatResponse stat;
    try {
      stat = await _client.filesStat(
        rootId: rootId,
        path: wirePath,
        objectToken: _entryToken,
      );
    } on ApiError catch (e) {
      if (e.status != 410) rethrow;
      // 条目令牌过期/漂移是正常流失:按详情面的文档化补观察重试一次。
      stat = await _client.filesStat(rootId: rootId, path: wirePath);
    }
    _size = stat.size;
    _statToken = stat.objectToken;
    _lease = _randomLease();
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    _server = server;
    server.listen(
      (req) => unawaited(_handle(req)),
      onError: (Object _) {},
      cancelOnError: false,
    );
  }

  /// 关闭代理:端口从此不可连(缝测断言的事实)。幂等。
  Future<void> close() async {
    if (_closed) return;
    _closed = true;
    final server = _server;
    _server = null;
    // force:true 立刻掐断 keep-alive 连接——播放器内核退出时不会优雅
    // 等待空闲连接,代理的生命周期绑定预览屏,不做礼貌等待。
    await server?.close(force: true);
  }

  String _randomLease() {
    final rng = Random.secure();
    return List<String>.generate(
      32,
      (_) => '0123456789abcdef'[rng.nextInt(16)],
    ).join();
  }

  Future<void> _handle(HttpRequest req) async {
    try {
      if (_closed) {
        // close 竞态中迟到的连接:直接掐断,不再服务。
        await req.response.close();
        return;
      }
      if (req.method != 'GET' && req.method != 'HEAD') {
        await _refuse(req, 405, 'METHOD_NOT_ALLOWED', 'media proxy: GET only');
        return;
      }
      if (req.uri.path != '/$_lease/content') {
        // 无令牌/错令牌同形 404:不区分「没有」与「错了」,不给探测者
        // 任何路径结构信息。
        await _refuse(req, 404, 'NOT_FOUND', 'media proxy: no such resource');
        return;
      }

      final range = _explicitRange(req.headers.value('range'), _size);
      if (range != null && range.$1 > range.$2) {
        // start 越过刚观察到的尺寸:416 的 Content-Range 是内核恢复
        // 进度所需的全部事实。
        await _refuse(
          req,
          416,
          'RANGE_NOT_SATISFIABLE',
          'media proxy: requested range not satisfiable',
          contentRange: 'bytes */$_size',
        );
        return;
      }
      if (req.method == 'HEAD') {
        // 内核探测:按 stat 事实应答头部,不发内容读(尺寸/Range 形状
        // 都已确定,HEAD 无体)。
        final head = range;
        final headLen = head == null ? _size : head.$2 - head.$1 + 1;
        req.response.statusCode = head == null ? 200 : 206;
        req.response.headers.set(HttpHeaders.contentTypeHeader, contentType);
        req.response.headers.set(HttpHeaders.acceptRangesHeader, 'bytes');
        req.response.headers.set(HttpHeaders.contentLengthHeader, '$headLen');
        if (head != null) {
          req.response.headers.set(
            HttpHeaders.contentRangeHeader,
            'bytes ${head.$1}-${head.$2}/$_size',
          );
        }
        await req.response.close();
        return;
      }

      final res = await _client.filesReadStream(
        gen.FilesReadRequest(
          rootId: rootId,
          path: wirePath,
          objectToken: _statToken,
          range: range == null ? null : 'bytes=${range.$1}-${range.$2}',
        ),
      );
      final response = req.response;
      response.statusCode = res.statusCode;
      response.headers.set(HttpHeaders.contentTypeHeader, contentType);
      response.headers.set(HttpHeaders.acceptRangesHeader, 'bytes');
      final length = res.contentLength;
      if (length != null && length >= 0) {
        response.headers.set(HttpHeaders.contentLengthHeader, '$length');
      }
      final upstreamRange = res.headers['content-range'];
      if (upstreamRange != null) {
        response.headers.set(HttpHeaders.contentRangeHeader, upstreamRange);
      }
      try {
        // 逐块转发:一个视频绝不整读进内存(与 filesReadStream 同纪律)。
        await response.addStream(res.stream);
        await response.close();
      } on Object {
        // 播放器中途放弃(拖动/退出/重试)是常态:loopback socket 已断,
        // 收尾失败静默——上游流随 addStream 出错一并取消。
      }
    } on ApiError catch (e) {
      // 上游 typed 拒绝:原状态码 + 信封原文透传,代理不改写。
      await _refuse(
        req,
        e.status,
        e.code.name,
        e.message,
        contentRange: e.status == 416 ? 'bytes */$_size' : null,
      );
    } on Object {
      // 传输层失败(上游断开等):对播放器就是一个坏网关,不伪装 200。
      try {
        await _refuse(req, 502, 'BAD_GATEWAY', 'media proxy: upstream failed');
      } on Object {
        // socket 也没了:无事可做。
      }
    }
  }

  Future<void> _refuse(
    HttpRequest req,
    int status,
    String code,
    String message, {
    String? contentRange,
  }) async {
    try {
      req.response.statusCode = status;
      req.response.headers.contentType = ContentType.json;
      if (contentRange != null) {
        req.response.headers.set(HttpHeaders.contentRangeHeader, contentRange);
      }
      req.response.write(
        jsonEncode({'error': {'code': code, 'message': message}}),
      );
      await req.response.close();
    } on Object {
      // 对端已断:无处可写。
    }
  }

  /// 播放器单段 Range 头 -> 读面显式闭区间 (start, end)。null = 按无
  /// Range 处理(头缺席/空文件尾巴/不认识的语法)。[size] 来自 open
  /// 时的新鲜 stat。
  (int, int)? _explicitRange(String? header, int size) {
    if (header == null) return null;
    final h = header.trim();
    final plain = RegExp(r'^bytes=(\d+)-(\d*)$').firstMatch(h);
    if (plain != null) {
      final start = int.parse(plain.group(1)!);
      final endText = plain.group(2)!;
      if (size <= 0) return null; // 空对象:无尾巴可译,按整读(200 空)。
      final end = endText.isEmpty
          ? size - 1
          : _clampEnd(int.parse(endText), size);
      return (start, end);
    }
    final suffix = RegExp(r'^bytes=-(\d+)$').firstMatch(h);
    if (suffix != null) {
      final n = int.parse(suffix.group(1)!);
      if (size <= 0 || n <= 0) return null;
      return (n >= size ? 0 : size - n, size - 1);
    }
    // 多段/未知单位/垃圾:RFC 7233 忽略该头,按 200 全量。
    return null;
  }

  static int _clampEnd(int end, int size) =>
      end >= size ? size - 1 : end;
}
