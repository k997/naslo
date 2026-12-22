/*
 * 预览内容装载(naslo-sykx):预览面 UI 与 Core 读面之间的那一层。
 *
 * 观察链纪律(与 DownloadRunner 同款):先 stat 取得新鲜 objectToken 与
 * 尺寸,再按尺寸走对应读取腿——
 *   文本全文:files/read(无 Range = 200 全量;字节量受本地分层门约束,
 *     分层门永远低于服务端预算);
 *   文本抽样:files/preview(服务端嗅探 text/plain + 256 KiB 头部,
 *     UTF-8 边界由服务端裁齐);
 *   图片:files/preview(服务端按内容嗅探,与扩展名无关;嗅探不出 =
 *     typed 422,UI 诚实回退);
 *   PDF:DownloadRunner 到实例缓存,文件名按 (rootId,path,objectToken)
 *     寻址——不同版本必不同名,陈旧条目永远渲染不出来。
 *
 * 文本保真:严格 UTF-8 解码(解码失败 = 不是文本,如实按不支持处理,
 * 绝不用 allowMalformed 冒充可编辑文本);BOM 检出后剥离供编辑器使用、
 * 保存时原样补回。行尾:re_editor 内部一律归一为 \n,装载层因此记录
 * 原文件行尾(CRLF/LF)、剥离 \r 供编辑、保存时按原行尾回填——混合
 * 行尾的文件保存后按多数行尾统一(与主流编辑器一致),绝不静默把
 * CRLF 文件改写成 LF。
 */
import 'dart:async' show unawaited;
import 'dart:convert' show utf8;
import 'dart:io' show Directory, File;
import 'dart:typed_data';

import 'package:crypto/crypto.dart' show sha256;
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';
import 'download_runner.dart';
import 'file_kind.dart';

/// 一份装载完成的文本文档:[content] 是编辑器看到的文本(BOM 已剥离、
/// 行尾已归一为 \n);[baseToken] 是装载时的新鲜版本观察(保存时作为
/// 条件覆盖写的前置条件原样回传);[hadBom] 与 [lineEnding] 记录原文件
/// 的保真要素,保存时原样回填。
class TextDocument {
  TextDocument({
    required this.content,
    required this.baseToken,
    required this.hadBom,
    required this.lineEnding,
    required this.truncated,
    required this.size,
  });

  final String content;

  /// 装载时的新鲜版本观察;保存生效/冲突重载后被回填为新的锚
  /// (写后必观察:锚永远是服务端应答,绝非本地推测)。
  String baseToken;
  final bool hadBom;

  /// 原文件的行尾(装载时检出,保存时回填)。
  final TextLineEnding lineEnding;

  /// true = 只装载了服务端抽样(头部),不是全文。
  final bool truncated;

  /// 服务端观察到的文件字节数。
  final int size;
}

enum TextLineEnding { lf, crlf }

/// 全文读取的本地字节上限:分层门 + 余量(多出的字节只用于判定
/// 「服务端在两次观察之间长了」,超限即 typed 拒绝,绝不静默截断)。
int _fullReadCap(TextLoadTier tier) {
  final base = tier == TextLoadTier.fullEditable
      ? kMaxEditableBytes
      : kMaxFullTextBytes;
  return base + 1;
}

/// stat → 读取 的文本装载腿。[tier] 决定全文还是抽样(见 file_kind)。
Future<TextDocument> loadTextDocument({
  required NasdClient client,
  required String rootId,
  required String wirePath,
  String? objectToken,
  required TextLoadTier tier,
}) async {
  if (tier == TextLoadTier.sampleOnly) {
    final bytes = await client.filesPreviewBytes(
      gen.FilesPreviewRequest(rootId: rootId, path: wirePath),
    );
    final (normalized, ending) = _normalizeLineEndings(_decodeStrict(bytes));
    return TextDocument(
      content: normalized,
      baseToken: objectToken ?? '',
      hadBom: _hasUtf8Bom(bytes),
      lineEnding: ending,
      truncated: true,
      size: bytes.length,
    );
  }
  // 全文腿:先 stat(新鲜 token + 尺寸),再按句柄读全量。
  final stat = await client.filesStat(rootId: rootId, path: wirePath);
  final bytes = await _readWhole(
    client,
    gen.FilesReadRequest(rootId: rootId, path: wirePath),
    maxBytes: _fullReadCap(tier),
  );
  if (bytes.length > _fullReadCap(tier) - 1) {
    throw ApiError.internal(
      status: 0,
      message: 'preview: text grew past the load budget mid-read',
    );
  }
  final text = _decodeStrict(bytes);
  final (normalized, ending) = _normalizeLineEndings(text);
  return TextDocument(
    content: normalized,
    baseToken: stat.objectToken,
    hadBom: _hasUtf8Bom(bytes),
    lineEnding: ending,
    truncated: false,
    size: stat.size,
  );
}

/// 行尾检出与归一:含 \r\n 即按 CRLF(混合行尾按多数行尾统一的主流
/// 编辑器语义);其余按 LF。返回归一后的文本与检出的行尾。
(String, TextLineEnding) _normalizeLineEndings(String text) {
  if (text.contains('\r\n')) {
    return (text.replaceAll('\r\n', '\n'), TextLineEnding.crlf);
  }
  return (text, TextLineEnding.lf);
}

String _decodeStrict(Uint8List bytes) {
  var from = 0;
  if (_hasUtf8Bom(bytes)) from = 3;
  return utf8.decode(bytes.sublist(from)); // strict: 非法序列 = FormatException
}

bool _hasUtf8Bom(Uint8List bytes) =>
    bytes.length >= 3 &&
    bytes[0] == 0xEF &&
    bytes[1] == 0xBB &&
    bytes[2] == 0xBF;

/// 保存腿的逆变换:行尾按 [ending] 回填,BOM 按 [hadBom] 补回。
Uint8List encodeTextDocument(
  String content, {
  required bool hadBom,
  TextLineEnding ending = TextLineEnding.lf,
}) {
  final restored = ending == TextLineEnding.crlf
      ? content.replaceAll('\n', '\r\n')
      : content;
  final bytes = utf8.encode(restored);
  if (!hadBom) return Uint8List.fromList(bytes);
  final withBom = Uint8List(bytes.length + 3);
  withBom[0] = 0xEF;
  withBom[1] = 0xBB;
  withBom[2] = 0xBF;
  withBom.setRange(3, withBom.length, bytes);
  return withBom;
}

/// 图片预览装载:预览面的嗅探字节流(≤ 服务端 maxPreviewBytes;超限是
/// typed 413,不截断冒充)。调用方拿到的是完整图片字节。
Future<Uint8List> loadImagePreview({
  required NasdClient client,
  required String rootId,
  required String wirePath,
  String? objectToken,
}) => client.filesPreviewBytes(
      gen.FilesPreviewRequest(
        rootId: rootId,
        path: wirePath,
        objectToken: objectToken,
      ),
    );

/// PDF 的本地渲染副本路径(版本寻址)。缓存目录不可用时返回 null
/// (调用方诚实拒绝预览,不落临时目录)。
String pdfCachePath({
  required String cacheDir,
  required String rootId,
  required String wirePath,
  required String objectToken,
}) {
  final key = sha256
      .convert(utf8.encode('$rootId\x1f$wirePath\x1f$objectToken'))
      .toString();
  return '$cacheDir/preview-pdf/$key.pdf';
}

/// PDF 装载:版本寻址缓存命中(尺寸与本次 stat 一致)直接复用;否则
/// DownloadRunner 下载到 .part 再原子改名。返回可交给渲染器的本地路径。
Future<String> loadPdfCopy({
  required NasdClient client,
  required String rootId,
  required String wirePath,
  required String cacheDir,
  String? objectToken,
}) async {
  gen.FilesStatResponse stat;
  try {
    stat = await client.filesStat(
      rootId: rootId,
      path: wirePath,
      objectToken: objectToken,
    );
  } on ApiError catch (e) {
    // 陈旧 token(离线快照列表等):按详情面同款无 token 重plan 一次。
    if (e.status != 410) rethrow;
    stat = await client.filesStat(rootId: rootId, path: wirePath);
  }
  final dest = pdfCachePath(
    cacheDir: cacheDir,
    rootId: rootId,
    wirePath: wirePath,
    objectToken: stat.objectToken,
  );
  await File(dest).parent.create(recursive: true);
  final existing = File(dest);
  if (await existing.exists() && await existing.length() == stat.size) {
    return dest;
  }
  final partPath = '$dest.part';
  final runner = DownloadRunner(client: client);
  final slash = wirePath.lastIndexOf('/');
  final dirWire = slash <= 0 ? '' : wirePath.substring(0, slash);
  final fileName = slash <= 0 ? wirePath : wirePath.substring(slash + 1);
  final result = await runner.run(
    DownloadDraft(
      rootId: rootId,
      dirWire: dirWire,
      fileName: fileName,
      destPath: partPath,
      objectToken: stat.objectToken,
    ),
  );
  switch (result) {
    case DownloadCommitted():
      final part = File(partPath);
      await part.rename(dest);
      unawaited(prunePdfCache(cacheDir));
      return dest;
    case DownloadFailed(:final error):
      throw error;
  }
}

/// 缓存修剪:删除 7 天前的渲染副本。失败静默(缓存是展示面的事,
/// 不反客为主影响预览)。
Future<void> prunePdfCache(String cacheDir) async {
  try {
    final dir = Directory('$cacheDir/preview-pdf');
    if (!await dir.exists()) return;
    final cutoff = DateTime.now().subtract(const Duration(days: 7));
    await for (final entity in dir.list()) {
      if (entity is! File) continue;
      final stat = await entity.stat();
      if (stat.modified.isBefore(cutoff)) {
        await entity.delete();
      }
    }
  } on Exception {
    // 缓存修剪失败不影响预览。
  }
}

/// 一次性收集响应体(有界):超过 [maxBytes] 即抛,不静默截断。
Future<Uint8List> _readWhole(
  NasdClient client,
  gen.FilesReadRequest req, {
  required int maxBytes,
}) async {
  final res = await client.filesReadStream(req);
  final builder = BytesBuilder(copy: false);
  await for (final chunk in res.stream) {
    builder.add(chunk);
    if (builder.length > maxBytes) {
      throw ApiError.internal(
        status: res.statusCode,
        message: 'preview: text exceeds the load budget',
      );
    }
  }
  return builder.takeBytes();
}
