/*
 * Transfers sheet (naslo-0t4.5.4): the visibility surface for running
 * uploads/downloads ("下载状态可见"). Every record's progress is a
 * server-confirmed fact (frontier / streamed bytes); failures render the
 * typed refusal VERBATIM; UNCERTAIN is its own state, never success.
 */
import 'package:flutter/material.dart';

import '../../l10n/app_localizations.dart';
import 'files_deps.dart' show FilesDependencies;
import '../theme.dart';
import 'transfers_screen.dart';

void showTransfersSheet(BuildContext context, FilesDependencies deps) {
  showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    builder: (_) => Padding(
      padding: EdgeInsets.only(
        left: NasloSpacing.lg,
        right: NasloSpacing.lg,
        top: NasloSpacing.lg,
        bottom: MediaQuery.of(context).viewInsets.bottom + NasloSpacing.xl,
      ),
      child: TransfersSheet(deps: deps),
    ),
  );
}

class TransfersSheet extends StatelessWidget {
  const TransfersSheet({super.key, required this.deps});

  final FilesDependencies deps;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    return ListenableBuilder(
      listenable: deps.hub,
      builder: (context, _) {
        // 记录列表与全屏传输页(transfers_screen)共用同一组件,不复制。
        return SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(
                l10n.transfersTitle,
                style: Theme.of(context).textTheme.titleMedium,
              ),
              const SizedBox(height: NasloSpacing.sm),
              TransfersListView(records: deps.hub.records),
            ],
          ),
        );
      },
    );
  }
}
