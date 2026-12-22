//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingGerberaDeployReceipt {
  /// Returns a new [SharingGerberaDeployReceipt] instance.
  SharingGerberaDeployReceipt({
    required this.state,
    this.container,
    this.face,
    this.occupancy,
    this.detail,
  });

  SharingGerberaDeployReceiptStateEnum state;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingGerberaContainer? container;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingGerberaFace? face;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingGerberaOccupancy? occupancy;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingGerberaDeployReceipt &&
    other.state == state &&
    other.container == container &&
    other.face == face &&
    other.occupancy == occupancy &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (state.hashCode) +
    (container == null ? 0 : container!.hashCode) +
    (face == null ? 0 : face!.hashCode) +
    (occupancy == null ? 0 : occupancy!.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SharingGerberaDeployReceipt[state=$state, container=$container, face=$face, occupancy=$occupancy, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'state'] = this.state;
    if (this.container != null) {
      json[r'container'] = this.container;
    } else {
      json[r'container'] = null;
    }
    if (this.face != null) {
      json[r'face'] = this.face;
    } else {
      json[r'face'] = null;
    }
    if (this.occupancy != null) {
      json[r'occupancy'] = this.occupancy;
    } else {
      json[r'occupancy'] = null;
    }
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SharingGerberaDeployReceipt] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingGerberaDeployReceipt? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'state'), 'Required key "SharingGerberaDeployReceipt[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "SharingGerberaDeployReceipt[state]" has a null value in JSON.');
        return true;
      }());

      return SharingGerberaDeployReceipt(
        state: SharingGerberaDeployReceiptStateEnum.fromJson(json[r'state'])!,
        container: SharingGerberaContainer.fromJson(json[r'container']),
        face: SharingGerberaFace.fromJson(json[r'face']),
        occupancy: SharingGerberaOccupancy.fromJson(json[r'occupancy']),
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SharingGerberaDeployReceipt> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingGerberaDeployReceipt>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingGerberaDeployReceipt.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingGerberaDeployReceipt> mapFromJson(dynamic json) {
    final map = <String, SharingGerberaDeployReceipt>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingGerberaDeployReceipt.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingGerberaDeployReceipt-objects as value to a dart map
  static Map<String, List<SharingGerberaDeployReceipt>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingGerberaDeployReceipt>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingGerberaDeployReceipt.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'state',
  };
}


enum SharingGerberaDeployReceiptStateEnum {
  deployed._(r'deployed'),
  unknown._(r'unknown'),
  stopped._(r'stopped'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingGerberaDeployReceiptStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingGerberaDeployReceiptStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingGerberaDeployReceiptStateEnum? fromJson(dynamic value) => SharingGerberaDeployReceiptStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingGerberaDeployReceiptStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingGerberaDeployReceiptStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingGerberaDeployReceiptStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingGerberaDeployReceiptStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingGerberaDeployReceiptStateEnum] to String,
/// and [decode] dynamic data back to [SharingGerberaDeployReceiptStateEnum].
class SharingGerberaDeployReceiptStateEnumTypeTransformer {
  factory SharingGerberaDeployReceiptStateEnumTypeTransformer() => _instance ??= const SharingGerberaDeployReceiptStateEnumTypeTransformer._();

  const SharingGerberaDeployReceiptStateEnumTypeTransformer._();

  String encode(SharingGerberaDeployReceiptStateEnum data) => data._value;

  /// Returns the instance of [SharingGerberaDeployReceiptStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingGerberaDeployReceiptStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingGerberaDeployReceiptStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'deployed': return SharingGerberaDeployReceiptStateEnum.deployed;
        case r'unknown': return SharingGerberaDeployReceiptStateEnum.unknown;
        case r'stopped': return SharingGerberaDeployReceiptStateEnum.stopped;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingGerberaDeployReceiptStateEnumTypeTransformer? _instance;
}
