//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppComposePortView {
  /// Returns a new [AppComposePortView] instance.
  AppComposePortView({
    this.published,
    required this.target,
    this.protocol,
    this.hostIp,
  });

  /// 逐字保留(单端口或区间串
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? published;

  /// 容器侧端口
  int target;

  AppComposePortViewProtocolEnum? protocol;

  /// 可选宿主绑定地址(空 = 全部接口)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? hostIp;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppComposePortView &&
    other.published == published &&
    other.target == target &&
    other.protocol == protocol &&
    other.hostIp == hostIp;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (published == null ? 0 : published!.hashCode) +
    (target.hashCode) +
    (protocol == null ? 0 : protocol!.hashCode) +
    (hostIp == null ? 0 : hostIp!.hashCode);

  @override
  String toString() => 'AppComposePortView[published=$published, target=$target, protocol=$protocol, hostIp=$hostIp]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.published != null) {
      json[r'published'] = this.published;
    } else {
      json[r'published'] = null;
    }
      json[r'target'] = this.target;
    if (this.protocol != null) {
      json[r'protocol'] = this.protocol;
    } else {
      json[r'protocol'] = null;
    }
    if (this.hostIp != null) {
      json[r'hostIp'] = this.hostIp;
    } else {
      json[r'hostIp'] = null;
    }
    return json;
  }

  /// Returns a new [AppComposePortView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppComposePortView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'target'), 'Required key "AppComposePortView[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "AppComposePortView[target]" has a null value in JSON.');
        return true;
      }());

      return AppComposePortView(
        published: mapValueOfType<String>(json, r'published'),
        target: mapValueOfType<int>(json, r'target')!,
        protocol: AppComposePortViewProtocolEnum.fromJson(json[r'protocol']),
        hostIp: mapValueOfType<String>(json, r'hostIp'),
      );
    }
    return null;
  }

  static List<AppComposePortView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppComposePortView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppComposePortView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppComposePortView> mapFromJson(dynamic json) {
    final map = <String, AppComposePortView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppComposePortView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppComposePortView-objects as value to a dart map
  static Map<String, List<AppComposePortView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppComposePortView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppComposePortView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'target',
  };
}


enum AppComposePortViewProtocolEnum {
  tcp._(r'tcp'),
  udp._(r'udp'),
  ;

  /// Instantiate a new enum with the provided value.
  const AppComposePortViewProtocolEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [AppComposePortViewProtocolEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static AppComposePortViewProtocolEnum? fromJson(dynamic value) => AppComposePortViewProtocolEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [AppComposePortViewProtocolEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<AppComposePortViewProtocolEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppComposePortViewProtocolEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppComposePortViewProtocolEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [AppComposePortViewProtocolEnum] to String,
/// and [decode] dynamic data back to [AppComposePortViewProtocolEnum].
class AppComposePortViewProtocolEnumTypeTransformer {
  factory AppComposePortViewProtocolEnumTypeTransformer() => _instance ??= const AppComposePortViewProtocolEnumTypeTransformer._();

  const AppComposePortViewProtocolEnumTypeTransformer._();

  String encode(AppComposePortViewProtocolEnum data) => data._value;

  /// Returns the instance of [AppComposePortViewProtocolEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  AppComposePortViewProtocolEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is AppComposePortViewProtocolEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'tcp': return AppComposePortViewProtocolEnum.tcp;
        case r'udp': return AppComposePortViewProtocolEnum.udp;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static AppComposePortViewProtocolEnumTypeTransformer? _instance;
}
