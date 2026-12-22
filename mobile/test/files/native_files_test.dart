import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/files/incoming_files.dart';
import 'package:naslo_mobile/src/platform/native_files.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const channel = MethodChannel('test/naslo/files');
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  tearDown(() => messenger.setMockMethodCallHandler(channel, null));

  test('picker cancellation does not deliver or fabricate an upload', () async {
    final incoming = IncomingFiles();
    messenger.setMockMethodCallHandler(channel, (_) async => null);
    final bridge = NativeFiles(incoming, channel: channel);
    expect(await bridge.pick(), isNull);
    expect(await bridge.capture(), isNull);
    expect(incoming.pending, isEmpty);
  });

  test('content URIs and missing names never enter the local-file seam', () {
    for (final value in [
      {'path': 'content://files/1', 'displayName': 'photo.jpg'},
      {'path': '/tmp/1', 'displayName': ''},
      {'path': '/tmp/1'},
    ]) {
      expect(() => NativeFiles.decode(value), throwsFormatException);
    }
  });

  test(
    'failed handoff acknowledgement preserves delivery without duplicate sheets',
    () async {
      final incoming = IncomingFiles();
      var failed = true;
      var acknowledgements = 0;
      messenger.setMockMethodCallHandler(channel, (call) async {
        if (call.method == 'drain') {
          return [
            {
              'path': '/local/import',
              'displayName': 'image.jpg',
              'handoffId': 'opaque-id',
            },
          ];
        }
        expect(call.method, 'ack');
        expect(call.arguments, ['opaque-id']);
        acknowledgements++;
        if (failed) throw PlatformException(code: 'FILES_ACK_FAILED');
        return null;
      });
      final bridge = NativeFiles(incoming, channel: channel);
      await bridge.drain();
      expect(incoming.pending, hasLength(1));
      expect(incoming.failure, contains('FILES_ACK_FAILED'));
      failed = false;
      await bridge.drain();
      expect(incoming.pending, hasLength(1));
      expect(acknowledgements, 2);
    },
  );

  test(
    'platform import refusal is visible and never delivers a fake path',
    () async {
      final incoming = IncomingFiles();
      messenger.setMockMethodCallHandler(channel, (_) async {
        throw PlatformException(
          code: 'FILES_IMPORT_FAILED',
          message: 'permission denied',
        );
      });
      await NativeFiles(incoming, channel: channel).drain();
      expect(incoming.pending, isEmpty);
      expect(incoming.failure, 'FILES_IMPORT_FAILED: permission denied');
    },
  );
}
