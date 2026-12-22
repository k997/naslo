/*
 * Incoming-file seam (naslo-0t4.5.4): the client-side landing point for
 * system share targets (Share-to-NAS) and camera capture into a shared
 * folder. Both producers converge on one fact - a local file path plus a
 * display name enters the upload flow with the user-chosen destination.
 *
 * The PRODUCTION bindings (Android ACTION_SEND receiver with EXTRA_STREAM,
 * camera capture, iOS Share Extension / UIActivityViewController bridge)
 * are wired (naslo-x9bz): NativeFiles drains the platform channel into
 * [deliver]. Real-device verification of those bindings remains open -
 * the ticket's device legs. Everything downstream of the seam
 * (destination pick -> five-step upload -> typed surfacing) is real and
 * loopback-tested, so the device leg is wiring only, never protocol work.
 *
 * The queue is deliberately tiny: pending files are consumed by the Files
 * screen (each delivered file opens the upload sheet once). Nothing is
 * persisted - an undelivered share dies with the process, honestly
 * (persistent share queueing is not a T4 product fact).
 */
import 'package:flutter/foundation.dart';
import 'file_actions.dart';

class IncomingFile {
  const IncomingFile({required this.path, required this.displayName});

  /// Absolute local path (content:// URIs are resolved by the platform
  /// binding BEFORE delivery - the seam only speaks real file paths).
  final String path;
  final String displayName;
}

class IncomingFiles extends ChangeNotifier {
  FileActions? actions;
  String? failure;

  void reportFailure(String message) {
    failure = message;
    notifyListeners();
  }

  final List<IncomingFile> _pending = [];

  List<IncomingFile> get pending => List.unmodifiable(_pending);

  /// Production bindings call this (main-isolate, after the file is on
  /// local storage).
  void deliver(IncomingFile file) {
    _pending.add(file);
    notifyListeners();
  }

  IncomingFile take() {
    final f = _pending.removeAt(0);
    notifyListeners();
    return f;
  }
}
