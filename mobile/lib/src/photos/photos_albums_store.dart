/*
 * Server album browse state (naslo-zq7a): the albums face plus one
 * album's assets.
 *
 * The Core has NO album-assets route: an album's assets are listed
 * through the timeline face with the albumId filter (buckets first, then
 * each bucket's refs) - that is the server's real contract, so the
 * client walks it exactly that way and never invents a second listing
 * path. Typed states only: a refusal renders the server's answer
 * verbatim, an unreachable server is its own state, an empty album is
 * the honest empty.
 */
import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';

enum PhotosAlbumsPhase { loading, ready, empty, refused, unreachable }

class PhotosAlbumsStore extends ChangeNotifier {
  PhotosAlbumsStore({required this.client});

  final NasdClient client;

  PhotosAlbumsPhase phase = PhotosAlbumsPhase.loading;
  ApiError? error;

  /// The album list (server order verbatim).
  List<gen.PhotosAlbumView> albums = const [];

  /// The OPENED album and its asset refs (accumulated across its
  /// buckets, newest-first by the server's own order).
  gen.PhotosAlbumView? openAlbum;
  List<gen.PhotosAssetRef> assets = const [];
  bool loadingAlbum = false;

  /// The album load's typed refusal / transport failure - rendered on the
  /// grid area, never folded into "empty".
  ApiError? albumError;
  bool albumUnreachable = false;

  Future<void> refresh() async {
    phase = PhotosAlbumsPhase.loading;
    notifyListeners();
    final List<gen.PhotosAlbumView> list;
    try {
      list = await client.photosAlbums();
    } on ApiError catch (e) {
      error = e;
      phase = PhotosAlbumsPhase.refused;
      notifyListeners();
      return;
    } on Exception {
      phase = PhotosAlbumsPhase.unreachable;
      notifyListeners();
      return;
    }
    albums = list;
    phase = albums.isEmpty ? PhotosAlbumsPhase.empty : PhotosAlbumsPhase.ready;
    notifyListeners();
  }

  /// Opens one album: its bucket keys (albumId-filtered), then each
  /// bucket's refs (same filter). The album's own facts stay rendered
  /// while its assets load; a failure renders on the grid area.
  Future<void> open(gen.PhotosAlbumView album) async {
    openAlbum = album;
    loadingAlbum = true;
    albumError = null;
    albumUnreachable = false;
    assets = const [];
    notifyListeners();
    try {
      final buckets = await client.photosTimelineBuckets(albumId: album.id);
      final refs = <gen.PhotosAssetRef>[];
      for (final bucket in buckets.buckets) {
        final page = await client.photosTimelineBucket(
          bucket.timeBucket,
          albumId: album.id,
        );
        refs.addAll(page.assets);
      }
      assets = refs;
      loadingAlbum = false;
      notifyListeners();
    } on ApiError catch (e) {
      albumError = e;
      loadingAlbum = false;
      notifyListeners();
    } on Exception {
      albumUnreachable = true;
      loadingAlbum = false;
      notifyListeners();
    }
  }

  /// Drops the opened album (back to the album list).
  void closeAlbum() {
    openAlbum = null;
    assets = const [];
    notifyListeners();
  }
}
