/*
 * Server photo-library browse state (Phase 4, naslo-3wkv).
 *
 * The NAS-side photo face (contentd /api/photos, Immich-backed) is the
 * READ twin of the device backup queue: timeline buckets -> one bucket's
 * asset refs -> asset detail. Typed states only - a refusal renders the
 * server's answer verbatim, an unreachable server is its own state, and
 * an empty library is the honest empty (no fabricated grid).
 *
 * Thumbnails/previews ride a small bounded in-memory byte cache keyed by
 * the exact render URL: grid rebuilds re-render every visible cell, and
 * re-fetching identical bytes per rebuild is waste, not honesty. The cap
 * bounds memory; eviction is arbitrary (a cache, not a fact source).
 */
import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';

enum PhotosLibraryPhase { loading, ready, empty, refused, unreachable }

class PhotosLibraryStore extends ChangeNotifier {
  PhotosLibraryStore({required this.client});

  final NasdClient client;

  PhotosLibraryPhase phase = PhotosLibraryPhase.loading;
  ApiError? error;

  /// The bucket overview (server order verbatim).
  List<gen.PhotosTimelineBucketView> buckets = const [];

  /// The SELECTED bucket's key (timeBucket string) and its asset refs.
  String? selectedBucket;
  List<gen.PhotosAssetRef> assets = const [];
  bool loadingBucket = false;

  /// A bucket load's typed refusal / transport failure - rendered on the
  /// grid area, never folded into "empty" and never wiping the overview.
  ApiError? bucketError;
  bool bucketUnreachable = false;

  final Map<String, Uint8List> _renderCache = {};
  static const int _maxCachedRenders = 256;

  /// The cached bytes for an exact render URL (null = not cached).
  Uint8List? cachedRender(String url) => _renderCache[url];

  void cacheRender(String url, Uint8List bytes) {
    if (_renderCache.length >= _maxCachedRenders) {
      _renderCache.remove(_renderCache.keys.first);
    }
    _renderCache[url] = bytes;
  }

  Future<void> refresh() async {
    phase = PhotosLibraryPhase.loading;
    notifyListeners();
    final gen.PhotosTimelineBuckets200Response res;
    try {
      res = await client.photosTimelineBuckets();
    } on ApiError catch (e) {
      error = e;
      phase = PhotosLibraryPhase.refused;
      notifyListeners();
      return;
    } on Exception {
      phase = PhotosLibraryPhase.unreachable;
      notifyListeners();
      return;
    }
    buckets = res.buckets;
    if (buckets.isEmpty) {
      phase = PhotosLibraryPhase.empty;
      selectedBucket = null;
      assets = const [];
      notifyListeners();
      return;
    }
    final first = buckets.first.timeBucket;
    phase = PhotosLibraryPhase.ready;
    notifyListeners();
    await select(first);
  }

  /// Loads one bucket's asset refs. The bucket list itself stays put: a
  /// bucket-load failure renders on the grid area, it never wipes the
  /// overview (the facts the server DID answer stay answered).
  Future<void> select(String timeBucket) async {
    loadingBucket = true;
    bucketError = null;
    bucketUnreachable = false;
    notifyListeners();
    final gen.PhotosTimelineBucketView res;
    try {
      res = await client.photosTimelineBucket(timeBucket);
    } on ApiError catch (e) {
      bucketError = e;
      loadingBucket = false;
      notifyListeners();
      return;
    } on Exception {
      bucketUnreachable = true;
      loadingBucket = false;
      notifyListeners();
      return;
    }
    selectedBucket = res.timeBucket;
    assets = res.assets;
    loadingBucket = false;
    notifyListeners();
  }
}
