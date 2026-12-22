//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosAlbumAssetMutationResult {
  /// Returns a new [PhotosAlbumAssetMutationResult] instance.
  PhotosAlbumAssetMutationResult({
    required this.assetId,
    required this.status,
    this.reason,
  });

  String assetId;

  PhotosAlbumAssetMutationResultStatusEnum status;

  PhotosAlbumAssetMutationResultReasonEnum? reason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosAlbumAssetMutationResult &&
    other.assetId == assetId &&
    other.status == status &&
    other.reason == reason;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (assetId.hashCode) +
    (status.hashCode) +
    (reason == null ? 0 : reason!.hashCode);

  @override
  String toString() => 'PhotosAlbumAssetMutationResult[assetId=$assetId, status=$status, reason=$reason]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'assetId'] = this.assetId;
      json[r'status'] = this.status;
    if (this.reason != null) {
      json[r'reason'] = this.reason;
    } else {
      json[r'reason'] = null;
    }
    return json;
  }

  /// Returns a new [PhotosAlbumAssetMutationResult] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosAlbumAssetMutationResult? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'assetId'), 'Required key "PhotosAlbumAssetMutationResult[assetId]" is missing from JSON.');
        assert(json[r'assetId'] != null, 'Required key "PhotosAlbumAssetMutationResult[assetId]" has a null value in JSON.');
        assert(json.containsKey(r'status'), 'Required key "PhotosAlbumAssetMutationResult[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "PhotosAlbumAssetMutationResult[status]" has a null value in JSON.');
        return true;
      }());

      return PhotosAlbumAssetMutationResult(
        assetId: mapValueOfType<String>(json, r'assetId')!,
        status: PhotosAlbumAssetMutationResultStatusEnum.fromJson(json[r'status'])!,
        reason: PhotosAlbumAssetMutationResultReasonEnum.fromJson(json[r'reason']),
      );
    }
    return null;
  }

  static List<PhotosAlbumAssetMutationResult> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumAssetMutationResult>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumAssetMutationResult.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosAlbumAssetMutationResult> mapFromJson(dynamic json) {
    final map = <String, PhotosAlbumAssetMutationResult>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosAlbumAssetMutationResult.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosAlbumAssetMutationResult-objects as value to a dart map
  static Map<String, List<PhotosAlbumAssetMutationResult>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosAlbumAssetMutationResult>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosAlbumAssetMutationResult.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'assetId',
    'status',
  };
}


enum PhotosAlbumAssetMutationResultStatusEnum {
  success._(r'success'),
  duplicate._(r'duplicate'),
  permissionDenied._(r'permission_denied'),
  notFound._(r'not_found'),
  invalid._(r'invalid'),
  failed._(r'failed'),
  ;

  /// Instantiate a new enum with the provided value.
  const PhotosAlbumAssetMutationResultStatusEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [PhotosAlbumAssetMutationResultStatusEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static PhotosAlbumAssetMutationResultStatusEnum? fromJson(dynamic value) => PhotosAlbumAssetMutationResultStatusEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [PhotosAlbumAssetMutationResultStatusEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<PhotosAlbumAssetMutationResultStatusEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumAssetMutationResultStatusEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumAssetMutationResultStatusEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [PhotosAlbumAssetMutationResultStatusEnum] to String,
/// and [decode] dynamic data back to [PhotosAlbumAssetMutationResultStatusEnum].
class PhotosAlbumAssetMutationResultStatusEnumTypeTransformer {
  factory PhotosAlbumAssetMutationResultStatusEnumTypeTransformer() => _instance ??= const PhotosAlbumAssetMutationResultStatusEnumTypeTransformer._();

  const PhotosAlbumAssetMutationResultStatusEnumTypeTransformer._();

  String encode(PhotosAlbumAssetMutationResultStatusEnum data) => data._value;

  /// Returns the instance of [PhotosAlbumAssetMutationResultStatusEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  PhotosAlbumAssetMutationResultStatusEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is PhotosAlbumAssetMutationResultStatusEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'success': return PhotosAlbumAssetMutationResultStatusEnum.success;
        case r'duplicate': return PhotosAlbumAssetMutationResultStatusEnum.duplicate;
        case r'permission_denied': return PhotosAlbumAssetMutationResultStatusEnum.permissionDenied;
        case r'not_found': return PhotosAlbumAssetMutationResultStatusEnum.notFound;
        case r'invalid': return PhotosAlbumAssetMutationResultStatusEnum.invalid;
        case r'failed': return PhotosAlbumAssetMutationResultStatusEnum.failed;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static PhotosAlbumAssetMutationResultStatusEnumTypeTransformer? _instance;
}



enum PhotosAlbumAssetMutationResultReasonEnum {
  duplicate._(r'duplicate'),
  noPermission._(r'no_permission'),
  notFound._(r'not_found'),
  unknown._(r'unknown'),
  validation._(r'validation'),
  ;

  /// Instantiate a new enum with the provided value.
  const PhotosAlbumAssetMutationResultReasonEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [PhotosAlbumAssetMutationResultReasonEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static PhotosAlbumAssetMutationResultReasonEnum? fromJson(dynamic value) => PhotosAlbumAssetMutationResultReasonEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [PhotosAlbumAssetMutationResultReasonEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<PhotosAlbumAssetMutationResultReasonEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumAssetMutationResultReasonEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumAssetMutationResultReasonEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [PhotosAlbumAssetMutationResultReasonEnum] to String,
/// and [decode] dynamic data back to [PhotosAlbumAssetMutationResultReasonEnum].
class PhotosAlbumAssetMutationResultReasonEnumTypeTransformer {
  factory PhotosAlbumAssetMutationResultReasonEnumTypeTransformer() => _instance ??= const PhotosAlbumAssetMutationResultReasonEnumTypeTransformer._();

  const PhotosAlbumAssetMutationResultReasonEnumTypeTransformer._();

  String encode(PhotosAlbumAssetMutationResultReasonEnum data) => data._value;

  /// Returns the instance of [PhotosAlbumAssetMutationResultReasonEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  PhotosAlbumAssetMutationResultReasonEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is PhotosAlbumAssetMutationResultReasonEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'duplicate': return PhotosAlbumAssetMutationResultReasonEnum.duplicate;
        case r'no_permission': return PhotosAlbumAssetMutationResultReasonEnum.noPermission;
        case r'not_found': return PhotosAlbumAssetMutationResultReasonEnum.notFound;
        case r'unknown': return PhotosAlbumAssetMutationResultReasonEnum.unknown;
        case r'validation': return PhotosAlbumAssetMutationResultReasonEnum.validation;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static PhotosAlbumAssetMutationResultReasonEnumTypeTransformer? _instance;
}
