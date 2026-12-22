//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class HostUserView {
  /// Returns a new [HostUserView] instance.
  HostUserView({
    required this.name,
    required this.uid,
    required this.gid,
    this.home,
    this.shell,
    required this.class_,
  });

  String name;

  int uid;

  int gid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? home;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? shell;

  /// uid≤999 为 SYSTEM(只观察;建议与导入面不收)
  HostUserViewClass_Enum class_;

  @override
  bool operator ==(Object other) => identical(this, other) || other is HostUserView &&
    other.name == name &&
    other.uid == uid &&
    other.gid == gid &&
    other.home == home &&
    other.shell == shell &&
    other.class_ == class_;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (uid.hashCode) +
    (gid.hashCode) +
    (home == null ? 0 : home!.hashCode) +
    (shell == null ? 0 : shell!.hashCode) +
    (class_.hashCode);

  @override
  String toString() => 'HostUserView[name=$name, uid=$uid, gid=$gid, home=$home, shell=$shell, class_=$class_]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'uid'] = this.uid;
      json[r'gid'] = this.gid;
    if (this.home != null) {
      json[r'home'] = this.home;
    } else {
      json[r'home'] = null;
    }
    if (this.shell != null) {
      json[r'shell'] = this.shell;
    } else {
      json[r'shell'] = null;
    }
      json[r'class'] = this.class_;
    return json;
  }

  /// Returns a new [HostUserView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static HostUserView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "HostUserView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "HostUserView[name]" has a null value in JSON.');
        assert(json.containsKey(r'uid'), 'Required key "HostUserView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "HostUserView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'gid'), 'Required key "HostUserView[gid]" is missing from JSON.');
        assert(json[r'gid'] != null, 'Required key "HostUserView[gid]" has a null value in JSON.');
        assert(json.containsKey(r'class'), 'Required key "HostUserView[class]" is missing from JSON.');
        assert(json[r'class'] != null, 'Required key "HostUserView[class]" has a null value in JSON.');
        return true;
      }());

      return HostUserView(
        name: mapValueOfType<String>(json, r'name')!,
        uid: mapValueOfType<int>(json, r'uid')!,
        gid: mapValueOfType<int>(json, r'gid')!,
        home: mapValueOfType<String>(json, r'home'),
        shell: mapValueOfType<String>(json, r'shell'),
        class_: HostUserViewClass_Enum.fromJson(json[r'class'])!,
      );
    }
    return null;
  }

  static List<HostUserView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <HostUserView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = HostUserView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, HostUserView> mapFromJson(dynamic json) {
    final map = <String, HostUserView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = HostUserView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of HostUserView-objects as value to a dart map
  static Map<String, List<HostUserView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<HostUserView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = HostUserView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'uid',
    'gid',
    'class',
  };
}

/// uid≤999 为 SYSTEM(只观察;建议与导入面不收)
enum HostUserViewClass_Enum {
  NORMAL._(r'NORMAL'),
  SYSTEM._(r'SYSTEM'),
  ;

  /// Instantiate a new enum with the provided value.
  const HostUserViewClass_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [HostUserViewClass_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static HostUserViewClass_Enum? fromJson(dynamic value) => HostUserViewClass_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [HostUserViewClass_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<HostUserViewClass_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <HostUserViewClass_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = HostUserViewClass_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [HostUserViewClass_Enum] to String,
/// and [decode] dynamic data back to [HostUserViewClass_Enum].
class HostUserViewClass_EnumTypeTransformer {
  factory HostUserViewClass_EnumTypeTransformer() => _instance ??= const HostUserViewClass_EnumTypeTransformer._();

  const HostUserViewClass_EnumTypeTransformer._();

  String encode(HostUserViewClass_Enum data) => data._value;

  /// Returns the instance of [HostUserViewClass_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  HostUserViewClass_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is HostUserViewClass_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'NORMAL': return HostUserViewClass_Enum.NORMAL;
        case r'SYSTEM': return HostUserViewClass_Enum.SYSTEM;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static HostUserViewClass_EnumTypeTransformer? _instance;
}
