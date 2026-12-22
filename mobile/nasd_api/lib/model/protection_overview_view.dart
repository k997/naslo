//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ProtectionOverviewView {
  /// Returns a new [ProtectionOverviewView] instance.
  ProtectionOverviewView({
    required this.scope,
    this.spaceUid,
    this.path,
    required this.snapshot,
    required this.backup,
    required this.sync_,
    required this.versionHistory,
  });

  /// 问法回显
  ProtectionOverviewViewScopeEnum scope;

  /// folder 问法回显;全域问法省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? spaceUid;

  /// folder 问法回显(canonical 化后);全域问法省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? path;

  ProtectionPartitionView snapshot;

  BackupOverviewView backup;

  SyncOverviewView sync_;

  VersionsOverviewView versionHistory;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ProtectionOverviewView &&
    other.scope == scope &&
    other.spaceUid == spaceUid &&
    other.path == path &&
    other.snapshot == snapshot &&
    other.backup == backup &&
    other.sync_ == sync_ &&
    other.versionHistory == versionHistory;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (scope.hashCode) +
    (spaceUid == null ? 0 : spaceUid!.hashCode) +
    (path == null ? 0 : path!.hashCode) +
    (snapshot.hashCode) +
    (backup.hashCode) +
    (sync_.hashCode) +
    (versionHistory.hashCode);

  @override
  String toString() => 'ProtectionOverviewView[scope=$scope, spaceUid=$spaceUid, path=$path, snapshot=$snapshot, backup=$backup, sync_=$sync_, versionHistory=$versionHistory]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'scope'] = this.scope;
    if (this.spaceUid != null) {
      json[r'spaceUid'] = this.spaceUid;
    } else {
      json[r'spaceUid'] = null;
    }
    if (this.path != null) {
      json[r'path'] = this.path;
    } else {
      json[r'path'] = null;
    }
      json[r'snapshot'] = this.snapshot;
      json[r'backup'] = this.backup;
      json[r'sync'] = this.sync_;
      json[r'versionHistory'] = this.versionHistory;
    return json;
  }

  /// Returns a new [ProtectionOverviewView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ProtectionOverviewView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'scope'), 'Required key "ProtectionOverviewView[scope]" is missing from JSON.');
        assert(json[r'scope'] != null, 'Required key "ProtectionOverviewView[scope]" has a null value in JSON.');
        assert(json.containsKey(r'snapshot'), 'Required key "ProtectionOverviewView[snapshot]" is missing from JSON.');
        assert(json[r'snapshot'] != null, 'Required key "ProtectionOverviewView[snapshot]" has a null value in JSON.');
        assert(json.containsKey(r'backup'), 'Required key "ProtectionOverviewView[backup]" is missing from JSON.');
        assert(json[r'backup'] != null, 'Required key "ProtectionOverviewView[backup]" has a null value in JSON.');
        assert(json.containsKey(r'sync'), 'Required key "ProtectionOverviewView[sync]" is missing from JSON.');
        assert(json[r'sync'] != null, 'Required key "ProtectionOverviewView[sync]" has a null value in JSON.');
        assert(json.containsKey(r'versionHistory'), 'Required key "ProtectionOverviewView[versionHistory]" is missing from JSON.');
        assert(json[r'versionHistory'] != null, 'Required key "ProtectionOverviewView[versionHistory]" has a null value in JSON.');
        return true;
      }());

      return ProtectionOverviewView(
        scope: ProtectionOverviewViewScopeEnum.fromJson(json[r'scope'])!,
        spaceUid: mapValueOfType<String>(json, r'spaceUid'),
        path: mapValueOfType<String>(json, r'path'),
        snapshot: ProtectionPartitionView.fromJson(json[r'snapshot'])!,
        backup: BackupOverviewView.fromJson(json[r'backup'])!,
        sync_: SyncOverviewView.fromJson(json[r'sync'])!,
        versionHistory: VersionsOverviewView.fromJson(json[r'versionHistory'])!,
      );
    }
    return null;
  }

  static List<ProtectionOverviewView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ProtectionOverviewView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ProtectionOverviewView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ProtectionOverviewView> mapFromJson(dynamic json) {
    final map = <String, ProtectionOverviewView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ProtectionOverviewView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ProtectionOverviewView-objects as value to a dart map
  static Map<String, List<ProtectionOverviewView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ProtectionOverviewView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ProtectionOverviewView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'scope',
    'snapshot',
    'backup',
    'sync',
    'versionHistory',
  };
}

/// 问法回显
enum ProtectionOverviewViewScopeEnum {
  global._(r'global'),
  folder._(r'folder'),
  ;

  /// Instantiate a new enum with the provided value.
  const ProtectionOverviewViewScopeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ProtectionOverviewViewScopeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ProtectionOverviewViewScopeEnum? fromJson(dynamic value) => ProtectionOverviewViewScopeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ProtectionOverviewViewScopeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ProtectionOverviewViewScopeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ProtectionOverviewViewScopeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ProtectionOverviewViewScopeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ProtectionOverviewViewScopeEnum] to String,
/// and [decode] dynamic data back to [ProtectionOverviewViewScopeEnum].
class ProtectionOverviewViewScopeEnumTypeTransformer {
  factory ProtectionOverviewViewScopeEnumTypeTransformer() => _instance ??= const ProtectionOverviewViewScopeEnumTypeTransformer._();

  const ProtectionOverviewViewScopeEnumTypeTransformer._();

  String encode(ProtectionOverviewViewScopeEnum data) => data._value;

  /// Returns the instance of [ProtectionOverviewViewScopeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ProtectionOverviewViewScopeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ProtectionOverviewViewScopeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'global': return ProtectionOverviewViewScopeEnum.global;
        case r'folder': return ProtectionOverviewViewScopeEnum.folder;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ProtectionOverviewViewScopeEnumTypeTransformer? _instance;
}
