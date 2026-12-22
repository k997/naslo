//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SupportExportResponse {
  /// Returns a new [SupportExportResponse] instance.
  SupportExportResponse({
    required this.id,
    required this.status,
    required this.level,
    required this.token,
    required this.expiresAt,
  });

  String id;

  String status;

  String level;

  /// 一次性下载 token(64 hex)
  String token;

  String expiresAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SupportExportResponse &&
    other.id == id &&
    other.status == status &&
    other.level == level &&
    other.token == token &&
    other.expiresAt == expiresAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (status.hashCode) +
    (level.hashCode) +
    (token.hashCode) +
    (expiresAt.hashCode);

  @override
  String toString() => 'SupportExportResponse[id=$id, status=$status, level=$level, token=$token, expiresAt=$expiresAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'status'] = this.status;
      json[r'level'] = this.level;
      json[r'token'] = this.token;
      json[r'expiresAt'] = this.expiresAt;
    return json;
  }

  /// Returns a new [SupportExportResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SupportExportResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "SupportExportResponse[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "SupportExportResponse[id]" has a null value in JSON.');
        assert(json.containsKey(r'status'), 'Required key "SupportExportResponse[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "SupportExportResponse[status]" has a null value in JSON.');
        assert(json.containsKey(r'level'), 'Required key "SupportExportResponse[level]" is missing from JSON.');
        assert(json[r'level'] != null, 'Required key "SupportExportResponse[level]" has a null value in JSON.');
        assert(json.containsKey(r'token'), 'Required key "SupportExportResponse[token]" is missing from JSON.');
        assert(json[r'token'] != null, 'Required key "SupportExportResponse[token]" has a null value in JSON.');
        assert(json.containsKey(r'expiresAt'), 'Required key "SupportExportResponse[expiresAt]" is missing from JSON.');
        assert(json[r'expiresAt'] != null, 'Required key "SupportExportResponse[expiresAt]" has a null value in JSON.');
        return true;
      }());

      return SupportExportResponse(
        id: mapValueOfType<String>(json, r'id')!,
        status: mapValueOfType<String>(json, r'status')!,
        level: mapValueOfType<String>(json, r'level')!,
        token: mapValueOfType<String>(json, r'token')!,
        expiresAt: mapValueOfType<String>(json, r'expiresAt')!,
      );
    }
    return null;
  }

  static List<SupportExportResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SupportExportResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SupportExportResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SupportExportResponse> mapFromJson(dynamic json) {
    final map = <String, SupportExportResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SupportExportResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SupportExportResponse-objects as value to a dart map
  static Map<String, List<SupportExportResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SupportExportResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SupportExportResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'status',
    'level',
    'token',
    'expiresAt',
  };
}
