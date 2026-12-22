//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingBindingCreatedResponse {
  /// Returns a new [SharingBindingCreatedResponse] instance.
  SharingBindingCreatedResponse({
    required this.binding,
    this.warnings = const [],
  });

  SharingBindingView binding;

  List<SharingConflictWarning> warnings;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingBindingCreatedResponse &&
    other.binding == binding &&
    _deepEquality.equals(other.warnings, warnings);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (binding.hashCode) +
    (warnings.hashCode);

  @override
  String toString() => 'SharingBindingCreatedResponse[binding=$binding, warnings=$warnings]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'binding'] = this.binding;
      json[r'warnings'] = this.warnings;
    return json;
  }

  /// Returns a new [SharingBindingCreatedResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingBindingCreatedResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'binding'), 'Required key "SharingBindingCreatedResponse[binding]" is missing from JSON.');
        assert(json[r'binding'] != null, 'Required key "SharingBindingCreatedResponse[binding]" has a null value in JSON.');
        assert(json.containsKey(r'warnings'), 'Required key "SharingBindingCreatedResponse[warnings]" is missing from JSON.');
        assert(json[r'warnings'] != null, 'Required key "SharingBindingCreatedResponse[warnings]" has a null value in JSON.');
        return true;
      }());

      return SharingBindingCreatedResponse(
        binding: SharingBindingView.fromJson(json[r'binding'])!,
        warnings: SharingConflictWarning.listFromJson(json[r'warnings']),
      );
    }
    return null;
  }

  static List<SharingBindingCreatedResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingBindingCreatedResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingBindingCreatedResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingBindingCreatedResponse> mapFromJson(dynamic json) {
    final map = <String, SharingBindingCreatedResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingBindingCreatedResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingBindingCreatedResponse-objects as value to a dart map
  static Map<String, List<SharingBindingCreatedResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingBindingCreatedResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingBindingCreatedResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'binding',
    'warnings',
  };
}
