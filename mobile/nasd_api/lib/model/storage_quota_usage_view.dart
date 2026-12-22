//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageQuotaUsageView {
  /// Returns a new [StorageQuotaUsageView] instance.
  StorageQuotaUsageView({
    required this.bytes,
    required this.observedAt,
  });

  int bytes;

  String observedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageQuotaUsageView &&
    other.bytes == bytes &&
    other.observedAt == observedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (bytes.hashCode) +
    (observedAt.hashCode);

  @override
  String toString() => 'StorageQuotaUsageView[bytes=$bytes, observedAt=$observedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'bytes'] = this.bytes;
      json[r'observedAt'] = this.observedAt;
    return json;
  }

  /// Returns a new [StorageQuotaUsageView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageQuotaUsageView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'bytes'), 'Required key "StorageQuotaUsageView[bytes]" is missing from JSON.');
        assert(json[r'bytes'] != null, 'Required key "StorageQuotaUsageView[bytes]" has a null value in JSON.');
        assert(json.containsKey(r'observedAt'), 'Required key "StorageQuotaUsageView[observedAt]" is missing from JSON.');
        assert(json[r'observedAt'] != null, 'Required key "StorageQuotaUsageView[observedAt]" has a null value in JSON.');
        return true;
      }());

      return StorageQuotaUsageView(
        bytes: mapValueOfType<int>(json, r'bytes')!,
        observedAt: mapValueOfType<String>(json, r'observedAt')!,
      );
    }
    return null;
  }

  static List<StorageQuotaUsageView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageQuotaUsageView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageQuotaUsageView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageQuotaUsageView> mapFromJson(dynamic json) {
    final map = <String, StorageQuotaUsageView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageQuotaUsageView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageQuotaUsageView-objects as value to a dart map
  static Map<String, List<StorageQuotaUsageView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageQuotaUsageView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageQuotaUsageView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'bytes',
    'observedAt',
  };
}
