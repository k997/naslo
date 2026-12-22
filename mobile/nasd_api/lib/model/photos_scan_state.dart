//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosScanState {
  /// Returns a new [PhotosScanState] instance.
  PhotosScanState({
    required this.status,
  });

  /// 当前固定 Immich API 仅返回 accepted；无每图库 running/idle 观察。
  PhotosScanStateStatusEnum status;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosScanState &&
    other.status == status;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (status.hashCode);

  @override
  String toString() => 'PhotosScanState[status=$status]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'status'] = this.status;
    return json;
  }

  /// Returns a new [PhotosScanState] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosScanState? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'status'), 'Required key "PhotosScanState[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "PhotosScanState[status]" has a null value in JSON.');
        return true;
      }());

      return PhotosScanState(
        status: PhotosScanStateStatusEnum.fromJson(json[r'status'])!,
      );
    }
    return null;
  }

  static List<PhotosScanState> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosScanState>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosScanState.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosScanState> mapFromJson(dynamic json) {
    final map = <String, PhotosScanState>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosScanState.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosScanState-objects as value to a dart map
  static Map<String, List<PhotosScanState>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosScanState>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosScanState.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'status',
  };
}

/// 当前固定 Immich API 仅返回 accepted；无每图库 running/idle 观察。
enum PhotosScanStateStatusEnum {
  accepted._(r'accepted'),
  running._(r'running'),
  idle._(r'idle'),
  ;

  /// Instantiate a new enum with the provided value.
  const PhotosScanStateStatusEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [PhotosScanStateStatusEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static PhotosScanStateStatusEnum? fromJson(dynamic value) => PhotosScanStateStatusEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [PhotosScanStateStatusEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<PhotosScanStateStatusEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosScanStateStatusEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosScanStateStatusEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [PhotosScanStateStatusEnum] to String,
/// and [decode] dynamic data back to [PhotosScanStateStatusEnum].
class PhotosScanStateStatusEnumTypeTransformer {
  factory PhotosScanStateStatusEnumTypeTransformer() => _instance ??= const PhotosScanStateStatusEnumTypeTransformer._();

  const PhotosScanStateStatusEnumTypeTransformer._();

  String encode(PhotosScanStateStatusEnum data) => data._value;

  /// Returns the instance of [PhotosScanStateStatusEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  PhotosScanStateStatusEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is PhotosScanStateStatusEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'accepted': return PhotosScanStateStatusEnum.accepted;
        case r'running': return PhotosScanStateStatusEnum.running;
        case r'idle': return PhotosScanStateStatusEnum.idle;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static PhotosScanStateStatusEnumTypeTransformer? _instance;
}
