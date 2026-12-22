/*
 * The native photo-library binding's wire contract (naslo-vkff) over a
 * mocked `dev.naslo/photos` channel - the seam stays the only vocabulary:
 *
 *  - access states map one-for-one (granted/limited/denied/prompt);
 *    `prompt` is answered by requestAccess, and a MISSING channel is
 *    `unbound` (the honest absence, zero platform calls afterwards);
 *  - albums/assets/materialize/release pass the seam's shapes through
 *    (opaque ids, display anchors, offset/limit paging);
 *  - the native refusal vocabulary maps onto the seam's stable codes:
 *    ACCESS_DENIED -> 'denied', ASSET_MISSING -> 'asset-missing',
 *    anything else -> 'unreadable' (the runner's local-fact copy stays
 *    honest);
 *  - the "every album" selector is the shared channel-contract value.
 */
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/photos/native_photo_source.dart';
import 'package:naslo_mobile/src/photos/photo_source.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const channel = MethodChannel('test/naslo/photos');
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  tearDown(() => messenger.setMockMethodCallHandler(channel, null));

  /// Installs [handler] and returns the source under test plus the calls
  /// the handler observed.
  ({NativePhotoSource source, List<MethodCall> calls}) bind(
    Future<Object?> Function(MethodCall call) handler,
  ) {
    final calls = <MethodCall>[];
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call);
      return handler(call);
    });
    return (source: NativePhotoSource(channel: channel), calls: calls);
  }

  test('access maps one-for-one; prompt is answered by requestAccess',
      () async {
    var state = 'prompt';
    final bound = bind((call) async {
      if (call.method == 'access') return {'state': state};
      if (call.method == 'requestAccess') {
        state = 'limited';
        return {'state': state};
      }
      return null;
    });

    // The first observation reads without prompting; the system still
    // asks (prompt), so ensureAccess requests.
    expect(await bound.source.ensureAccess(), PhotoAccessState.limited);
    expect(bound.calls.map((c) => c.method), ['access', 'requestAccess']);

    // A later ensureAccess re-reads the (now observed) state; no dialog
    // is re-shown for a decided state.
    expect(await bound.source.ensureAccess(), PhotoAccessState.limited);
    expect(bound.calls.map((c) => c.method).last, 'access');
    expect(bound.source.access, PhotoAccessState.limited);
  });

  test('denied is a first-class observed state (never folded into unbound)',
      () async {
    final bound = bind((call) async =>
        call.method == 'access' ? {'state': 'denied'} : null);
    expect(await bound.source.ensureAccess(), PhotoAccessState.denied);
    // A decided state never prompts.
    expect(bound.calls.map((c) => c.method), ['access']);
  });

  test('a missing channel is unbound: typed refusals, zero platform calls',
      () async {
    // No handler installed: every channel call answers
    // MissingPluginException.
    final source = NativePhotoSource(channel: channel);
    expect(await source.ensureAccess(), PhotoAccessState.unbound);
    expect(source.access, PhotoAccessState.unbound);
    expect(() => source.albums(), throwsA(isA<PhotoSourceException>()));
    expect(() => source.assets(allPhotosAlbumId), throwsA(isA<PhotoSourceException>()));
    await source.release('/tmp/x'); // best effort, never throws
  });

  test('albums and assets pass the seam shapes through, with paging',
      () async {
    final bound = bind((call) async {
      switch (call.method) {
        case 'access':
          return {'state': 'granted'};
        case 'albums':
          return [
            {'id': 'bucket-1', 'name': '相机', 'assetCount': 2},
          ];
        case 'assets':
          return [
            {
              'id': '42',
              'fileName': 'IMG_0001.jpg',
              'byteSize': 2048,
              'modifiedAtMs': 1700000000000,
            },
          ];
      }
      return null;
    });
    final source = bound.source;
    expect(await source.ensureAccess(), PhotoAccessState.granted);

    final albums = await source.albums();
    expect(albums.single.id, 'bucket-1');
    expect(albums.single.name, '相机');
    expect(albums.single.assetCount, 2);

    final assets = await source.assets(
      allPhotosAlbumId,
      offset: 100,
      limit: 50,
    );
    expect(assets.single.id, '42');
    expect(assets.single.fileName, 'IMG_0001.jpg');
    expect(assets.single.byteSize, 2048);
    expect(assets.single.modifiedAtMs, 1700000000000);
    final assetsCall = bound.calls.lastWhere((c) => c.method == 'assets');
    expect(assetsCall.arguments, {
      'albumId': allPhotosAlbumId,
      'offset': 100,
      'limit': 50,
    });
  });

  test('an omitted size reports 0 (the platform did not expose it)',
      () async {
    final bound = bind((call) async {
      switch (call.method) {
        case 'access':
          return {'state': 'granted'};
        case 'assets':
          return [
            {'id': '7', 'fileName': 'IMG_7.HEIC', 'modifiedAtMs': 1},
          ];
      }
      return null;
    });
    final assets = await bound.source.assets(allPhotosAlbumId);
    expect(assets.single.byteSize, 0);
  });

  test('materialize returns the scratch path; release drops it', () async {
    final bound = bind((call) async {
      switch (call.method) {
        case 'access':
          return {'state': 'granted'};
        case 'materialize':
          return {'path': '/scratch/42-IMG_0001.jpg'};
      }
      return null;
    });
    final asset = const PhotoAsset(
      id: '42',
      fileName: 'IMG_0001.jpg',
      byteSize: 2048,
      modifiedAtMs: 1700000000000,
    );
    final path = await bound.source.materialize(asset, '/scratch');
    expect(path, '/scratch/42-IMG_0001.jpg');
    final materializeCall =
        bound.calls.lastWhere((c) => c.method == 'materialize');
    expect(materializeCall.arguments, {
      'assetId': '42',
      'scratchDir': '/scratch',
    });
    await bound.source.release(path);
    expect(bound.calls.last.method, 'release');
    expect(bound.calls.last.arguments, {'path': path});
  });

  test('the native refusal vocabulary maps onto the seam codes', () async {
    final bound = bind((call) async {
      switch (call.method) {
        case 'access':
          return {'state': 'denied'};
        case 'assets':
          throw PlatformException(
              code: 'ACCESS_DENIED', message: 'library access not granted');
        case 'albums':
          throw PlatformException(
              code: 'ASSET_MISSING', message: 'the library lost the asset');
      }
      return null;
    });
    await bound.source.ensureAccess();
    await expectLater(
      bound.source.assets(allPhotosAlbumId),
      throwsA(isA<PhotoSourceException>()
          .having((e) => e.code, 'code', 'denied')),
    );
    await expectLater(
      bound.source.albums(),
      throwsA(isA<PhotoSourceException>()
          .having((e) => e.code, 'code', 'asset-missing')),
    );
  });

  test('an unexpected platform refusal is an unreadable local fact',
      () async {
    final bound = bind((call) async {
      switch (call.method) {
        case 'access':
          return {'state': 'granted'};
        case 'materialize':
          throw PlatformException(
              code: 'PHOTO_BAD_ARGS', message: 'assetId required');
      }
      return null;
    });
    await bound.source.ensureAccess();
    await expectLater(
      bound.source.materialize(
        const PhotoAsset(
          id: '1',
          fileName: 'a.jpg',
          byteSize: 1,
          modifiedAtMs: 1,
        ),
        '/scratch',
      ),
      throwsA(isA<PhotoSourceException>()
          .having((e) => e.code, 'code', 'unreadable')),
    );
  });
}
