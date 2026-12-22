//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaHomeView {
  /// Returns a new [MediaHomeView] instance.
  MediaHomeView({
    this.libraries = const [],
    this.resume = const [],
    this.latest = const [],
  });

  List<MediaItemView> libraries;

  List<MediaItemView> resume;

  List<MediaItemView> latest;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaHomeView &&
    _deepEquality.equals(other.libraries, libraries) &&
    _deepEquality.equals(other.resume, resume) &&
    _deepEquality.equals(other.latest, latest);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (libraries.hashCode) +
    (resume.hashCode) +
    (latest.hashCode);

  @override
  String toString() => 'MediaHomeView[libraries=$libraries, resume=$resume, latest=$latest]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'libraries'] = this.libraries;
      json[r'resume'] = this.resume;
      json[r'latest'] = this.latest;
    return json;
  }

  /// Returns a new [MediaHomeView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaHomeView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'libraries'), 'Required key "MediaHomeView[libraries]" is missing from JSON.');
        assert(json[r'libraries'] != null, 'Required key "MediaHomeView[libraries]" has a null value in JSON.');
        assert(json.containsKey(r'resume'), 'Required key "MediaHomeView[resume]" is missing from JSON.');
        assert(json[r'resume'] != null, 'Required key "MediaHomeView[resume]" has a null value in JSON.');
        assert(json.containsKey(r'latest'), 'Required key "MediaHomeView[latest]" is missing from JSON.');
        assert(json[r'latest'] != null, 'Required key "MediaHomeView[latest]" has a null value in JSON.');
        return true;
      }());

      return MediaHomeView(
        libraries: MediaItemView.listFromJson(json[r'libraries']),
        resume: MediaItemView.listFromJson(json[r'resume']),
        latest: MediaItemView.listFromJson(json[r'latest']),
      );
    }
    return null;
  }

  static List<MediaHomeView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaHomeView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaHomeView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaHomeView> mapFromJson(dynamic json) {
    final map = <String, MediaHomeView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaHomeView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaHomeView-objects as value to a dart map
  static Map<String, List<MediaHomeView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaHomeView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaHomeView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'libraries',
    'resume',
    'latest',
  };
}
