//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StatusHistoryView {
  /// Returns a new [StatusHistoryView] instance.
  StatusHistoryView({
    this.samples = const [],
  });

  /// 升序;进程内存,重启即空
  List<StatusSampleView> samples;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StatusHistoryView &&
    _deepEquality.equals(other.samples, samples);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (samples.hashCode);

  @override
  String toString() => 'StatusHistoryView[samples=$samples]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'samples'] = this.samples;
    return json;
  }

  /// Returns a new [StatusHistoryView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StatusHistoryView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'samples'), 'Required key "StatusHistoryView[samples]" is missing from JSON.');
        assert(json[r'samples'] != null, 'Required key "StatusHistoryView[samples]" has a null value in JSON.');
        return true;
      }());

      return StatusHistoryView(
        samples: StatusSampleView.listFromJson(json[r'samples']),
      );
    }
    return null;
  }

  static List<StatusHistoryView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StatusHistoryView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StatusHistoryView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StatusHistoryView> mapFromJson(dynamic json) {
    final map = <String, StatusHistoryView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StatusHistoryView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StatusHistoryView-objects as value to a dart map
  static Map<String, List<StatusHistoryView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StatusHistoryView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StatusHistoryView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'samples',
  };
}
