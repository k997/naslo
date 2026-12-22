/*
 * 文本编辑草稿存储(naslo-sykx):未保存编辑内容的本地持久化。
 *
 * 生命周期纪律:
 *  - 隔离:草稿只落在实例目录的 editor-drafts/ 之下——多 NAS 以目录
 *    边界隔离(offline store 同款);同一实例内以 rootId+path 键控。
 *    草稿内容是文件字节(不是凭据),普通明文存储按构造成立;索引里
 *    不落任何会话材料。
 *  - 内容进 blob 文件,索引只持元数据(baseToken/文件名/保存时刻),
 *    索引与 blob 同写后必观察(tmp → rename → re-read,offline store
 *    的 FileOfflinePersist 同款纪律)。
 *  - 不自动覆盖远端:草稿存在只意味着"这里有未保存的本地编辑",
 *    恢复与丢弃都是用户显式动作。
 *  - release 与 save 都是显式删除:失败保留现场。
 */
import 'dart:convert' show JsonDecoder, JsonEncoder;
import 'dart:io' show Directory, File;

/// 一份未保存的文本编辑草稿。
class EditDraft {
  const EditDraft({
    required this.rootId,
    required this.path,
    required this.fileName,
    required this.baseToken,
    required this.savedAt,
    required this.blobFile,
  });

  final String rootId;

  /// 完整 wire 路径(含文件名)。
  final String path;
  final String fileName;

  /// 草稿所基于的远端版本观察(与服务器冲突判定对账的锚)。
  final String baseToken;
  final String savedAt; // ISO8601 UTC
  final String blobFile;

  String get key => draftKey(rootId, path);

  Map<String, Object?> toJson() => <String, Object?>{
        'rootId': rootId,
        'path': path,
        'fileName': fileName,
        'baseToken': baseToken,
        'savedAt': savedAt,
        'blobFile': blobFile,
      };

  static EditDraft fromJson(Map<String, Object?> j) => EditDraft(
        rootId: j['rootId']! as String,
        path: j['path']! as String,
        fileName: j['fileName']! as String,
        baseToken: j['baseToken'] as String? ?? '',
        savedAt: j['savedAt']! as String,
        blobFile: j['blobFile']! as String,
      );
}

String draftKey(String rootId, String path) => '$rootId\x1f$path';

/// 持久化缝(测试用一次性目录)。
abstract class EditDraftPersist {
  Future<String?> load();

  Future<void> save(String json);
}

/// 文件后端:tmp → rename → re-read 比对(写后必观察)。
class FileEditDraftPersist implements EditDraftPersist {
  FileEditDraftPersist(this.indexFile);

  final File indexFile;

  @override
  Future<String?> load() async {
    if (!await indexFile.exists()) return null;
    return indexFile.readAsString();
  }

  @override
  Future<void> save(String json) async {
    final tmpPath = '${indexFile.path}.tmp';
    await indexFile.parent.create(recursive: true);
    final f = File(tmpPath);
    await f.writeAsString(json, flush: true);
    await f.rename(indexFile.path);
    final written = await indexFile.readAsString();
    if (written != json) {
      throw StateError('edit drafts: index write did not stick');
    }
  }
}

class EditDraftStore {
  EditDraftStore({required this.persist, required String blobDir})
      : blobDir = Directory(blobDir);

  final EditDraftPersist persist;
  final Directory blobDir;

  final Map<String, EditDraft> _drafts = {};
  bool _loaded = false;

  List<EditDraft> get drafts => List.unmodifiable(_drafts.values);

  Future<void> load() async {
    if (_loaded) return;
    final raw = await persist.load();
    if (raw != null && raw.isNotEmpty) {
      try {
        final j = const JsonDecoder().convert(raw) as Map<String, Object?>;
        for (final d in (j['drafts'] as List<Object?>? ?? const <Object?>[])
            .cast<Map<String, Object?>>()
            .map(EditDraft.fromJson)) {
          _drafts[d.key] = d;
        }
      } on FormatException {
        // 索引损坏按空库恢复:草稿丢失是诚实事实,绝不冒充可恢复。
        _drafts.clear();
      }
    }
    _loaded = true;
  }

  EditDraft? draftFor(String rootId, String path) =>
      _drafts[draftKey(rootId, path)];

  /// 草稿正文(装载失败 = 没有可恢复的草稿:调用方按 null 处理并清
  /// 记录——损坏的草稿绝不冒充可恢复内容)。
  Future<String?> readDraft(EditDraft draft) async {
    final f = File('${blobDir.path}/${draft.blobFile}');
    try {
      return await f.readAsString();
    } on Exception {
      await _drop(draft.key);
      return null;
    }
  }

  /// 保存(覆盖同键旧草稿)。写后必观察:blob 字节回读校验。
  Future<EditDraft> writeDraft({
    required String rootId,
    required String path,
    required String fileName,
    required String baseToken,
    required String content,
  }) async {
    await blobDir.create(recursive: true);
    final key = draftKey(rootId, path);
    final old = _drafts[key];
    final blobFile = old?.blobFile ?? 'draft-${DateTime.now().microsecondsSinceEpoch}';
    final f = File('${blobDir.path}/$blobFile');
    await f.writeAsString(content, flush: true);
    final reread = await f.readAsString();
    if (reread != content) {
      throw StateError('edit drafts: blob write did not stick');
    }
    final draft = EditDraft(
      rootId: rootId,
      path: path,
      fileName: fileName,
      baseToken: baseToken,
      savedAt: DateTime.now().toUtc().toIso8601String(),
      blobFile: blobFile,
    );
    _drafts[key] = draft;
    await _persist();
    return draft;
  }

  /// 显式丢弃(用户放弃编辑,或保存成功后)。
  Future<void> release(String rootId, String path) async {
    final draft = _drafts.remove(draftKey(rootId, path));
    if (draft != null) {
      final f = File('${blobDir.path}/${draft.blobFile}');
      if (await f.exists()) {
        await f.delete();
      }
    }
    await _persist();
  }

  Future<void> _drop(String key) async {
    _drafts.remove(key);
    await _persist();
  }

  /// 全清(登出/移除 NAS 的本地清理缝):blob 与索引一并删除,不留给
  /// 同一实例上的下一个账户。个别文件删除失败不阻断整体清理(遗留
  /// 文件失去索引后不再被恢复路径引用)。
  Future<void> clearAll() async {
    _drafts.clear();
    try {
      if (await blobDir.exists()) {
        await blobDir.delete(recursive: true);
      }
    } on Exception {
      // 遗留 blob 无索引引用,不阻断。
    }
    await _persist();
  }

  Future<void> _persist() async {
    final j = <String, Object?>{
      'version': 1,
      'drafts': [for (final d in _drafts.values) d.toJson()],
    };
    await persist.save(const JsonEncoder().convert(j));
  }
}

/// 组装:实例目录下的 editor-drafts/(索引 + blobs/ 子目录)。
EditDraftStore editDraftStoreInDir(String instanceDir) => EditDraftStore(
      persist: FileEditDraftPersist(File('$instanceDir/editor-drafts/index.json')),
      blobDir: '$instanceDir/editor-drafts/blobs',
    );
