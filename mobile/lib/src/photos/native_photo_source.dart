/*
 * The production photo-library binding (naslo-vkff): the platform channel
 * `dev.naslo/photos` over the real OS photo stacks - PhotoKit (iOS) /
 * MediaStore (Android), implemented natively (see
 * android/.../PhotoLibraryChannel.kt, ios/Runner/PhotoLibraryBridge.swift).
 *
 * The seam contract (photo_source.dart) stays the ONLY vocabulary: albums,
 * assets (opaque platform ids + display anchors), and materialization to
 * a scratch file. This class is wire adaptation and NOTHING else:
 *
 *  - access states are reported, never assumed: the native side answers
 *    granted/limited/denied/prompt, and a MISSING channel (a graph
 *    without the platform binding) is `unbound` - the honest absence,
 *    exactly like the unbound seam;
 *  - typed refusals carry the seam's stable codes ('denied' for a
 *    permission refusal, 'asset-missing' for an asset the library can no
 *    longer resolve) so the runner's local-fact copy stays honest;
 *  - materialization copies the ORIGINAL bytes into the per-instance
 *    scratch directory (PHAssetResourceManager on iOS, ContentResolver
 *    streams on Android). The library resource is never treated as a
 *    permanently readable file path: every upload materializes fresh.
 */
import 'package:flutter/services.dart'
    show MethodChannel, MissingPluginException, PlatformException;

import 'photo_source.dart';

const _photoChannel = MethodChannel('dev.naslo/photos');

/// The native access vocabulary (mapped to [PhotoAccessState] here; the
/// native side never speaks the seam's enum names directly).
const _nativeGranted = 'granted';
const _nativeLimited = 'limited';
const _nativeDenied = 'denied';
const _nativePrompt = 'prompt';

class NativePhotoSource implements PhotoSource {
  NativePhotoSource({MethodChannel? channel})
      : _channel = channel ?? _photoChannel;

  final MethodChannel _channel;
  PhotoAccessState? _access;

  /// True once a channel call proved the platform binding is absent
  /// (every later call then refuses typed with zero platform traffic).
  bool _unbound = false;

  @override
  PhotoAccessState? get access => _access;

  @override
  Future<PhotoAccessState> ensureAccess() async {
    if (_unbound) return PhotoAccessState.unbound;
    final observed = await _observe(prompt: false);
    if (observed != null) return observed;
    if (observed == null && !_unbound) {
      // Never observed / the system still asks: the prompt IS the
      // observation request (idempotent on the native side).
      return (await _observe(prompt: true)) ?? PhotoAccessState.denied;
    }
    return PhotoAccessState.unbound;
  }

  /// Reads (and optionally prompts for) library access. null = the
  /// native side reported `prompt` (not yet requested) and prompting was
  /// not asked for; [PhotoAccessState.unbound] = no platform binding.
  Future<PhotoAccessState?> _observe({required bool prompt}) async {
    try {
      final result = await _channel.invokeMapMethod<String, Object>(
          prompt ? 'requestAccess' : 'access');
      final raw = result?['state'] as String?;
      final state = switch (raw) {
        _nativeGranted => PhotoAccessState.granted,
        _nativeLimited => PhotoAccessState.limited,
        _nativeDenied => PhotoAccessState.denied,
        _nativePrompt => null,
        _ => null,
      };
      _access = state;
      return state;
    } on MissingPluginException {
      _unbound = true;
      _access = PhotoAccessState.unbound;
      return PhotoAccessState.unbound;
    } on PlatformException catch (e) {
      throw PhotoSourceException(
        e.message ?? 'photo source: platform refusal',
        code: e.code == 'DENIED' ? 'denied' : 'unreadable',
      );
    }
  }

  @override
  Future<List<PhotoAlbum>> albums() async {
    final rows = await _callRawList('albums');
    return [
      for (final row in rows)
        PhotoAlbum(
          id: row['id'] as String,
          name: row['name'] as String,
          assetCount: (row['assetCount'] as num?)?.toInt() ?? 0,
        ),
    ];
  }

  @override
  Future<List<PhotoAsset>> assets(
    String albumId, {
    int? offset,
    int? limit,
  }) async {
    final rows = await _callRawList('assets', <String, Object?>{
      'albumId': albumId,
      'offset': ?offset,
      'limit': ?limit,
    });
    return [
      for (final row in rows)
        PhotoAsset(
          id: row['id'] as String,
          fileName: row['fileName'] as String? ?? '',
          byteSize: (row['byteSize'] as num?)?.toInt() ?? 0,
          modifiedAtMs: (row['modifiedAtMs'] as num?)?.toInt() ?? 0,
        ),
    ];
  }

  @override
  Future<String> materialize(PhotoAsset asset, String scratchDir) async {
    final result = await _callMap('materialize', <String, Object?>{
      'assetId': asset.id,
      'scratchDir': scratchDir,
    });
    final path = result['path'] as String?;
    if (path == null || path.isEmpty) {
      throw PhotoSourceException(
          'photo source: materialization produced no readable file');
    }
    return path;
  }

  @override
  Future<void> release(String localPath) async {
    if (_unbound) return;
    try {
      await _channel.invokeMethod<void>('release', <String, Object?>{
        'path': localPath,
      });
    } on MissingPluginException {
      _unbound = true;
    } on PlatformException {
      // Scratch is OS-purgeable anyway; a release failure is not a fact
      // the queue needs (best effort, like the seam documents).
    }
  }

  Future<List<Map<String, Object?>>> _callRawList(
    String method, [
    Map<String, Object?>? args,
  ]) async {
    if (_unbound) throw _unboundRefusal();
    try {
      final result = await _channel.invokeListMethod<Object?>(method, args);
      if (result == null) return const [];
      return [
        for (final row in result)
          if (row is Map) Map<String, Object?>.from(row),
      ];
    } on MissingPluginException {
      _unbound = true;
      throw _unboundRefusal();
    } on PlatformException catch (e) {
      throw _typed(e);
    }
  }

  Future<Map<String, Object?>> _callMap(
    String method,
    Map<String, Object?> args,
  ) async {
    if (_unbound) throw _unboundRefusal();
    try {
      final result =
          await _channel.invokeMapMethod<String, Object?>(method, args);
      if (result == null) throw _unboundRefusal();
      return result;
    } on MissingPluginException {
      _unbound = true;
      throw _unboundRefusal();
    } on PlatformException catch (e) {
      throw _typed(e);
    }
  }

  PhotoSourceException _unboundRefusal() => PhotoSourceException(
      'photo source: no platform album binding in this build');

  /// Maps the native PlatformException vocabulary onto the seam's stable
  /// codes: ACCESS_DENIED is a permission fact ('denied'), ASSET_MISSING
  /// is the library losing the resource ('asset-missing'), everything
  /// else is an unreadable local fact.
  PhotoSourceException _typed(PlatformException e) {
    final code = switch (e.code) {
      'ACCESS_DENIED' => 'denied',
      'ASSET_MISSING' => 'asset-missing',
      _ => 'unreadable',
    };
    return PhotoSourceException(
      e.message ?? 'photo source: platform refusal',
      code: code,
    );
  }
}
