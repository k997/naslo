//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficialDeleteDataRequest {
  /// Returns a new [OfficialDeleteDataRequest] instance.
  OfficialDeleteDataRequest({
    required this.confirmDataLoss,
  });

  /// 显式数据损失确认;false/缺席由域层 typed 拒绝
  bool confirmDataLoss;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficialDeleteDataRequest &&
    other.confirmDataLoss == confirmDataLoss;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (confirmDataLoss.hashCode);

  @override
  String toString() => 'OfficialDeleteDataRequest[confirmDataLoss=$confirmDataLoss]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'confirmDataLoss'] = this.confirmDataLoss;
    return json;
  }

  /// Returns a new [OfficialDeleteDataRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficialDeleteDataRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'confirmDataLoss'), 'Required key "OfficialDeleteDataRequest[confirmDataLoss]" is missing from JSON.');
        assert(json[r'confirmDataLoss'] != null, 'Required key "OfficialDeleteDataRequest[confirmDataLoss]" has a null value in JSON.');
        return true;
      }());

      return OfficialDeleteDataRequest(
        confirmDataLoss: mapValueOfType<bool>(json, r'confirmDataLoss')!,
      );
    }
    return null;
  }

  static List<OfficialDeleteDataRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficialDeleteDataRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficialDeleteDataRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficialDeleteDataRequest> mapFromJson(dynamic json) {
    final map = <String, OfficialDeleteDataRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficialDeleteDataRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficialDeleteDataRequest-objects as value to a dart map
  static Map<String, List<OfficialDeleteDataRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficialDeleteDataRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficialDeleteDataRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'confirmDataLoss',
  };
}
