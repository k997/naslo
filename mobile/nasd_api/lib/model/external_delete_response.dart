//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalDeleteResponse {
  /// Returns a new [ExternalDeleteResponse] instance.
  ExternalDeleteResponse({
    required this.uid,
    required this.removed,
  });

  String uid;

  bool removed;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalDeleteResponse &&
    other.uid == uid &&
    other.removed == removed;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (removed.hashCode);

  @override
  String toString() => 'ExternalDeleteResponse[uid=$uid, removed=$removed]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'removed'] = this.removed;
    return json;
  }

  /// Returns a new [ExternalDeleteResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalDeleteResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "ExternalDeleteResponse[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "ExternalDeleteResponse[uid]" has a null value in JSON.');
        assert(json.containsKey(r'removed'), 'Required key "ExternalDeleteResponse[removed]" is missing from JSON.');
        assert(json[r'removed'] != null, 'Required key "ExternalDeleteResponse[removed]" has a null value in JSON.');
        return true;
      }());

      return ExternalDeleteResponse(
        uid: mapValueOfType<String>(json, r'uid')!,
        removed: mapValueOfType<bool>(json, r'removed')!,
      );
    }
    return null;
  }

  static List<ExternalDeleteResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalDeleteResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalDeleteResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalDeleteResponse> mapFromJson(dynamic json) {
    final map = <String, ExternalDeleteResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalDeleteResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalDeleteResponse-objects as value to a dart map
  static Map<String, List<ExternalDeleteResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalDeleteResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalDeleteResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'removed',
  };
}
