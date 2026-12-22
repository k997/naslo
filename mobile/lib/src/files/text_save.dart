/*
 * 文本保存流(naslo-sykx):编辑内容回写 Core 的唯一通道是条件覆盖写
 * (POST /api/v1/files/update,objectToken 前置条件)。本文件把 wire
 * 结果收敛为三态——SUCCEEDED(新版本观察)/CONFLICT(409,远端已
 * 漂移)/ FAILED(其余一切,本地内容保留)——调用方按态呈现,绝不把
 * UNCERTAIN 当成功,也绝不在失败时丢弃编辑内容。
 */
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';
import 'preview_content.dart';

sealed class TextSaveResult {
  const TextSaveResult();
}

/// 保存生效(服务端已应答新版本证据)。
class TextSaveCommitted extends TextSaveResult {
  const TextSaveCommitted(this.result);

  final gen.FilesUpdateResult result;
}

/// 版本冲突:远端文件在编辑期间被改变。本地编辑内容原样保留,处置
/// (重载远端/保留草稿)是用户的显式选择。
class TextSaveConflict extends TextSaveResult {
  const TextSaveConflict();
}

/// 其余失败(typed 拒绝或传输失败)。编辑内容原样保留。
class TextSaveFailed extends TextSaveResult {
  const TextSaveFailed(this.error);

  final Object error;
}

/// 三态保存。永不盲重试(确定性冲突重发只会再撞 409;传输失败是否
/// 重试由用户决定)。
Future<TextSaveResult> saveTextDocument({
  required NasdClient client,
  required String rootId,
  required String wirePath,
  required String baseToken,
  required String content,
  required bool hadBom,
  TextLineEnding ending = TextLineEnding.lf,
}) async {
  try {
    final result = await client.filesUpdateContent(
      rootId: rootId,
      path: wirePath,
      objectToken: baseToken,
      content: encodeTextDocument(content, hadBom: hadBom, ending: ending),
    );
    return TextSaveCommitted(result);
  } on ApiError catch (e) {
    if (e.status == 409) return const TextSaveConflict();
    return TextSaveFailed(e);
  } on Exception catch (e) {
    return TextSaveFailed(e);
  }
}
