/*
 * 文本/Markdown 预览面板(naslo-sykx)。
 *
 * 形态:
 *  - 阅读态:re_editor 只读渲染(行号 + 按扩展名语法高亮 + 选择复制);
 *    Markdown 文件多一个「渲染/源码」切换,渲染视图是独立的只读呈现,
 *    不回写源码(格式化预览绝不隐式修改原文件)。
 *  - 编辑态:同一编辑器解除只读;查找/替换条走 re_editor 的
 *    CodeFindController(标签本地化,不用库内英文物料)。
 *
 * 编辑器内容状态(controller、脏标记、草稿)归上层预览屏所有;本面板
 * 只呈现。行尾/UTF-8/BOM 保真在装载层(preview_content.dart)完成。
 */
import 'package:flutter/material.dart';
import 'package:markdown_widget/config/all.dart';
import 'package:markdown_widget/widget/all.dart';
import 'package:re_editor/re_editor.dart';
import 'package:re_highlight/languages/all.dart';
import 'package:re_highlight/styles/atom-one-dark.dart';
import 'package:re_highlight/styles/atom-one-light.dart';

import '../../../l10n/app_localizations.dart';

/// 扩展名 → re_highlight 语言名(高亮是阅读增强,查不到就普通渲染,
/// 绝不因高亮词表缺失拒绝展示)。
String? highlightLanguageOf(String fileName) {
  final dot = fileName.lastIndexOf('.');
  if (dot < 0) return null;
  switch (fileName.substring(dot + 1).toLowerCase()) {
    case 'json':
      return 'json';
    case 'yaml' || 'yml':
      return 'yaml';
    case 'xml':
      return 'xml';
    case 'md' || 'markdown':
      return 'markdown';
    case 'csv' || 'txt' || 'log' || 'ini' || 'conf' || 'cfg':
      return null; // 纯文本不高亮
    default:
      return null;
  }
}

class TextPreviewPane extends StatefulWidget {
  const TextPreviewPane({
    super.key,
    required this.fileName,
    required this.controller,
    required this.readOnly,
    required this.markdownRendered,
    this.truncated,
  });

  final String fileName;

  /// 屏持有的编辑器内容(阅读/编辑共用一个 controller,切换不丢内容)。
  final CodeLineEditingController controller;

  final bool readOnly;

  /// Markdown 渲染视图开关(仅 Markdown 文件消费;其他文件忽略)。
  final bool markdownRendered;

  /// 非空 = 只装载了抽样,横幅说明(本地化后的文本)。
  final String? truncated;
  @override
  State<TextPreviewPane> createState() => _TextPreviewPaneState();
}

class _TextPreviewPaneState extends State<TextPreviewPane> {
  CodeFindController? _find;

  static const _monoFont = 'monospace';

  CodeHighlightTheme? _highlightTheme() {
    final lang = highlightLanguageOf(widget.fileName);
    if (lang == null) return null;
    final mode = builtinAllLanguages[lang];
    if (mode == null) return null;
    final dark = Theme.of(context).brightness == Brightness.dark;
    return CodeHighlightTheme(
      languages: {lang: CodeHighlightThemeMode(mode: mode)},
      theme: dark ? atomOneDarkTheme : atomOneLightTheme,
    );
  }

  @override
  void dispose() {
    _find?.close();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    if (widget.markdownRendered) {
      return _MarkdownRenderedView(controller: widget.controller);
    }
    final find = _find;
    return Column(
      children: [
        if (widget.truncated != null)
          Material(
            color: Theme.of(context).colorScheme.surfaceContainerHighest,
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              child: Row(
                children: [
                  const Icon(Icons.info_outline, size: 16),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      widget.truncated!,
                      style: Theme.of(context).textTheme.bodySmall,
                    ),
                  ),
                ],
              ),
            ),
          ),
        Expanded(
          child: CodeEditor(
            controller: widget.controller,
            readOnly: widget.readOnly,
            wordWrap: true,
            style: CodeEditorStyle(
              fontSize: 13,
              fontFamily: _monoFont,
              codeTheme: _highlightTheme(),
            ),
            indicatorBuilder: (context, editingController, _, notifier) =>
                DefaultCodeLineNumber(
              controller: editingController,
              notifier: notifier,
            ),
            // 查找条只在显式开启时挂载:findController 缺席时仍给
            // findBuilder 会让 re_editor 自建默认控制器,查找条常显。
            findController: find,
            findBuilder: find == null
                ? null
                : (context, controller, readonly) =>
                    _NasloFindBar(controller: controller, readonly: readonly),
          ),
        ),
        if (!widget.readOnly)
          Padding(
            padding: const EdgeInsets.only(left: 12, right: 12, bottom: 6),
            child: Row(
              children: [
                TextButton.icon(
                  onPressed: () {
                    if (find == null) {
                      setState(() => _find = CodeFindController(widget.controller));
                    } else {
                      find.close();
                      setState(() => _find = null);
                    }
                  },
                  icon: const Icon(Icons.search, size: 18),
                  label: Text(l10n.previewFindAction),
                ),
              ],
            ),
          ),
      ],
    );
  }
}

/// Markdown 只读渲染视图。内容取编辑器当前文本的快照(切到渲染时重建)。
/// 外部图片一律不加载:MD 引用的远端资源不在本客户端的认证/安全边界内,
/// 渲染器不裸抓(占位块呈现,alt 文本保留);链接渲染为高亮文本,不接
/// url_launcher——不执行任何不可信跳转。
class _MarkdownRenderedView extends StatelessWidget {
  const _MarkdownRenderedView({required this.controller});

  final CodeLineEditingController controller;

  @override
  Widget build(BuildContext context) {
    final snapshot = controller.text;
    final dark = Theme.of(context).brightness == Brightness.dark;
    final config = (dark ? MarkdownConfig.darkConfig : MarkdownConfig.defaultConfig)
        .copy(configs: [
          ImgConfig(
            builder: (url, attributes) => _MarkdownImagePlaceholder(url: url),
          ),
        ]);
    return MarkdownWidget(data: snapshot, config: config);
  }
}

class _MarkdownImagePlaceholder extends StatelessWidget {
  const _MarkdownImagePlaceholder({required this.url});

  final String url;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 8),
      child: Row(
        children: [
          const Icon(Icons.image_not_supported_outlined, size: 18),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              url,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: Theme.of(context).textTheme.bodySmall,
            ),
          ),
          // 语义提示仅依赖既有文案:不新增"图片未加载"词条——占位本身
          // 就是诚实呈现(图标 + URL),无需伪造图片已断链的错误态。
          Text(l10n.previewMarkdownRendered,
              style: Theme.of(context).textTheme.labelSmall),
        ],
      ),
    );
  }
}

/// 本地化查找/替换条(re_editor 的默认物料是英文硬编码,与本仓 l10n
/// 纪律不符):查找输入 + 计数 + 前后导航 + 编辑态下的替换行。
class _NasloFindBar extends StatelessWidget implements PreferredSizeWidget {
  const _NasloFindBar({required this.controller, required this.readonly});

  final CodeFindController controller;
  final bool readonly;

  @override
  Size get preferredSize => const Size.fromHeight(48);

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    return Material(
      color: Theme.of(context).colorScheme.surfaceContainerHighest,
      child: ListenableBuilder(
        listenable: controller,
        builder: (context, _) {
          final matches = controller.allMatchSelections;
          final count = matches?.length ?? 0;
          final current = controller.currentMatchSelection;
          final index = count == 0 || current == null
              ? 0
              : matches!.indexOf(current) + 1;
          final isReplace =
              !readonly && (controller.value?.replaceMode ?? false);
          return Padding(
            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: TextField(
                        controller: controller.findInputController,
                        focusNode: controller.findInputFocusNode,
                        decoration: InputDecoration(
                          isDense: true,
                          hintText: l10n.previewFindHint,
                          border: const UnderlineInputBorder(),
                        ),
                      ),
                    ),
                    Text(l10n.previewFindMatchCount(index, count)),
                    IconButton(
                      tooltip: l10n.previewFindPrev,
                      icon: const Icon(Icons.keyboard_arrow_up, size: 20),
                      onPressed: controller.previousMatch,
                    ),
                    IconButton(
                      tooltip: l10n.previewFindNext,
                      icon: const Icon(Icons.keyboard_arrow_down, size: 20),
                      onPressed: controller.nextMatch,
                    ),
                    if (!readonly)
                      IconButton(
                        tooltip: l10n.previewReplaceHint,
                        icon: const Icon(Icons.find_replace, size: 20),
                        onPressed: controller.toggleMode,
                      ),
                    IconButton(
                      tooltip: l10n.previewFindClose,
                      icon: const Icon(Icons.close, size: 20),
                      onPressed: controller.close,
                    ),
                  ],
                ),
                if (isReplace)
                  Row(
                    children: [
                      Expanded(
                        child: TextField(
                          controller: controller.replaceInputController,
                          decoration: InputDecoration(
                            isDense: true,
                            hintText: l10n.previewReplaceHint,
                            border: const UnderlineInputBorder(),
                          ),
                        ),
                      ),
                      TextButton(
                        onPressed: controller.replaceAllMatches,
                        child: Text(l10n.previewFindReplaceAll),
                      ),
                    ],
                  ),
              ],
            ),
          );
        },
      ),
    );
  }
}
