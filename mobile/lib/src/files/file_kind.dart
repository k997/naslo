/*
 * 文件能力识别(naslo-sykx):纯函数,输入文件名(+可选 stat 尺寸),
 * 输出该客户端对它的呈现能力。UI 路由据此分发,不做任何 IO。
 *
 * 边界纪律:
 *  - 扩展名只是入口提示。真正的预览类型由 Core 预览面按内容嗅探决定
 *    (internal/api/files_preview.go:「类型由内容决定不看文件名」);
 *    客户端按扩展名猜"值得尝试预览",嗅探不符时服务端 typed 422,
 *    UI 据此诚实回退——绝不把猜测渲染成事实。
 *  - 尺寸阈值是客户端策略(服务端照样强制自己的预算门,双保险):
 *      kMaxEditableBytes   可编辑上限(软键盘场景的实用阈值;
 *                          files/update 服务端 32 MiB 上限之内的再收紧)
 *      kMaxFullTextBytes   全文只读加载上限(超过只渲染服务端文本抽样)
 *  - 音视频(naslo-6jv1):进统一预览屏的媒体面板,经 loopback 代理消费
 *    POST 读面(media_proxy);Office 文档维持"无内置预览"走详情面
 *    (下载 + 下载后系统打开)。
 */

/// 客户端呈现能力的类别(入口路由用,不是 MIME)。
enum FileKind {
  /// 图片:Core 预览面按嗅探转发字节流(png/jpeg/gif/webp/...)。
  image,

  /// Markdown:阅读走渲染视图,编辑走源码。
  markdown,

  /// 文本(含结构化文本与 CSV):阅读/编辑都走文本编辑缝。
  text,

  /// PDF:下载到实例缓存后分页渲染。
  pdf,

  /// 音频(naslo-6jv1):媒体面板经 loopback 代理流式播放(纯音频由
  /// video_player 内核直接消费,不引入第二个播放器)。
  audio,

  /// 视频(naslo-6jv1):媒体面板同上,另有画面与全屏(横屏)切换。
  video,

  /// 无内置预览:详情面(信息/下载/外部打开)承载。
  other,
}

class FileCapability {
  const FileCapability({required this.kind, required this.editable});

  final FileKind kind;

  /// 该文件可进入文本编辑(只看扩展名;尺寸门在打开时按 stat 落地)。
  final bool editable;
}

/// 可编辑的文本族扩展名(P0 清单:TXT/LOG/INI/CONF/MD/JSON/YAML/XML/CSV)。
const Set<String> _editableExtensions = {
  'txt', 'log', 'ini', 'conf', 'cfg', 'md', 'markdown', 'json', 'yaml',
  'yml', 'xml', 'csv',
};

/// 预览面按内容嗅探可产出图片字节流的扩展名(服务端词表是
/// png/jpeg/gif/webp 等 image/*;HEIC 等不入列,嗅探不出就诚实 422)。
const Set<String> _imageExtensions = {
  'jpg', 'jpeg', 'png', 'gif', 'webp', 'bmp',
};

/// 音频扩展名(naslo-6jv1;移动内核 ExoPlayer/AVPlayer 原生可解的常见
/// 容器。不在列的音频扩展名仍走详情面,不冒充能播)。
const Set<String> _audioExtensions = {
  'mp3', 'm4a', 'wav', 'flac', 'aac', 'ogg', 'opus',
};

/// 视频扩展名(naslo-6jv1;同上,按平台内核能力保守收录)。
const Set<String> _videoExtensions = {
  'mp4', 'mov', 'webm', 'mkv', 'm4v',
};

/// 客户端策略阈值(见文件头)。
const int kMaxEditableBytes = 2 << 20; // 2 MiB
const int kMaxFullTextBytes = 16 << 20; // 16 MiB

String _extensionOf(String fileName) {
  final dot = fileName.lastIndexOf('.');
  if (dot < 0 || dot == fileName.length - 1) return '';
  return fileName.substring(dot + 1).toLowerCase();
}

/// 按文件名(扩展名)识别呈现能力。名称只影响入口路由;内容权威在服务端。
FileCapability classifyFile(String fileName) {
  final ext = _extensionOf(fileName);
  if (_imageExtensions.contains(ext)) {
    return const FileCapability(kind: FileKind.image, editable: false);
  }
  if (ext == 'pdf') {
    return const FileCapability(kind: FileKind.pdf, editable: false);
  }
  if (_audioExtensions.contains(ext)) {
    return const FileCapability(kind: FileKind.audio, editable: false);
  }
  if (_videoExtensions.contains(ext)) {
    return const FileCapability(kind: FileKind.video, editable: false);
  }
  if (ext == 'md' || ext == 'markdown') {
    return const FileCapability(kind: FileKind.markdown, editable: true);
  }
  if (_editableExtensions.contains(ext)) {
    return const FileCapability(kind: FileKind.text, editable: true);
  }
  // 未识别扩展名仍可尝试预览面(服务端按内容嗅探),但不可编辑。
  return const FileCapability(kind: FileKind.other, editable: false);
}

/// 按文件名(扩展名)推导媒体内容类型提示(media_proxy 的 Content-Type
/// 表现提示;loopback URL 不携带文件名,内核必须显式被告知容器)。
/// 不在词表的扩展名返回 null(调用方不该为非媒体文件起代理)。
String? mediaMimeOf(String fileName) {
  final ext = _extensionOf(fileName);
  const audio = <String, String>{
    'mp3': 'audio/mpeg',
    'm4a': 'audio/mp4',
    'wav': 'audio/x-wav',
    'flac': 'audio/flac',
    'aac': 'audio/aac',
    'ogg': 'audio/ogg',
    'opus': 'audio/ogg',
  };
  const video = <String, String>{
    'mp4': 'video/mp4',
    'm4v': 'video/x-m4v',
    'mov': 'video/quicktime',
    'webm': 'video/webm',
    'mkv': 'video/x-matroska',
  };
  return audio[ext] ?? video[ext];
}

/// 打开时按 stat 尺寸落地的文本编辑门。返回 null = 允许编辑;
/// 否则是拒绝的原因分类(UI 据此呈现"只读"还是"抽样只读")。
TextLoadTier textLoadTierFor(int size) {
  if (size <= kMaxEditableBytes) return TextLoadTier.fullEditable;
  if (size <= kMaxFullTextBytes) return TextLoadTier.fullReadonly;
  return TextLoadTier.sampleOnly;
}

enum TextLoadTier {
  /// 全文加载,可编辑。
  fullEditable,

  /// 全文加载,只读(超过编辑阈值)。
  fullReadonly,

  /// 只渲染服务端文本抽样(头部 256 KiB,服务端预算)。
  sampleOnly,
}
