//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class UploadSessionView {
  /// Returns a new [UploadSessionView] instance.
  UploadSessionView({
    required this.uid,
    required this.path,
    required this.totalSize,
    required this.state,
    required this.frontier,
    required this.revision,
    this.targetPath,
    this.lastCode,
    this.lastReason,
  });

  String uid;

  String path;

  int totalSize;

  UploadSessionViewStateEnum state;

  /// 服务端持久 frontier(续传唯一权威)
  int frontier;

  int revision;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? targetPath;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? lastCode;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? lastReason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is UploadSessionView &&
    other.uid == uid &&
    other.path == path &&
    other.totalSize == totalSize &&
    other.state == state &&
    other.frontier == frontier &&
    other.revision == revision &&
    other.targetPath == targetPath &&
    other.lastCode == lastCode &&
    other.lastReason == lastReason;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (path.hashCode) +
    (totalSize.hashCode) +
    (state.hashCode) +
    (frontier.hashCode) +
    (revision.hashCode) +
    (targetPath == null ? 0 : targetPath!.hashCode) +
    (lastCode == null ? 0 : lastCode!.hashCode) +
    (lastReason == null ? 0 : lastReason!.hashCode);

  @override
  String toString() => 'UploadSessionView[uid=$uid, path=$path, totalSize=$totalSize, state=$state, frontier=$frontier, revision=$revision, targetPath=$targetPath, lastCode=$lastCode, lastReason=$lastReason]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'path'] = this.path;
      json[r'totalSize'] = this.totalSize;
      json[r'state'] = this.state;
      json[r'frontier'] = this.frontier;
      json[r'revision'] = this.revision;
    if (this.targetPath != null) {
      json[r'targetPath'] = this.targetPath;
    } else {
      json[r'targetPath'] = null;
    }
    if (this.lastCode != null) {
      json[r'lastCode'] = this.lastCode;
    } else {
      json[r'lastCode'] = null;
    }
    if (this.lastReason != null) {
      json[r'lastReason'] = this.lastReason;
    } else {
      json[r'lastReason'] = null;
    }
    return json;
  }

  /// Returns a new [UploadSessionView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static UploadSessionView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "UploadSessionView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "UploadSessionView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "UploadSessionView[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "UploadSessionView[path]" has a null value in JSON.');
        assert(json.containsKey(r'totalSize'), 'Required key "UploadSessionView[totalSize]" is missing from JSON.');
        assert(json[r'totalSize'] != null, 'Required key "UploadSessionView[totalSize]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "UploadSessionView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "UploadSessionView[state]" has a null value in JSON.');
        assert(json.containsKey(r'frontier'), 'Required key "UploadSessionView[frontier]" is missing from JSON.');
        assert(json[r'frontier'] != null, 'Required key "UploadSessionView[frontier]" has a null value in JSON.');
        assert(json.containsKey(r'revision'), 'Required key "UploadSessionView[revision]" is missing from JSON.');
        assert(json[r'revision'] != null, 'Required key "UploadSessionView[revision]" has a null value in JSON.');
        return true;
      }());

      return UploadSessionView(
        uid: mapValueOfType<String>(json, r'uid')!,
        path: mapValueOfType<String>(json, r'path')!,
        totalSize: mapValueOfType<int>(json, r'totalSize')!,
        state: UploadSessionViewStateEnum.fromJson(json[r'state'])!,
        frontier: mapValueOfType<int>(json, r'frontier')!,
        revision: mapValueOfType<int>(json, r'revision')!,
        targetPath: mapValueOfType<String>(json, r'targetPath'),
        lastCode: mapValueOfType<String>(json, r'lastCode'),
        lastReason: mapValueOfType<String>(json, r'lastReason'),
      );
    }
    return null;
  }

  static List<UploadSessionView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UploadSessionView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UploadSessionView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, UploadSessionView> mapFromJson(dynamic json) {
    final map = <String, UploadSessionView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = UploadSessionView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of UploadSessionView-objects as value to a dart map
  static Map<String, List<UploadSessionView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<UploadSessionView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = UploadSessionView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'path',
    'totalSize',
    'state',
    'frontier',
    'revision',
  };
}


enum UploadSessionViewStateEnum {
  PENDING._(r'PENDING'),
  ACTIVE._(r'ACTIVE'),
  COMMITTED._(r'COMMITTED'),
  COMMIT_UNCERTAIN._(r'COMMIT_UNCERTAIN'),
  ABORTED._(r'ABORTED'),
  ;

  /// Instantiate a new enum with the provided value.
  const UploadSessionViewStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [UploadSessionViewStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static UploadSessionViewStateEnum? fromJson(dynamic value) => UploadSessionViewStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [UploadSessionViewStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<UploadSessionViewStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UploadSessionViewStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UploadSessionViewStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [UploadSessionViewStateEnum] to String,
/// and [decode] dynamic data back to [UploadSessionViewStateEnum].
class UploadSessionViewStateEnumTypeTransformer {
  factory UploadSessionViewStateEnumTypeTransformer() => _instance ??= const UploadSessionViewStateEnumTypeTransformer._();

  const UploadSessionViewStateEnumTypeTransformer._();

  String encode(UploadSessionViewStateEnum data) => data._value;

  /// Returns the instance of [UploadSessionViewStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  UploadSessionViewStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is UploadSessionViewStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'PENDING': return UploadSessionViewStateEnum.PENDING;
        case r'ACTIVE': return UploadSessionViewStateEnum.ACTIVE;
        case r'COMMITTED': return UploadSessionViewStateEnum.COMMITTED;
        case r'COMMIT_UNCERTAIN': return UploadSessionViewStateEnum.COMMIT_UNCERTAIN;
        case r'ABORTED': return UploadSessionViewStateEnum.ABORTED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static UploadSessionViewStateEnumTypeTransformer? _instance;
}
