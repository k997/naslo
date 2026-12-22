//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppDataDeleteRequest {
  /// Returns a new [AppDataDeleteRequest] instance.
  AppDataDeleteRequest({
    required this.confirmDataLoss,
  });

  /// 必须显式 true;false 是 428(§7 删除数据单独确认)
  bool confirmDataLoss;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppDataDeleteRequest &&
    other.confirmDataLoss == confirmDataLoss;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (confirmDataLoss.hashCode);

  @override
  String toString() => 'AppDataDeleteRequest[confirmDataLoss=$confirmDataLoss]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'confirmDataLoss'] = this.confirmDataLoss;
    return json;
  }

  /// Returns a new [AppDataDeleteRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppDataDeleteRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'confirmDataLoss'), 'Required key "AppDataDeleteRequest[confirmDataLoss]" is missing from JSON.');
        assert(json[r'confirmDataLoss'] != null, 'Required key "AppDataDeleteRequest[confirmDataLoss]" has a null value in JSON.');
        return true;
      }());

      return AppDataDeleteRequest(
        confirmDataLoss: mapValueOfType<bool>(json, r'confirmDataLoss')!,
      );
    }
    return null;
  }

  static List<AppDataDeleteRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppDataDeleteRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppDataDeleteRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppDataDeleteRequest> mapFromJson(dynamic json) {
    final map = <String, AppDataDeleteRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppDataDeleteRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppDataDeleteRequest-objects as value to a dart map
  static Map<String, List<AppDataDeleteRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppDataDeleteRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppDataDeleteRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'confirmDataLoss',
  };
}
