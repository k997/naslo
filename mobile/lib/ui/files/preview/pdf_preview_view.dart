/*
 * PDF 预览面板(naslo-sykx):本地渲染副本(版本寻址缓存,见
 * preview_content.loadPdfCopy)交给 pdfx 分页渲染。
 *
 * 纪律:页面按需渲染(pdfx 内部按视口渲染页纹理,不整本转图);页码
 * 与总页数就地呈现;跳页走输入对话框。渲染副本只是展示面缓存——
 * 不入下载目录、不冒充离线保留。
 */
import 'package:flutter/material.dart';
import 'package:pdfx/pdfx.dart';

import '../../../l10n/app_localizations.dart';

class PdfPreviewPane extends StatefulWidget {
  const PdfPreviewPane({super.key, required this.localPath});

  /// The version-addressed local copy (loadPdfCopy output).
  final String localPath;

  @override
  State<PdfPreviewPane> createState() => _PdfPreviewPaneState();
}

class _PdfPreviewPaneState extends State<PdfPreviewPane> {
  PdfController? _controller;
  String? _failure;

  @override
  void initState() {
    super.initState();
    _open();
  }

  Future<void> _open() async {
    setState(() {
      _failure = null;
      _controller = null;
    });
    try {
      final controller = PdfController(
        document: PdfDocument.openFile(widget.localPath),
      );
      if (mounted) setState(() => _controller = controller);
    } on Object {
      if (mounted) setState(() => _failure = AppLocalizations.of(context)!.previewPdfFailed);
    }
  }

  @override
  void dispose() {
    _controller?.dispose();
    super.dispose();
  }

  Future<void> _jumpToPage(BuildContext context) async {
    final controller = _controller;
    if (controller == null) return;
    final l10n = AppLocalizations.of(context)!;
    final total = controller.pagesCount ?? 0;
    final input = TextEditingController(text: '${controller.page}');
    final page = await showDialog<int>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(l10n.previewPdfJumpTo),
        content: TextField(
          controller: input,
          autofocus: true,
          keyboardType: TextInputType.number,
          onSubmitted: (value) =>
              Navigator.of(context).pop(int.tryParse(value.trim())),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(),
            child: Text(l10n.cancel),
          ),
          TextButton(
            onPressed: () =>
                Navigator.of(context).pop(int.tryParse(input.text.trim())),
            child: Text(l10n.confirm),
          ),
        ],
      ),
    );
    if (page == null || page < 1 || page > total) return;
    controller.jumpToPage(page);
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    final controller = _controller;
    if (controller == null) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(_failure ?? l10n.previewPdfFailed),
            const SizedBox(height: 8),
            TextButton(onPressed: _open, child: Text(l10n.retryAction)),
          ],
        ),
      );
    }
    return Column(
      children: [
        Expanded(
          child: PdfView(
            controller: controller,
            onDocumentError: (error) {
              if (mounted) setState(() => _failure = l10n.previewPdfFailed);
            },
            builders: PdfViewBuilders<DefaultBuilderOptions>(
              options: const DefaultBuilderOptions(),
              documentLoaderBuilder: (_) =>
                  const Center(child: CircularProgressIndicator()),
              pageLoaderBuilder: (_) =>
                  const Center(child: CircularProgressIndicator()),
            ),
          ),
        ),
        SafeArea(
          top: false,
          child: Padding(
            padding: const EdgeInsets.only(bottom: 4),
            child: InkWell(
              onTap: () => _jumpToPage(context),
              child: Padding(
                padding:
                    const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
                child: PdfPageNumber(
                  controller: controller,
                  builder: (context, _, page, total) => Text(
                    l10n.previewPdfPageLabel(page, total ?? 0),
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ),
              ),
            ),
          ),
        ),
      ],
    );
  }
}
