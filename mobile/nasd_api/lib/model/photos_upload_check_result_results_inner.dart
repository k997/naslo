//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosUploadCheckResultResultsInner {
  /// Returns a new [PhotosUploadCheckResultResultsInner] instance.
  PhotosUploadCheckResultResultsInner({
    required this.id,
    required this.action,
    required this.duplicate,
    this.existingAssetId,
    this.isTrashed,
    this.reason,
  });

  /// 客户端回声键
  String id;

  /// 上游决策词(naslo-6xx.20 起如实透传)
  PhotosUploadCheckResultResultsInnerActionEnum action;

  /// reason==\"duplicate\" 的既存兼容词
  bool duplicate;

  /// 命中重复时的既有资产 id
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? existingAssetId;

  /// 既有资产是否在回收站
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? isTrashed;

  /// 上游 reject 理由词
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? reason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosUploadCheckResultResultsInner &&
    other.id == id &&
    other.action == action &&
    other.duplicate == duplicate &&
    other.existingAssetId == existingAssetId &&
    other.isTrashed == isTrashed &&
    other.reason == reason;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (action.hashCode) +
    (duplicate.hashCode) +
    (existingAssetId == null ? 0 : existingAssetId!.hashCode) +
    (isTrashed == null ? 0 : isTrashed!.hashCode) +
    (reason == null ? 0 : reason!.hashCode);

  @override
  String toString() => 'PhotosUploadCheckResultResultsInner[id=$id, action=$action, duplicate=$duplicate, existingAssetId=$existingAssetId, isTrashed=$isTrashed, reason=$reason]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'action'] = this.action;
      json[r'duplicate'] = this.duplicate;
    if (this.existingAssetId != null) {
      json[r'existingAssetId'] = this.existingAssetId;
    } else {
      json[r'existingAssetId'] = null;
    }
    if (this.isTrashed != null) {
      json[r'isTrashed'] = this.isTrashed;
    } else {
      json[r'isTrashed'] = null;
    }
    if (this.reason != null) {
      json[r'reason'] = this.reason;
    } else {
      json[r'reason'] = null;
    }
    return json;
  }

  /// Returns a new [PhotosUploadCheckResultResultsInner] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosUploadCheckResultResultsInner? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "PhotosUploadCheckResultResultsInner[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "PhotosUploadCheckResultResultsInner[id]" has a null value in JSON.');
        assert(json.containsKey(r'action'), 'Required key "PhotosUploadCheckResultResultsInner[action]" is missing from JSON.');
        assert(json[r'action'] != null, 'Required key "PhotosUploadCheckResultResultsInner[action]" has a null value in JSON.');
        assert(json.containsKey(r'duplicate'), 'Required key "PhotosUploadCheckResultResultsInner[duplicate]" is missing from JSON.');
        assert(json[r'duplicate'] != null, 'Required key "PhotosUploadCheckResultResultsInner[duplicate]" has a null value in JSON.');
        return true;
      }());

      return PhotosUploadCheckResultResultsInner(
        id: mapValueOfType<String>(json, r'id')!,
        action: PhotosUploadCheckResultResultsInnerActionEnum.fromJson(json[r'action'])!,
        duplicate: mapValueOfType<bool>(json, r'duplicate')!,
        existingAssetId: mapValueOfType<String>(json, r'existingAssetId'),
        isTrashed: mapValueOfType<bool>(json, r'isTrashed'),
        reason: mapValueOfType<String>(json, r'reason'),
      );
    }
    return null;
  }

  static List<PhotosUploadCheckResultResultsInner> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosUploadCheckResultResultsInner>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosUploadCheckResultResultsInner.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosUploadCheckResultResultsInner> mapFromJson(dynamic json) {
    final map = <String, PhotosUploadCheckResultResultsInner>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosUploadCheckResultResultsInner.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosUploadCheckResultResultsInner-objects as value to a dart map
  static Map<String, List<PhotosUploadCheckResultResultsInner>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosUploadCheckResultResultsInner>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosUploadCheckResultResultsInner.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'action',
    'duplicate',
  };
}

/// 上游决策词(naslo-6xx.20 起如实透传)
enum PhotosUploadCheckResultResultsInnerActionEnum {
  accept._(r'accept'),
  reject._(r'reject'),
  ;

  /// Instantiate a new enum with the provided value.
  const PhotosUploadCheckResultResultsInnerActionEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [PhotosUploadCheckResultResultsInnerActionEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static PhotosUploadCheckResultResultsInnerActionEnum? fromJson(dynamic value) => PhotosUploadCheckResultResultsInnerActionEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [PhotosUploadCheckResultResultsInnerActionEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<PhotosUploadCheckResultResultsInnerActionEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosUploadCheckResultResultsInnerActionEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosUploadCheckResultResultsInnerActionEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [PhotosUploadCheckResultResultsInnerActionEnum] to String,
/// and [decode] dynamic data back to [PhotosUploadCheckResultResultsInnerActionEnum].
class PhotosUploadCheckResultResultsInnerActionEnumTypeTransformer {
  factory PhotosUploadCheckResultResultsInnerActionEnumTypeTransformer() => _instance ??= const PhotosUploadCheckResultResultsInnerActionEnumTypeTransformer._();

  const PhotosUploadCheckResultResultsInnerActionEnumTypeTransformer._();

  String encode(PhotosUploadCheckResultResultsInnerActionEnum data) => data._value;

  /// Returns the instance of [PhotosUploadCheckResultResultsInnerActionEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  PhotosUploadCheckResultResultsInnerActionEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is PhotosUploadCheckResultResultsInnerActionEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'accept': return PhotosUploadCheckResultResultsInnerActionEnum.accept;
        case r'reject': return PhotosUploadCheckResultResultsInnerActionEnum.reject;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static PhotosUploadCheckResultResultsInnerActionEnumTypeTransformer? _instance;
}
