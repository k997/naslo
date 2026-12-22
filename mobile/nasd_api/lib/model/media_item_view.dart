//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaItemView {
  /// Returns a new [MediaItemView] instance.
  MediaItemView({
    required this.id,
    required this.name,
    required this.type,
    this.mediaType,
    this.parentId,
    this.year,
    this.runtimeTicks,
    this.container,
    required this.isFolder,
    required this.played,
    required this.isFavorite,
    this.playbackPositionTicks,
    this.playedPercentage,
    this.posterUrl,
    this.backdropUrls = const [],
    this.streams = const [],
    this.mediaSources = const [],
    this.seriesId,
    this.seriesName,
    this.indexNumber,
    this.childCount,
    this.unplayedItemCount,
  });

  String id;

  String name;

  String type;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? mediaType;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? parentId;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? year;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? runtimeTicks;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? container;

  bool isFolder;

  bool played;

  bool isFavorite;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? playbackPositionTicks;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  double? playedPercentage;

  /// 经 Naslo media resource ticket 的海报 URL;URL query 中的 tag 是 Jellyfin ImageTags 缓存键
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? posterUrl;

  /// 仅详情面携带;每个 URL 对应 Jellyfin Backdrop imageIndex 并经 media resource ticket 访问
  List<String> backdropUrls;

  /// 仅条目详情面携带;列表省略
  List<MediaStreamView> streams;

  /// 多版本条目的版本清单;仅条目详情面携带,列表省略
  List<MediaSourceView> mediaSources;

  /// 所属剧的上游 id(集条目;连播下一集的查询键)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? seriesId;

  /// 所属剧名(集条目;NextUp 行的剧名标签)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? seriesName;

  /// 集序号(集条目)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? indexNumber;

  /// 子条目数(季的集数
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? childCount;

  /// 未看条目数(季
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? unplayedItemCount;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaItemView &&
    other.id == id &&
    other.name == name &&
    other.type == type &&
    other.mediaType == mediaType &&
    other.parentId == parentId &&
    other.year == year &&
    other.runtimeTicks == runtimeTicks &&
    other.container == container &&
    other.isFolder == isFolder &&
    other.played == played &&
    other.isFavorite == isFavorite &&
    other.playbackPositionTicks == playbackPositionTicks &&
    other.playedPercentage == playedPercentage &&
    other.posterUrl == posterUrl &&
    _deepEquality.equals(other.backdropUrls, backdropUrls) &&
    _deepEquality.equals(other.streams, streams) &&
    _deepEquality.equals(other.mediaSources, mediaSources) &&
    other.seriesId == seriesId &&
    other.seriesName == seriesName &&
    other.indexNumber == indexNumber &&
    other.childCount == childCount &&
    other.unplayedItemCount == unplayedItemCount;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (name.hashCode) +
    (type.hashCode) +
    (mediaType == null ? 0 : mediaType!.hashCode) +
    (parentId == null ? 0 : parentId!.hashCode) +
    (year == null ? 0 : year!.hashCode) +
    (runtimeTicks == null ? 0 : runtimeTicks!.hashCode) +
    (container == null ? 0 : container!.hashCode) +
    (isFolder.hashCode) +
    (played.hashCode) +
    (isFavorite.hashCode) +
    (playbackPositionTicks == null ? 0 : playbackPositionTicks!.hashCode) +
    (playedPercentage == null ? 0 : playedPercentage!.hashCode) +
    (posterUrl == null ? 0 : posterUrl!.hashCode) +
    (backdropUrls.hashCode) +
    (streams.hashCode) +
    (mediaSources.hashCode) +
    (seriesId == null ? 0 : seriesId!.hashCode) +
    (seriesName == null ? 0 : seriesName!.hashCode) +
    (indexNumber == null ? 0 : indexNumber!.hashCode) +
    (childCount == null ? 0 : childCount!.hashCode) +
    (unplayedItemCount == null ? 0 : unplayedItemCount!.hashCode);

  @override
  String toString() => 'MediaItemView[id=$id, name=$name, type=$type, mediaType=$mediaType, parentId=$parentId, year=$year, runtimeTicks=$runtimeTicks, container=$container, isFolder=$isFolder, played=$played, isFavorite=$isFavorite, playbackPositionTicks=$playbackPositionTicks, playedPercentage=$playedPercentage, posterUrl=$posterUrl, backdropUrls=$backdropUrls, streams=$streams, mediaSources=$mediaSources, seriesId=$seriesId, seriesName=$seriesName, indexNumber=$indexNumber, childCount=$childCount, unplayedItemCount=$unplayedItemCount]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'name'] = this.name;
      json[r'type'] = this.type;
    if (this.mediaType != null) {
      json[r'mediaType'] = this.mediaType;
    } else {
      json[r'mediaType'] = null;
    }
    if (this.parentId != null) {
      json[r'parentId'] = this.parentId;
    } else {
      json[r'parentId'] = null;
    }
    if (this.year != null) {
      json[r'year'] = this.year;
    } else {
      json[r'year'] = null;
    }
    if (this.runtimeTicks != null) {
      json[r'runtimeTicks'] = this.runtimeTicks;
    } else {
      json[r'runtimeTicks'] = null;
    }
    if (this.container != null) {
      json[r'container'] = this.container;
    } else {
      json[r'container'] = null;
    }
      json[r'isFolder'] = this.isFolder;
      json[r'played'] = this.played;
      json[r'isFavorite'] = this.isFavorite;
    if (this.playbackPositionTicks != null) {
      json[r'playbackPositionTicks'] = this.playbackPositionTicks;
    } else {
      json[r'playbackPositionTicks'] = null;
    }
    if (this.playedPercentage != null) {
      json[r'playedPercentage'] = this.playedPercentage;
    } else {
      json[r'playedPercentage'] = null;
    }
    if (this.posterUrl != null) {
      json[r'posterUrl'] = this.posterUrl;
    } else {
      json[r'posterUrl'] = null;
    }
      json[r'backdropUrls'] = this.backdropUrls;
      json[r'streams'] = this.streams;
      json[r'mediaSources'] = this.mediaSources;
    if (this.seriesId != null) {
      json[r'seriesId'] = this.seriesId;
    } else {
      json[r'seriesId'] = null;
    }
    if (this.seriesName != null) {
      json[r'seriesName'] = this.seriesName;
    } else {
      json[r'seriesName'] = null;
    }
    if (this.indexNumber != null) {
      json[r'indexNumber'] = this.indexNumber;
    } else {
      json[r'indexNumber'] = null;
    }
    if (this.childCount != null) {
      json[r'childCount'] = this.childCount;
    } else {
      json[r'childCount'] = null;
    }
    if (this.unplayedItemCount != null) {
      json[r'unplayedItemCount'] = this.unplayedItemCount;
    } else {
      json[r'unplayedItemCount'] = null;
    }
    return json;
  }

  /// Returns a new [MediaItemView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaItemView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "MediaItemView[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "MediaItemView[id]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "MediaItemView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "MediaItemView[name]" has a null value in JSON.');
        assert(json.containsKey(r'type'), 'Required key "MediaItemView[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "MediaItemView[type]" has a null value in JSON.');
        assert(json.containsKey(r'isFolder'), 'Required key "MediaItemView[isFolder]" is missing from JSON.');
        assert(json[r'isFolder'] != null, 'Required key "MediaItemView[isFolder]" has a null value in JSON.');
        assert(json.containsKey(r'played'), 'Required key "MediaItemView[played]" is missing from JSON.');
        assert(json[r'played'] != null, 'Required key "MediaItemView[played]" has a null value in JSON.');
        assert(json.containsKey(r'isFavorite'), 'Required key "MediaItemView[isFavorite]" is missing from JSON.');
        assert(json[r'isFavorite'] != null, 'Required key "MediaItemView[isFavorite]" has a null value in JSON.');
        return true;
      }());

      return MediaItemView(
        id: mapValueOfType<String>(json, r'id')!,
        name: mapValueOfType<String>(json, r'name')!,
        type: mapValueOfType<String>(json, r'type')!,
        mediaType: mapValueOfType<String>(json, r'mediaType'),
        parentId: mapValueOfType<String>(json, r'parentId'),
        year: mapValueOfType<int>(json, r'year'),
        runtimeTicks: mapValueOfType<int>(json, r'runtimeTicks'),
        container: mapValueOfType<String>(json, r'container'),
        isFolder: mapValueOfType<bool>(json, r'isFolder')!,
        played: mapValueOfType<bool>(json, r'played')!,
        isFavorite: mapValueOfType<bool>(json, r'isFavorite')!,
        playbackPositionTicks: mapValueOfType<int>(json, r'playbackPositionTicks'),
        playedPercentage: mapValueOfType<double>(json, r'playedPercentage'),
        posterUrl: mapValueOfType<String>(json, r'posterUrl'),
        backdropUrls: json[r'backdropUrls'] is Iterable
            ? (json[r'backdropUrls'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        streams: MediaStreamView.listFromJson(json[r'streams']),
        mediaSources: MediaSourceView.listFromJson(json[r'mediaSources']),
        seriesId: mapValueOfType<String>(json, r'seriesId'),
        seriesName: mapValueOfType<String>(json, r'seriesName'),
        indexNumber: mapValueOfType<int>(json, r'indexNumber'),
        childCount: mapValueOfType<int>(json, r'childCount'),
        unplayedItemCount: mapValueOfType<int>(json, r'unplayedItemCount'),
      );
    }
    return null;
  }

  static List<MediaItemView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaItemView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaItemView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaItemView> mapFromJson(dynamic json) {
    final map = <String, MediaItemView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaItemView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaItemView-objects as value to a dart map
  static Map<String, List<MediaItemView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaItemView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaItemView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'name',
    'type',
    'isFolder',
    'played',
    'isFavorite',
  };
}
