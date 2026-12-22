//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ProtectionPartitionView {
  /// Returns a new [ProtectionPartitionView] instance.
  ProtectionPartitionView({
    required this.partition,
    required this.available,
    this.reason,
  });

  ProtectionPartitionViewPartitionEnum partition;

  bool available;

  /// 分区缺席词逐字(SNAPSHOT_ENGINE_NOT_WIRED/SNAPSHOT_PROBE_FAILED/引擎词逐字/NO_BACKUP_TASKS/NO_BACKUP_HISTORY/NO_BACKUP_COVERAGE/SYNC_SURFACE_NOT_WIRED/NO_SYNC_JOBS/NO_SYNC_COVERAGE);available 时省略;versionHistory 分区的缺席词逐来源携带
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? reason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ProtectionPartitionView &&
    other.partition == partition &&
    other.available == available &&
    other.reason == reason;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (partition.hashCode) +
    (available.hashCode) +
    (reason == null ? 0 : reason!.hashCode);

  @override
  String toString() => 'ProtectionPartitionView[partition=$partition, available=$available, reason=$reason]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'partition'] = this.partition;
      json[r'available'] = this.available;
    if (this.reason != null) {
      json[r'reason'] = this.reason;
    } else {
      json[r'reason'] = null;
    }
    return json;
  }

  /// Returns a new [ProtectionPartitionView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ProtectionPartitionView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'partition'), 'Required key "ProtectionPartitionView[partition]" is missing from JSON.');
        assert(json[r'partition'] != null, 'Required key "ProtectionPartitionView[partition]" has a null value in JSON.');
        assert(json.containsKey(r'available'), 'Required key "ProtectionPartitionView[available]" is missing from JSON.');
        assert(json[r'available'] != null, 'Required key "ProtectionPartitionView[available]" has a null value in JSON.');
        return true;
      }());

      return ProtectionPartitionView(
        partition: ProtectionPartitionViewPartitionEnum.fromJson(json[r'partition'])!,
        available: mapValueOfType<bool>(json, r'available')!,
        reason: mapValueOfType<String>(json, r'reason'),
      );
    }
    return null;
  }

  static List<ProtectionPartitionView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ProtectionPartitionView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ProtectionPartitionView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ProtectionPartitionView> mapFromJson(dynamic json) {
    final map = <String, ProtectionPartitionView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ProtectionPartitionView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ProtectionPartitionView-objects as value to a dart map
  static Map<String, List<ProtectionPartitionView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ProtectionPartitionView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ProtectionPartitionView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'partition',
    'available',
  };
}


enum ProtectionPartitionViewPartitionEnum {
  snapshot._(r'snapshot'),
  backup._(r'backup'),
  sync_._(r'sync'),
  versionHistory._(r'versionHistory'),
  ;

  /// Instantiate a new enum with the provided value.
  const ProtectionPartitionViewPartitionEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ProtectionPartitionViewPartitionEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ProtectionPartitionViewPartitionEnum? fromJson(dynamic value) => ProtectionPartitionViewPartitionEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ProtectionPartitionViewPartitionEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ProtectionPartitionViewPartitionEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ProtectionPartitionViewPartitionEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ProtectionPartitionViewPartitionEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ProtectionPartitionViewPartitionEnum] to String,
/// and [decode] dynamic data back to [ProtectionPartitionViewPartitionEnum].
class ProtectionPartitionViewPartitionEnumTypeTransformer {
  factory ProtectionPartitionViewPartitionEnumTypeTransformer() => _instance ??= const ProtectionPartitionViewPartitionEnumTypeTransformer._();

  const ProtectionPartitionViewPartitionEnumTypeTransformer._();

  String encode(ProtectionPartitionViewPartitionEnum data) => data._value;

  /// Returns the instance of [ProtectionPartitionViewPartitionEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ProtectionPartitionViewPartitionEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ProtectionPartitionViewPartitionEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'snapshot': return ProtectionPartitionViewPartitionEnum.snapshot;
        case r'backup': return ProtectionPartitionViewPartitionEnum.backup;
        case r'sync': return ProtectionPartitionViewPartitionEnum.sync_;
        case r'versionHistory': return ProtectionPartitionViewPartitionEnum.versionHistory;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ProtectionPartitionViewPartitionEnumTypeTransformer? _instance;
}
