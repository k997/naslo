//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FolderGrantView {
  /// Returns a new [FolderGrantView] instance.
  FolderGrantView({
    required this.uid,
    required this.folderUid,
    required this.subject,
    required this.access,
    required this.createdAt,
    required this.updatedAt,
  });

  /// 所属目录资源 uid
  String uid;

  /// 覆盖行所在登记目录 uid
  String folderUid;

  /// 被授权主体(裸 UID 或 \"group:<组UID>\")
  String subject;

  FolderGrantViewAccessEnum access;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FolderGrantView &&
    other.uid == uid &&
    other.folderUid == folderUid &&
    other.subject == subject &&
    other.access == access &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (folderUid.hashCode) +
    (subject.hashCode) +
    (access.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'FolderGrantView[uid=$uid, folderUid=$folderUid, subject=$subject, access=$access, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'folderUid'] = this.folderUid;
      json[r'subject'] = this.subject;
      json[r'access'] = this.access;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [FolderGrantView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FolderGrantView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "FolderGrantView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "FolderGrantView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'folderUid'), 'Required key "FolderGrantView[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "FolderGrantView[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'subject'), 'Required key "FolderGrantView[subject]" is missing from JSON.');
        assert(json[r'subject'] != null, 'Required key "FolderGrantView[subject]" has a null value in JSON.');
        assert(json.containsKey(r'access'), 'Required key "FolderGrantView[access]" is missing from JSON.');
        assert(json[r'access'] != null, 'Required key "FolderGrantView[access]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "FolderGrantView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "FolderGrantView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "FolderGrantView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "FolderGrantView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return FolderGrantView(
        uid: mapValueOfType<String>(json, r'uid')!,
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        subject: mapValueOfType<String>(json, r'subject')!,
        access: FolderGrantViewAccessEnum.fromJson(json[r'access'])!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<FolderGrantView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FolderGrantView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FolderGrantView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FolderGrantView> mapFromJson(dynamic json) {
    final map = <String, FolderGrantView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FolderGrantView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FolderGrantView-objects as value to a dart map
  static Map<String, List<FolderGrantView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FolderGrantView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FolderGrantView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'folderUid',
    'subject',
    'access',
    'createdAt',
    'updatedAt',
  };
}


enum FolderGrantViewAccessEnum {
  RW._(r'RW'),
  RO._(r'RO'),
  ;

  /// Instantiate a new enum with the provided value.
  const FolderGrantViewAccessEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [FolderGrantViewAccessEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static FolderGrantViewAccessEnum? fromJson(dynamic value) => FolderGrantViewAccessEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [FolderGrantViewAccessEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<FolderGrantViewAccessEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FolderGrantViewAccessEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FolderGrantViewAccessEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [FolderGrantViewAccessEnum] to String,
/// and [decode] dynamic data back to [FolderGrantViewAccessEnum].
class FolderGrantViewAccessEnumTypeTransformer {
  factory FolderGrantViewAccessEnumTypeTransformer() => _instance ??= const FolderGrantViewAccessEnumTypeTransformer._();

  const FolderGrantViewAccessEnumTypeTransformer._();

  String encode(FolderGrantViewAccessEnum data) => data._value;

  /// Returns the instance of [FolderGrantViewAccessEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  FolderGrantViewAccessEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is FolderGrantViewAccessEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'RW': return FolderGrantViewAccessEnum.RW;
        case r'RO': return FolderGrantViewAccessEnum.RO;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static FolderGrantViewAccessEnumTypeTransformer? _instance;
}
