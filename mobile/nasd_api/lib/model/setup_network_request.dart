//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupNetworkRequest {
  /// Returns a new [SetupNetworkRequest] instance.
  SetupNetworkRequest({
    this.mode,
    this.address,
    this.skip,
  });

  SetupNetworkRequestModeEnum? mode;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? address;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? skip;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupNetworkRequest &&
    other.mode == mode &&
    other.address == address &&
    other.skip == skip;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (mode == null ? 0 : mode!.hashCode) +
    (address == null ? 0 : address!.hashCode) +
    (skip == null ? 0 : skip!.hashCode);

  @override
  String toString() => 'SetupNetworkRequest[mode=$mode, address=$address, skip=$skip]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.mode != null) {
      json[r'mode'] = this.mode;
    } else {
      json[r'mode'] = null;
    }
    if (this.address != null) {
      json[r'address'] = this.address;
    } else {
      json[r'address'] = null;
    }
    if (this.skip != null) {
      json[r'skip'] = this.skip;
    } else {
      json[r'skip'] = null;
    }
    return json;
  }

  /// Returns a new [SetupNetworkRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupNetworkRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return SetupNetworkRequest(
        mode: SetupNetworkRequestModeEnum.fromJson(json[r'mode']),
        address: mapValueOfType<String>(json, r'address'),
        skip: mapValueOfType<bool>(json, r'skip'),
      );
    }
    return null;
  }

  static List<SetupNetworkRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupNetworkRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupNetworkRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupNetworkRequest> mapFromJson(dynamic json) {
    final map = <String, SetupNetworkRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupNetworkRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupNetworkRequest-objects as value to a dart map
  static Map<String, List<SetupNetworkRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupNetworkRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupNetworkRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}


enum SetupNetworkRequestModeEnum {
  dhcp._(r'dhcp'),
  static_._(r'static'),
  ;

  /// Instantiate a new enum with the provided value.
  const SetupNetworkRequestModeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SetupNetworkRequestModeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SetupNetworkRequestModeEnum? fromJson(dynamic value) => SetupNetworkRequestModeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SetupNetworkRequestModeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SetupNetworkRequestModeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupNetworkRequestModeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupNetworkRequestModeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SetupNetworkRequestModeEnum] to String,
/// and [decode] dynamic data back to [SetupNetworkRequestModeEnum].
class SetupNetworkRequestModeEnumTypeTransformer {
  factory SetupNetworkRequestModeEnumTypeTransformer() => _instance ??= const SetupNetworkRequestModeEnumTypeTransformer._();

  const SetupNetworkRequestModeEnumTypeTransformer._();

  String encode(SetupNetworkRequestModeEnum data) => data._value;

  /// Returns the instance of [SetupNetworkRequestModeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SetupNetworkRequestModeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SetupNetworkRequestModeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'dhcp': return SetupNetworkRequestModeEnum.dhcp;
        case r'static': return SetupNetworkRequestModeEnum.static_;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SetupNetworkRequestModeEnumTypeTransformer? _instance;
}
