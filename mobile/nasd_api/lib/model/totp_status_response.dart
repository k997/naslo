//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class TotpStatusResponse {
  /// Returns a new [TotpStatusResponse] instance.
  TotpStatusResponse({
    required this.active,
  });

  /// 当前主体是否持有 ACTIVE TOTP 因子
  bool active;

  @override
  bool operator ==(Object other) => identical(this, other) || other is TotpStatusResponse &&
    other.active == active;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (active.hashCode);

  @override
  String toString() => 'TotpStatusResponse[active=$active]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'active'] = this.active;
    return json;
  }

  /// Returns a new [TotpStatusResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static TotpStatusResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'active'), 'Required key "TotpStatusResponse[active]" is missing from JSON.');
        assert(json[r'active'] != null, 'Required key "TotpStatusResponse[active]" has a null value in JSON.');
        return true;
      }());

      return TotpStatusResponse(
        active: mapValueOfType<bool>(json, r'active')!,
      );
    }
    return null;
  }

  static List<TotpStatusResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TotpStatusResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TotpStatusResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, TotpStatusResponse> mapFromJson(dynamic json) {
    final map = <String, TotpStatusResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = TotpStatusResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of TotpStatusResponse-objects as value to a dart map
  static Map<String, List<TotpStatusResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<TotpStatusResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = TotpStatusResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'active',
  };
}
