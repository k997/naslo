//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SupportStatusResponse {
  /// Returns a new [SupportStatusResponse] instance.
  SupportStatusResponse({
    required this.id,
    required this.status,
    required this.level,
    required this.expiresAt,
  });

  String id;

  String status;

  String level;

  String expiresAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SupportStatusResponse &&
    other.id == id &&
    other.status == status &&
    other.level == level &&
    other.expiresAt == expiresAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (status.hashCode) +
    (level.hashCode) +
    (expiresAt.hashCode);

  @override
  String toString() => 'SupportStatusResponse[id=$id, status=$status, level=$level, expiresAt=$expiresAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'status'] = this.status;
      json[r'level'] = this.level;
      json[r'expiresAt'] = this.expiresAt;
    return json;
  }

  /// Returns a new [SupportStatusResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SupportStatusResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "SupportStatusResponse[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "SupportStatusResponse[id]" has a null value in JSON.');
        assert(json.containsKey(r'status'), 'Required key "SupportStatusResponse[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "SupportStatusResponse[status]" has a null value in JSON.');
        assert(json.containsKey(r'level'), 'Required key "SupportStatusResponse[level]" is missing from JSON.');
        assert(json[r'level'] != null, 'Required key "SupportStatusResponse[level]" has a null value in JSON.');
        assert(json.containsKey(r'expiresAt'), 'Required key "SupportStatusResponse[expiresAt]" is missing from JSON.');
        assert(json[r'expiresAt'] != null, 'Required key "SupportStatusResponse[expiresAt]" has a null value in JSON.');
        return true;
      }());

      return SupportStatusResponse(
        id: mapValueOfType<String>(json, r'id')!,
        status: mapValueOfType<String>(json, r'status')!,
        level: mapValueOfType<String>(json, r'level')!,
        expiresAt: mapValueOfType<String>(json, r'expiresAt')!,
      );
    }
    return null;
  }

  static List<SupportStatusResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SupportStatusResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SupportStatusResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SupportStatusResponse> mapFromJson(dynamic json) {
    final map = <String, SupportStatusResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SupportStatusResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SupportStatusResponse-objects as value to a dart map
  static Map<String, List<SupportStatusResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SupportStatusResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SupportStatusResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'status',
    'level',
    'expiresAt',
  };
}
