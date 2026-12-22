/*
 * Media library browse state (Phase 4, naslo-3wkv; contentd /api/media).
 *
 * Two shapes, one contract: the home aggregation (MediaHomeView) and one
 * browse page (MediaItemsPage - a library root, folder children, a
 * series' seasons, a season's episodes; the loader closure decides which
 * face fills the page). Typed states only: refusal verbatim, transport
 * failure its own state, empty honest.
 *
 * Poster/backdrop bytes ride the same bounded cache discipline as the
 * photo renders: keyed by the server-named URL, capped count, eviction
 * arbitrary (a cache, never a fact source).
 */
import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';

enum MediaBrowsePhase { loading, ready, empty, refused, unreachable }

/// Bounded in-memory cache for media image bytes (posters/backdrops).
class MediaImageCache {
  final Map<String, Uint8List> _bytes = {};
  static const int _maxEntries = 256;

  Uint8List? get(String url) => _bytes[url];

  void put(String url, Uint8List bytes) {
    if (_bytes.length >= _maxEntries) {
      _bytes.remove(_bytes.keys.first);
    }
    _bytes[url] = bytes;
  }
}

/// The /api/media/home aggregation.
class MediaHomeStore extends ChangeNotifier {
  MediaHomeStore({required this.client});

  final NasdClient client;

  MediaBrowsePhase phase = MediaBrowsePhase.loading;
  ApiError? error;
  gen.MediaHomeView? home;

  final MediaImageCache images = MediaImageCache();

  Future<void> refresh() async {
    phase = MediaBrowsePhase.loading;
    notifyListeners();
    final gen.MediaHomeView res;
    try {
      res = await client.mediaHome();
    } on ApiError catch (e) {
      error = e;
      phase = MediaBrowsePhase.refused;
      notifyListeners();
      return;
    } on Exception {
      phase = MediaBrowsePhase.unreachable;
      notifyListeners();
      return;
    }
    home = res;
    final hasContent = res.libraries.isNotEmpty ||
        res.resume.isNotEmpty ||
        res.latest.isNotEmpty;
    phase = hasContent
        ? MediaBrowsePhase.ready
        : MediaBrowsePhase.empty;
    notifyListeners();
  }

  /// Fetches (or reuses) one poster's bytes; null when the server named
  /// no poster. Wire failures surface through the returned future - the
  /// cell renders its placeholder, the screen stays up.
  Future<Uint8List?> imageBytes(String? posterUrl) async {
    if (posterUrl == null || posterUrl.isEmpty) return null;
    final cached = images.get(posterUrl);
    if (cached != null) return cached;
    final bytes = await client.mediaImageBytes(posterUrl);
    images.put(posterUrl, bytes);
    return bytes;
  }
}

/// One browse page of media items (the loader names the face).
class MediaItemsStore extends ChangeNotifier {
  MediaItemsStore({required this.client, required this.loader});

  final NasdClient client;

  final Future<gen.MediaItemsPage> Function() loader;

  MediaBrowsePhase phase = MediaBrowsePhase.loading;
  ApiError? error;
  List<gen.MediaItemView> items = const [];
  int total = 0;

  final MediaImageCache images = MediaImageCache();

  Future<void> refresh() async {
    phase = MediaBrowsePhase.loading;
    notifyListeners();
    final gen.MediaItemsPage res;
    try {
      res = await loader();
    } on ApiError catch (e) {
      error = e;
      phase = MediaBrowsePhase.refused;
      notifyListeners();
      return;
    } on Exception {
      phase = MediaBrowsePhase.unreachable;
      notifyListeners();
      return;
    }
    items = res.items;
    total = res.total;
    phase = items.isEmpty ? MediaBrowsePhase.empty : MediaBrowsePhase.ready;
    notifyListeners();
  }

  Future<Uint8List?> imageBytes(String? posterUrl) async {
    if (posterUrl == null || posterUrl.isEmpty) return null;
    final cached = images.get(posterUrl);
    if (cached != null) return cached;
    final bytes = await client.mediaImageBytes(posterUrl);
    images.put(posterUrl, bytes);
    return bytes;
  }
}
