//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class GroupView {
  /// Returns a new [GroupView] instance.
  GroupView({
    required this.uid,
    required this.name,
    required this.state,
    required this.createdAt,
  });

  String uid;

  String name;

  GroupViewStateEnum state;

  /// 定宽 jsonx UTC
  String createdAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is GroupView &&
    other.uid == uid &&
    other.name == name &&
    other.state == state &&
    other.createdAt == createdAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (state.hashCode) +
    (createdAt.hashCode);

  @override
  String toString() => 'GroupView[uid=$uid, name=$name, state=$state, createdAt=$createdAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'state'] = this.state;
      json[r'createdAt'] = this.createdAt;
    return json;
  }

  /// Returns a new [GroupView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static GroupView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "GroupView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "GroupView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "GroupView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "GroupView[name]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "GroupView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "GroupView[state]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "GroupView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "GroupView[createdAt]" has a null value in JSON.');
        return true;
      }());

      return GroupView(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        state: GroupViewStateEnum.fromJson(json[r'state'])!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
      );
    }
    return null;
  }

  static List<GroupView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <GroupView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = GroupView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, GroupView> mapFromJson(dynamic json) {
    final map = <String, GroupView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = GroupView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of GroupView-objects as value to a dart map
  static Map<String, List<GroupView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<GroupView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = GroupView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'name',
    'state',
    'createdAt',
  };
}


enum GroupViewStateEnum {
  ACTIVE._(r'ACTIVE'),
  DISABLED._(r'DISABLED'),
  ;

  /// Instantiate a new enum with the provided value.
  const GroupViewStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [GroupViewStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static GroupViewStateEnum? fromJson(dynamic value) => GroupViewStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [GroupViewStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<GroupViewStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <GroupViewStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = GroupViewStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [GroupViewStateEnum] to String,
/// and [decode] dynamic data back to [GroupViewStateEnum].
class GroupViewStateEnumTypeTransformer {
  factory GroupViewStateEnumTypeTransformer() => _instance ??= const GroupViewStateEnumTypeTransformer._();

  const GroupViewStateEnumTypeTransformer._();

  String encode(GroupViewStateEnum data) => data._value;

  /// Returns the instance of [GroupViewStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  GroupViewStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is GroupViewStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'ACTIVE': return GroupViewStateEnum.ACTIVE;
        case r'DISABLED': return GroupViewStateEnum.DISABLED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static GroupViewStateEnumTypeTransformer? _instance;
}
