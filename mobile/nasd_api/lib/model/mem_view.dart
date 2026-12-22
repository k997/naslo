//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MemView {
  /// Returns a new [MemView] instance.
  MemView({
    required this.totalBytes,
    required this.availableBytes,
    required this.usedBytes,
  });

  int totalBytes;

  int availableBytes;

  int usedBytes;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MemView &&
    other.totalBytes == totalBytes &&
    other.availableBytes == availableBytes &&
    other.usedBytes == usedBytes;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (totalBytes.hashCode) +
    (availableBytes.hashCode) +
    (usedBytes.hashCode);

  @override
  String toString() => 'MemView[totalBytes=$totalBytes, availableBytes=$availableBytes, usedBytes=$usedBytes]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'totalBytes'] = this.totalBytes;
      json[r'availableBytes'] = this.availableBytes;
      json[r'usedBytes'] = this.usedBytes;
    return json;
  }

  /// Returns a new [MemView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MemView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'totalBytes'), 'Required key "MemView[totalBytes]" is missing from JSON.');
        assert(json[r'totalBytes'] != null, 'Required key "MemView[totalBytes]" has a null value in JSON.');
        assert(json.containsKey(r'availableBytes'), 'Required key "MemView[availableBytes]" is missing from JSON.');
        assert(json[r'availableBytes'] != null, 'Required key "MemView[availableBytes]" has a null value in JSON.');
        assert(json.containsKey(r'usedBytes'), 'Required key "MemView[usedBytes]" is missing from JSON.');
        assert(json[r'usedBytes'] != null, 'Required key "MemView[usedBytes]" has a null value in JSON.');
        return true;
      }());

      return MemView(
        totalBytes: mapValueOfType<int>(json, r'totalBytes')!,
        availableBytes: mapValueOfType<int>(json, r'availableBytes')!,
        usedBytes: mapValueOfType<int>(json, r'usedBytes')!,
      );
    }
    return null;
  }

  static List<MemView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MemView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MemView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MemView> mapFromJson(dynamic json) {
    final map = <String, MemView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MemView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MemView-objects as value to a dart map
  static Map<String, List<MemView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MemView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MemView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'totalBytes',
    'availableBytes',
    'usedBytes',
  };
}
