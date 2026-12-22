/*
 * The root picker (naslo-i6yt): the multi-root presentation of the
 * selection policy. Shown ONLY when the session's enumeration answers
 * several addressable roots - a single root is selected directly, so
 * the common assembly (one Storage) never sees this sheet.
 *
 * Presentation: server answer order preserved (the client never re-sorts
 * server answers), each row the root's NAME (the product word the server
 * projects), with the parent Storage's name as the subtitle when the
 * nestedUnder edge points at a root in the visible set (the server only
 * annotates visible parents - the visible tree draws visible edges only,
 * internal/api/files_roots.go).
 */
import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';

/// Presents the roots by name and returns the chosen root; null = the
/// user dismissed the sheet (the caller refuses entry - no default).
Future<gen.FilesRoot?> showFilesRootPicker(
  BuildContext context,
  List<gen.FilesRoot> roots,
) {
  return showModalBottomSheet<gen.FilesRoot>(
    context: context,
    builder: (_) => _RootPickerSheet(roots: roots),
  );
}

class _RootPickerSheet extends StatelessWidget {
  const _RootPickerSheet({required this.roots});

  final List<gen.FilesRoot> roots;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    final byId = {for (final r in roots) r.id: r};
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.only(bottom: 16),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.all(16),
              child: Text(l10n.filesChooseRoot,
                  style: Theme.of(context).textTheme.titleMedium),
            ),
            for (final root in roots)
              ListTile(
                leading: const Icon(Icons.storage_outlined),
                title: Text(root.name),
                subtitle: byId.containsKey(root.nestedUnder)
                    ? Text(byId[root.nestedUnder]!.name)
                    : null,
                onTap: () => Navigator.pop(context, root),
              ),
          ],
        ),
      ),
    );
  }
}
