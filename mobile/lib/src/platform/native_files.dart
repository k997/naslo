import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import '../files/file_actions.dart';
import '../files/incoming_files.dart';

/// Native producers materialize files before delivery; authentication and
/// destination confirmation remain in the existing Files upload flow.
class NativeFiles with WidgetsBindingObserver implements FileActions {
  NativeFiles(this.incoming, {required MethodChannel channel})
    : _channel = channel;

  final IncomingFiles incoming;
  final MethodChannel _channel;
  bool _draining = false;
  final Set<String> _deliveredHandoffs = {};

  Future<void> start() async {
    WidgetsBinding.instance.addObserver(this);
    _channel.setMethodCallHandler((call) async {
      if (call.method == 'incomingChanged') await drain();
    });
    await drain();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) drain();
  }

  Future<void> drain() async {
    if (_draining) return;
    _draining = true;
    try {
      final files = await _channel.invokeListMethod<Object?>('drain');
      final acknowledgements = <String>[];
      for (final item in files ?? []) {
        final file = decode(item);
        if (item is Map && item['handoffId'] is String) {
          final id = item['handoffId'] as String;
          if (_deliveredHandoffs.add(id)) {
            incoming.deliver(file);
          }
          acknowledgements.add(id);
        } else {
          incoming.deliver(file);
        }
      }
      if (acknowledgements.isNotEmpty) {
        await _channel.invokeMethod<void>('ack', acknowledgements);
        _deliveredHandoffs.removeAll(acknowledgements);
      }
    } on PlatformException catch (error) {
      incoming.reportFailure('${error.code}: ${error.message ?? ''}');
    } on MissingPluginException {
      incoming.reportFailure('FILES_PLATFORM_UNAVAILABLE');
    } on FormatException {
      incoming.reportFailure('FILES_INVALID_LOCAL_FILE');
    } finally {
      _draining = false;
    }
  }

  static IncomingFile decode(Object? value) {
    if (value is! Map) throw const FormatException();
    final path = value['path'];
    final name = value['displayName'];
    if (path is! String ||
        !path.startsWith('/') ||
        name is! String ||
        name.isEmpty) {
      throw const FormatException();
    }
    return IncomingFile(path: path, displayName: name);
  }

  Future<IncomingFile?> _select(String method) async {
    final value = await _channel.invokeMethod<Object?>(method);
    return value == null ? null : decode(value);
  }

  @override
  Future<IncomingFile?> pick() => _select('pick');
  @override
  Future<IncomingFile?> capture() => _select('capture');
  @override
  Future<void> present(String path, {required bool share}) =>
      _channel.invokeMethod<void>(share ? 'share' : 'open', {'path': path});
}
