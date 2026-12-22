import 'dart:convert';
import 'dart:io';
import 'package:crypto/crypto.dart';

import 'upload_engine.dart';

/// A user-controlled recovery bookmark, not an automatically drained queue.
/// One instance directory owns these anchors. No credential material is stored.
class UploadResumeAnchor {
  UploadResumeAnchor({
    required this.draft,
    required this.uid,
    required this.digest,
  });
  final UploadDraft draft;
  final String uid;
  final String digest;

  Map<String, String> toJson() => {
    'rootId': draft.rootId,
    'localPath': draft.localPath,
    'fileName': draft.fileName,
    'targetDirWire': draft.targetDirWire,
    'uid': uid,
    'digest': digest,
  };

  factory UploadResumeAnchor.fromJson(Map<String, dynamic> value) {
    String field(String key) {
      final v = value[key];
      if (v is! String) throw const FormatException('invalid upload bookmark');
      return v;
    }

    final uid = field('uid');
    final digest = field('digest');
    if (uid.isEmpty || !RegExp(r'^[a-f0-9]{64}$').hasMatch(digest)) {
      throw const FormatException('invalid upload identity');
    }
    return UploadResumeAnchor(
      draft: UploadDraft(
        rootId: field('rootId'),
        localPath: field('localPath'),
        fileName: field('fileName'),
        targetDirWire: field('targetDirWire'),
      ),
      uid: uid,
      digest: digest,
    );
  }
}

class UploadResumeStore {
  UploadResumeStore(String documentsDir)
    : directory = Directory('$documentsDir/upload-resume');
  final Directory directory;

  String _key(UploadDraft draft) => sha256
      .convert(
        utf8.encode(
          jsonEncode([
            draft.rootId,
            draft.targetDirWire,
            draft.fileName,
            draft.localPath,
          ]),
        ),
      )
      .toString();

  File _file(UploadDraft draft) =>
      File('${directory.path}/${_key(draft)}.json');

  /// Synchronous because the engine's identity callback must persist and
  /// observe the anchor BEFORE it sends another chunk.
  void save(UploadResumeAnchor anchor) {
    directory.createSync(recursive: true);
    final encoded = jsonEncode(anchor.toJson());
    final dest = _file(anchor.draft);
    final temp = File('${dest.path}.tmp');
    temp.writeAsStringSync(encoded, flush: true);
    temp.renameSync(dest.path);
    if (dest.readAsStringSync() != encoded) {
      throw const FileSystemException('upload bookmark write was not observed');
    }
  }

  UploadResumeAnchor? read(UploadDraft draft) {
    final file = _file(draft);
    if (!file.existsSync()) return null;
    final anchor = UploadResumeAnchor.fromJson(
      jsonDecode(file.readAsStringSync()) as Map<String, dynamic>,
    );
    if (_key(anchor.draft) != _key(draft)) {
      throw const FormatException('upload bookmark identity mismatch');
    }
    return anchor;
  }

  List<UploadResumeAnchor> list(String rootId) {
    if (!directory.existsSync()) return [];
    return directory
        .listSync()
        .whereType<File>()
        .where((file) => file.path.endsWith('.json'))
        .map(
          (file) => UploadResumeAnchor.fromJson(
            jsonDecode(file.readAsStringSync()) as Map<String, dynamic>,
          ),
        )
        .where((anchor) => anchor.draft.rootId == rootId)
        .toList();
  }

  void remove(UploadDraft draft) {
    final file = _file(draft);
    if (file.existsSync()) file.deleteSync();
    if (file.existsSync()) {
      throw const FileSystemException(
        'upload bookmark removal was not observed',
      );
    }
  }
}
