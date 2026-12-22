/*
 * Native photo-library selection seam (naslo-0t4.5.6, T5; production
 * binding naslo-vkff).
 *
 * The queue feature speaks ASSETS here, never MediaStore/PhotoKit details:
 * an album list, an asset list (opaque platform id + display name + size +
 * mtime anchor), and a "make me a readable local file" materializer. The
 * production binding (native_photo_source.dart, channel dev.naslo/photos)
 * is real on both platforms: PhotoKit on iOS, MediaStore on Android.
 * Everything downstream of this seam (queue persistence, resume anchors,
 * typed presentation) is loopback-tested, so the device leg is wiring
 * only, never protocol work.
 *
 * ACCESS IS REPORTED, NEVER ASSUMED (acceptance: 权限如实呈现):
 *   granted   - full library access observed;
 *   limited   - the user granted a SUBSET (iOS 14+ limited photos /
 *               Android 14+ "select photos"): only the granted assets are
 *               addressable - the state is first-class, never folded into
 *               granted or denied;
 *   denied    - refused by the user or the system: the UI renders honest
 *               guidance (system settings), no picker is faked;
 *   unbound   - THIS BUILD has no platform binding (a graph without the
 *               channel): every listing/materializing call refuses typed,
 *               with zero platform calls - the T7 DeviceTokenSource
 *               precedent (an honest absence is not a fake denial).
 */
import 'dart:io' show File;

enum PhotoAccessState { granted, limited, denied, unbound }

/// The synthetic "every album" selector id: a binding answers it with the
/// unfiltered library listing (every addressable asset). Part of the seam
/// contract - the native implementations answer it (Android MediaStore
/// without a bucket filter, PhotoKit fetchAssets(with: nil)).
const allPhotosAlbumId = '__all__';

/// One album as the platform reported it (opaque id, display name, size).
class PhotoAlbum {
  const PhotoAlbum({required this.id, required this.name, required this.assetCount});

  final String id;
  final String name;
  final int assetCount;
}

/// One library asset. [id] is the platform identity (PhotoKit
/// localIdentifier / MediaStore id) and the queue's dedup key;
/// [fileName]/[modifiedAtMs] are the identity anchors a queue row
/// persists (display metadata, NOT credentials - the queue hygiene pin
/// re-uses the T7 PushContentPolicy vocabulary to prove that).
/// [byteSize] is display metadata: the binding reports it when the
/// platform exposes it (Android MediaStore SIZE) and 0 when it does not
/// (iOS exposes no public original-file size at listing time) - it is
/// never a correctness anchor: the resume leg re-proves the DIGEST over
/// the materialized bytes, which is the real identity fact.
class PhotoAsset {
  const PhotoAsset({
    required this.id,
    required this.fileName,
    required this.byteSize,
    required this.modifiedAtMs,
  });

  final String id;
  final String fileName;
  final int byteSize;
  final int modifiedAtMs;
}

/// Typed local refusal of a seam operation (unbound binding, denied
/// access, or an asset the library can no longer resolve).
class PhotoSourceException implements Exception {
  PhotoSourceException(this.message, {this.code = 'unbound'});

  /// Stable local vocabulary: 'unbound' | 'denied' | 'asset-missing'.
  final String code;
  final String message;

  @override
  String toString() => 'PhotoSourceException($code): $message';
}

abstract class PhotoSource {
  /// The last OBSERVED access state (no side effects). null = never
  /// observed; the UI calls [ensureAccess] to observe it.
  PhotoAccessState? get access;

  /// Requests/observes library access. Idempotent; never throws for a
  /// refusal - the refusal IS the observed state (denied).
  Future<PhotoAccessState> ensureAccess();

  Future<List<PhotoAlbum>> albums();

  /// One page of an album's assets, newest first. [offset]/[limit] page
  /// the listing (a library of tens of thousands must never load whole);
  /// both null = the binding's full list (the fake's convenience).
  Future<List<PhotoAsset>> assets(
    String albumId, {
    int? offset,
    int? limit,
  });

  /// Materializes a readable local file for the asset (a direct original
  /// path or a copy into [scratchDir] - the binding's choice) and returns
  /// its absolute path. The upload engine reads THIS file. The path is
  /// scratch-grade: valid for the running upload, never a retention fact.
  Future<String> materialize(PhotoAsset asset, String scratchDir);

  /// Drops a materialized copy (best effort - scratch is OS-purgeable
  /// anyway); a no-op for a direct original path.
  Future<void> release(String localPath);
}

/// The shipped composition's binding: no platform channel is integrated
/// yet, so access is unbound and every library operation refuses typed
/// with ZERO platform calls. The photo backup screen renders this state
/// honestly (README 真机腿: photo_manager/PhotoKit binding).
class UnboundPhotoSource implements PhotoSource {
  @override
  PhotoAccessState? get access => PhotoAccessState.unbound;

  @override
  Future<PhotoAccessState> ensureAccess() async => PhotoAccessState.unbound;

  @override
  Future<List<PhotoAlbum>> albums() async =>
      throw PhotoSourceException(
          'photo source: no platform album binding in this build');

  @override
  Future<List<PhotoAsset>> assets(
    String albumId, {
    int? offset,
    int? limit,
  }) async =>
      throw PhotoSourceException(
          'photo source: no platform album binding in this build');

  @override
  Future<String> materialize(PhotoAsset asset, String scratchDir) async =>
      throw PhotoSourceException(
          'photo source: no platform album binding in this build');

  @override
  Future<void> release(String localPath) async {}
}

/// Test/host fake: in-memory albums/assets backed by REAL temp files so
/// the whole loopback chain (materialize -> engine -> wire) runs.
class FakePhotoSource implements PhotoSource {
  final Map<String, List<PhotoAsset>> _albums = {};
  final Map<String, String> _albumNames = {};
  final Map<String, String> _assetFiles = {};
  PhotoAccessState? _access;
  final Set<String> _materialized = {};

  @override
  PhotoAccessState? get access => _access;

  void setAccess(PhotoAccessState state) => _access = state;

  void addAlbum(String id, String name) {
    _albums[id] = [];
    _albumNames[id] = name;
  }

  /// Registers an asset backed by a real file (its bytes become the
  /// materialized copy's content).
  void addAsset(String albumId, PhotoAsset asset, String localPath) {
    _albums[albumId]!.add(asset);
    _assetFiles[asset.id] = localPath;
  }

  /// The backing file path of a registered asset (tests mutate it to pin
  /// the asset-drifted resume refusal).
  String sourceOf(String assetId) => _assetFiles[assetId]!;

  @override
  Future<PhotoAccessState> ensureAccess() async {
    _access ??= PhotoAccessState.granted;
    return _access!;
  }

  @override
  Future<List<PhotoAlbum>> albums() async {
    _requireAccess();
    return [
      for (final id in _albums.keys)
        PhotoAlbum(
            id: id, name: _albumNames[id]!, assetCount: _albums[id]!.length),
    ];
  }

  @override
  Future<List<PhotoAsset>> assets(
    String albumId, {
    int? offset,
    int? limit,
  }) async {
    _requireAccess();
    final List<PhotoAsset> list;
    if (albumId == allPhotosAlbumId) {
      // The seam's synthetic "every album" selector, exactly like the
      // native bindings answer it.
      list = [for (final album in _albums.values) ...album];
    } else {
      final album = _albums[albumId];
      if (album == null) {
        throw PhotoSourceException(
            'photo source: no such album',
            code: 'asset-missing');
      }
      list = album;
    }
    final from = offset ?? 0;
    if (limit == null) return List.of(list.skip(from));
    return List.of(list.skip(from).take(limit));
  }

  @override
  Future<String> materialize(PhotoAsset asset, String scratchDir) async {
    _requireAccess();
    final src = _assetFiles[asset.id];
    if (src == null) {
      throw PhotoSourceException(
          'photo source: asset no longer resolvable', code: 'asset-missing');
    }
    final file = File(src);
    if (!await file.exists()) {
      throw PhotoSourceException(
          'photo source: asset file gone from the device',
          code: 'asset-missing');
    }
    final dest = File('$scratchDir/${asset.id}-${asset.fileName}');
    await dest.parent.create(recursive: true);
    await file.copy(dest.path);
    _materialized.add(dest.path);
    return dest.path;
  }

  @override
  Future<void> release(String localPath) async {
    if (!_materialized.remove(localPath)) return;
    final f = File(localPath);
    if (await f.exists()) await f.delete();
  }

  void _requireAccess() {
    final state = _access;
    if (state == null) {
      throw PhotoSourceException('photo source: access never observed',
          code: 'denied');
    }
    if (state == PhotoAccessState.denied) {
      throw PhotoSourceException('photo source: access denied', code: 'denied');
    }
    if (state == PhotoAccessState.unbound) {
      throw PhotoSourceException(
          'photo source: no platform album binding in this build');
    }
  }
}
