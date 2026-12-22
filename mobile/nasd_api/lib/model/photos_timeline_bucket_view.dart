//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosTimelineBucketView {
  /// Returns a new [PhotosTimelineBucketView] instance.
  PhotosTimelineBucketView({
    required this.timeBucket,
    required this.count,
    this.assets = const [],
  });

  String timeBucket;

  int count;

  List<PhotosAssetRef> assets;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosTimelineBucketView &&
    other.timeBucket == timeBucket &&
    other.count == count &&
    _deepEquality.equals(other.assets, assets);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (timeBucket.hashCode) +
    (count.hashCode) +
    (assets.hashCode);

  @override
  String toString() => 'PhotosTimelineBucketView[timeBucket=$timeBucket, count=$count, assets=$assets]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'timeBucket'] = this.timeBucket;
      json[r'count'] = this.count;
      json[r'assets'] = this.assets;
    return json;
  }

  /// Returns a new [PhotosTimelineBucketView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosTimelineBucketView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'timeBucket'), 'Required key "PhotosTimelineBucketView[timeBucket]" is missing from JSON.');
        assert(json[r'timeBucket'] != null, 'Required key "PhotosTimelineBucketView[timeBucket]" has a null value in JSON.');
        assert(json.containsKey(r'count'), 'Required key "PhotosTimelineBucketView[count]" is missing from JSON.');
        assert(json[r'count'] != null, 'Required key "PhotosTimelineBucketView[count]" has a null value in JSON.');
        return true;
      }());

      return PhotosTimelineBucketView(
        timeBucket: mapValueOfType<String>(json, r'timeBucket')!,
        count: mapValueOfType<int>(json, r'count')!,
        assets: PhotosAssetRef.listFromJson(json[r'assets']),
      );
    }
    return null;
  }

  static List<PhotosTimelineBucketView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosTimelineBucketView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosTimelineBucketView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosTimelineBucketView> mapFromJson(dynamic json) {
    final map = <String, PhotosTimelineBucketView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosTimelineBucketView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosTimelineBucketView-objects as value to a dart map
  static Map<String, List<PhotosTimelineBucketView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosTimelineBucketView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosTimelineBucketView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'timeBucket',
    'count',
  };
}
