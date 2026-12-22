/*
 * In-memory transfer board (naslo-0t4.5.4): the UI-visible state of
 * running uploads/downloads for the active NAS session.
 *
 * Scope discipline: records live in MEMORY, scoped to one session (the
 * hub is created when a NAS opens and dies with it). There is no
 * fabricated cross-restart queue - the persistent queue is T5's photo
 * backup scope. Progress facts come from the engine callbacks, which
 * themselves only repeat server-confirmed facts (frontier / streamed
 * bytes); a failed transfer carries the typed refusal VERBATIM.
 */
import 'package:flutter/foundation.dart';

enum TransferKind { download, upload }

enum TransferState { active, committed, uncertain, failed, paused }

class TransferRecord {
  TransferRecord({
    required this.id,
    required this.kind,
    required this.name,
    required this.total,
    required this.sent,
    required this.state,
    this.detail,
  });

  final String id;
  final TransferKind kind;
  final String name;

  /// Declared total (stat size / local file length); patched when the
  /// first authoritative total arrives.
  int total;

  /// Server-confirmed bytes (upload frontier / streamed download bytes).
  int sent;
  TransferState state;

  /// Verbatim refusal code/message (failed), the uncertain evidence
  /// (uncertain), or the published path (committed).
  String? detail;
}

class TransferHub extends ChangeNotifier {
  final List<TransferRecord> _records = [];
  var _counter = 0;

  List<TransferRecord> get records => List.unmodifiable(_records);

  int get activeCount =>
      _records.where((r) => r.state == TransferState.active).length;

  String start({
    required TransferKind kind,
    required String name,
    required int total,
  }) {
    _counter += 1;
    final id = 't$_counter';
    _records.add(
      TransferRecord(
        id: id,
        kind: kind,
        name: name,
        total: total,
        sent: 0,
        state: TransferState.active,
      ),
    );
    notifyListeners();
    return id;
  }

  void patch(
    String id, {
    int? sent,
    int? total,
    TransferState? state,
    String? detail,
  }) {
    for (final r in _records.where((r) => r.id == id)) {
      r.sent = sent ?? r.sent;
      r.total = total ?? r.total;
      r.state = state ?? r.state;
      r.detail = detail ?? r.detail;
    }
    notifyListeners();
  }
}
