//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ObjectRestorePreviewView {
  /// Returns a new [ObjectRestorePreviewView] instance.
  ObjectRestorePreviewView({
    required this.source_,
    required this.original,
    this.backup,
    this.snapshot,
  });

  ObjectRestorePreviewViewSource_Enum source_;

  bool original;

  /// backup 来源时携带(来源/目标/覆盖范围/依赖)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  RestorePreviewView? backup;

  /// snapshot 来源时携带(occupied 随 overwrite 语义)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SnapshotRestorePreviewView? snapshot;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ObjectRestorePreviewView &&
    other.source_ == source_ &&
    other.original == original &&
    other.backup == backup &&
    other.snapshot == snapshot;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (source_.hashCode) +
    (original.hashCode) +
    (backup == null ? 0 : backup!.hashCode) +
    (snapshot == null ? 0 : snapshot!.hashCode);

  @override
  String toString() => 'ObjectRestorePreviewView[source_=$source_, original=$original, backup=$backup, snapshot=$snapshot]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'source'] = this.source_;
      json[r'original'] = this.original;
    if (this.backup != null) {
      json[r'backup'] = this.backup;
    } else {
      json[r'backup'] = null;
    }
    if (this.snapshot != null) {
      json[r'snapshot'] = this.snapshot;
    } else {
      json[r'snapshot'] = null;
    }
    return json;
  }

  /// Returns a new [ObjectRestorePreviewView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ObjectRestorePreviewView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'source'), 'Required key "ObjectRestorePreviewView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "ObjectRestorePreviewView[source]" has a null value in JSON.');
        assert(json.containsKey(r'original'), 'Required key "ObjectRestorePreviewView[original]" is missing from JSON.');
        assert(json[r'original'] != null, 'Required key "ObjectRestorePreviewView[original]" has a null value in JSON.');
        return true;
      }());

      return ObjectRestorePreviewView(
        source_: ObjectRestorePreviewViewSource_Enum.fromJson(json[r'source'])!,
        original: mapValueOfType<bool>(json, r'original')!,
        backup: RestorePreviewView.fromJson(json[r'backup']),
        snapshot: SnapshotRestorePreviewView.fromJson(json[r'snapshot']),
      );
    }
    return null;
  }

  static List<ObjectRestorePreviewView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ObjectRestorePreviewView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ObjectRestorePreviewView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ObjectRestorePreviewView> mapFromJson(dynamic json) {
    final map = <String, ObjectRestorePreviewView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ObjectRestorePreviewView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ObjectRestorePreviewView-objects as value to a dart map
  static Map<String, List<ObjectRestorePreviewView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ObjectRestorePreviewView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ObjectRestorePreviewView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'source',
    'original',
  };
}


enum ObjectRestorePreviewViewSource_Enum {
  snapshot._(r'snapshot'),
  backup._(r'backup'),
  ;

  /// Instantiate a new enum with the provided value.
  const ObjectRestorePreviewViewSource_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ObjectRestorePreviewViewSource_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ObjectRestorePreviewViewSource_Enum? fromJson(dynamic value) => ObjectRestorePreviewViewSource_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ObjectRestorePreviewViewSource_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ObjectRestorePreviewViewSource_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ObjectRestorePreviewViewSource_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ObjectRestorePreviewViewSource_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ObjectRestorePreviewViewSource_Enum] to String,
/// and [decode] dynamic data back to [ObjectRestorePreviewViewSource_Enum].
class ObjectRestorePreviewViewSource_EnumTypeTransformer {
  factory ObjectRestorePreviewViewSource_EnumTypeTransformer() => _instance ??= const ObjectRestorePreviewViewSource_EnumTypeTransformer._();

  const ObjectRestorePreviewViewSource_EnumTypeTransformer._();

  String encode(ObjectRestorePreviewViewSource_Enum data) => data._value;

  /// Returns the instance of [ObjectRestorePreviewViewSource_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ObjectRestorePreviewViewSource_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ObjectRestorePreviewViewSource_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'snapshot': return ObjectRestorePreviewViewSource_Enum.snapshot;
        case r'backup': return ObjectRestorePreviewViewSource_Enum.backup;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ObjectRestorePreviewViewSource_EnumTypeTransformer? _instance;
}
