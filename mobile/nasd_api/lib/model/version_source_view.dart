//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class VersionSourceView {
  /// Returns a new [VersionSourceView] instance.
  VersionSourceView({
    required this.source_,
    required this.available,
    this.reason,
  });

  VersionSourceViewSource_Enum source_;

  bool available;

  /// 缺席词逐字(SNAPSHOT_ENGINE_NOT_WIRED/OBJECT_OUTSIDE_SPACES/SNAPSHOT_PROBE_FAILED/BACKEND_NO_SNAPSHOT_SUPPORT/NO_BACKUP_TASKS/NO_BACKUP_HISTORY/NO_BACKUP_COVERAGE);available 时省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? reason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is VersionSourceView &&
    other.source_ == source_ &&
    other.available == available &&
    other.reason == reason;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (source_.hashCode) +
    (available.hashCode) +
    (reason == null ? 0 : reason!.hashCode);

  @override
  String toString() => 'VersionSourceView[source_=$source_, available=$available, reason=$reason]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'source'] = this.source_;
      json[r'available'] = this.available;
    if (this.reason != null) {
      json[r'reason'] = this.reason;
    } else {
      json[r'reason'] = null;
    }
    return json;
  }

  /// Returns a new [VersionSourceView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static VersionSourceView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'source'), 'Required key "VersionSourceView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "VersionSourceView[source]" has a null value in JSON.');
        assert(json.containsKey(r'available'), 'Required key "VersionSourceView[available]" is missing from JSON.');
        assert(json[r'available'] != null, 'Required key "VersionSourceView[available]" has a null value in JSON.');
        return true;
      }());

      return VersionSourceView(
        source_: VersionSourceViewSource_Enum.fromJson(json[r'source'])!,
        available: mapValueOfType<bool>(json, r'available')!,
        reason: mapValueOfType<String>(json, r'reason'),
      );
    }
    return null;
  }

  static List<VersionSourceView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <VersionSourceView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = VersionSourceView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, VersionSourceView> mapFromJson(dynamic json) {
    final map = <String, VersionSourceView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = VersionSourceView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of VersionSourceView-objects as value to a dart map
  static Map<String, List<VersionSourceView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<VersionSourceView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = VersionSourceView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'source',
    'available',
  };
}


enum VersionSourceViewSource_Enum {
  snapshot._(r'snapshot'),
  backup._(r'backup'),
  ;

  /// Instantiate a new enum with the provided value.
  const VersionSourceViewSource_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [VersionSourceViewSource_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static VersionSourceViewSource_Enum? fromJson(dynamic value) => VersionSourceViewSource_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [VersionSourceViewSource_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<VersionSourceViewSource_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <VersionSourceViewSource_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = VersionSourceViewSource_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [VersionSourceViewSource_Enum] to String,
/// and [decode] dynamic data back to [VersionSourceViewSource_Enum].
class VersionSourceViewSource_EnumTypeTransformer {
  factory VersionSourceViewSource_EnumTypeTransformer() => _instance ??= const VersionSourceViewSource_EnumTypeTransformer._();

  const VersionSourceViewSource_EnumTypeTransformer._();

  String encode(VersionSourceViewSource_Enum data) => data._value;

  /// Returns the instance of [VersionSourceViewSource_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  VersionSourceViewSource_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is VersionSourceViewSource_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'snapshot': return VersionSourceViewSource_Enum.snapshot;
        case r'backup': return VersionSourceViewSource_Enum.backup;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static VersionSourceViewSource_EnumTypeTransformer? _instance;
}
