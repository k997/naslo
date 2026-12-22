//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CapabilityView {
  /// Returns a new [CapabilityView] instance.
  CapabilityView({
    this.modules = const [],
  });

  List<CapabilityModule> modules;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CapabilityView &&
    _deepEquality.equals(other.modules, modules);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (modules.hashCode);

  @override
  String toString() => 'CapabilityView[modules=$modules]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'modules'] = this.modules;
    return json;
  }

  /// Returns a new [CapabilityView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CapabilityView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'modules'), 'Required key "CapabilityView[modules]" is missing from JSON.');
        assert(json[r'modules'] != null, 'Required key "CapabilityView[modules]" has a null value in JSON.');
        return true;
      }());

      return CapabilityView(
        modules: CapabilityModule.listFromJson(json[r'modules']),
      );
    }
    return null;
  }

  static List<CapabilityView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CapabilityView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CapabilityView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CapabilityView> mapFromJson(dynamic json) {
    final map = <String, CapabilityView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CapabilityView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CapabilityView-objects as value to a dart map
  static Map<String, List<CapabilityView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CapabilityView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CapabilityView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'modules',
  };
}
