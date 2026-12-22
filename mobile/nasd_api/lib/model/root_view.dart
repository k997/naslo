//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class RootView {
  /// Returns a new [RootView] instance.
  RootView({
    required this.uid,
    required this.name,
    required this.path,
    required this.provider,
    required this.status,
    required this.availability,
    required this.createdAt,
  });

  /// 空间 uid(spc-*;Files rootId 同一词)
  String uid;

  String name;

  /// 登记的宿主绝对路径(绑定行事实)
  String path;

  /// 绑定行 Provider 词(root registry 登记恒 fslocal)
  String provider;

  /// 空间管理类别呈现词(Managed=登记在册)
  String status;

  /// 空间可用性轴呈现词(观察词汇原样)
  String availability;

  /// 登记时刻(jsonx 定宽 UTC)
  String createdAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is RootView &&
    other.uid == uid &&
    other.name == name &&
    other.path == path &&
    other.provider == provider &&
    other.status == status &&
    other.availability == availability &&
    other.createdAt == createdAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (path.hashCode) +
    (provider.hashCode) +
    (status.hashCode) +
    (availability.hashCode) +
    (createdAt.hashCode);

  @override
  String toString() => 'RootView[uid=$uid, name=$name, path=$path, provider=$provider, status=$status, availability=$availability, createdAt=$createdAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'path'] = this.path;
      json[r'provider'] = this.provider;
      json[r'status'] = this.status;
      json[r'availability'] = this.availability;
      json[r'createdAt'] = this.createdAt;
    return json;
  }

  /// Returns a new [RootView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static RootView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "RootView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "RootView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "RootView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "RootView[name]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "RootView[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "RootView[path]" has a null value in JSON.');
        assert(json.containsKey(r'provider'), 'Required key "RootView[provider]" is missing from JSON.');
        assert(json[r'provider'] != null, 'Required key "RootView[provider]" has a null value in JSON.');
        assert(json.containsKey(r'status'), 'Required key "RootView[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "RootView[status]" has a null value in JSON.');
        assert(json.containsKey(r'availability'), 'Required key "RootView[availability]" is missing from JSON.');
        assert(json[r'availability'] != null, 'Required key "RootView[availability]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "RootView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "RootView[createdAt]" has a null value in JSON.');
        return true;
      }());

      return RootView(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        path: mapValueOfType<String>(json, r'path')!,
        provider: mapValueOfType<String>(json, r'provider')!,
        status: mapValueOfType<String>(json, r'status')!,
        availability: mapValueOfType<String>(json, r'availability')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
      );
    }
    return null;
  }

  static List<RootView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <RootView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = RootView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, RootView> mapFromJson(dynamic json) {
    final map = <String, RootView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = RootView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of RootView-objects as value to a dart map
  static Map<String, List<RootView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<RootView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = RootView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'name',
    'path',
    'provider',
    'status',
    'availability',
    'createdAt',
  };
}
