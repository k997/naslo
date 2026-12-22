//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesArchiveSubmission {
  /// Returns a new [FilesArchiveSubmission] instance.
  FilesArchiveSubmission({
    required this.uid,
    required this.operationId,
    required this.state,
    required this.progressDone,
    required this.progressTotal,
  });

  /// 不具备认证能力的归档资源定位符
  String uid;

  /// Operation UID;可通过操作面观察或取消
  String operationId;

  FilesArchiveSubmissionStateEnum state;

  int progressDone;

  int progressTotal;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesArchiveSubmission &&
    other.uid == uid &&
    other.operationId == operationId &&
    other.state == state &&
    other.progressDone == progressDone &&
    other.progressTotal == progressTotal;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (operationId.hashCode) +
    (state.hashCode) +
    (progressDone.hashCode) +
    (progressTotal.hashCode);

  @override
  String toString() => 'FilesArchiveSubmission[uid=$uid, operationId=$operationId, state=$state, progressDone=$progressDone, progressTotal=$progressTotal]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'operationId'] = this.operationId;
      json[r'state'] = this.state;
      json[r'progressDone'] = this.progressDone;
      json[r'progressTotal'] = this.progressTotal;
    return json;
  }

  /// Returns a new [FilesArchiveSubmission] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesArchiveSubmission? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "FilesArchiveSubmission[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "FilesArchiveSubmission[uid]" has a null value in JSON.');
        assert(json.containsKey(r'operationId'), 'Required key "FilesArchiveSubmission[operationId]" is missing from JSON.');
        assert(json[r'operationId'] != null, 'Required key "FilesArchiveSubmission[operationId]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "FilesArchiveSubmission[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "FilesArchiveSubmission[state]" has a null value in JSON.');
        assert(json.containsKey(r'progressDone'), 'Required key "FilesArchiveSubmission[progressDone]" is missing from JSON.');
        assert(json[r'progressDone'] != null, 'Required key "FilesArchiveSubmission[progressDone]" has a null value in JSON.');
        assert(json.containsKey(r'progressTotal'), 'Required key "FilesArchiveSubmission[progressTotal]" is missing from JSON.');
        assert(json[r'progressTotal'] != null, 'Required key "FilesArchiveSubmission[progressTotal]" has a null value in JSON.');
        return true;
      }());

      return FilesArchiveSubmission(
        uid: mapValueOfType<String>(json, r'uid')!,
        operationId: mapValueOfType<String>(json, r'operationId')!,
        state: FilesArchiveSubmissionStateEnum.fromJson(json[r'state'])!,
        progressDone: mapValueOfType<int>(json, r'progressDone')!,
        progressTotal: mapValueOfType<int>(json, r'progressTotal')!,
      );
    }
    return null;
  }

  static List<FilesArchiveSubmission> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesArchiveSubmission>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesArchiveSubmission.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesArchiveSubmission> mapFromJson(dynamic json) {
    final map = <String, FilesArchiveSubmission>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesArchiveSubmission.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesArchiveSubmission-objects as value to a dart map
  static Map<String, List<FilesArchiveSubmission>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesArchiveSubmission>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesArchiveSubmission.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'operationId',
    'state',
    'progressDone',
    'progressTotal',
  };
}


enum FilesArchiveSubmissionStateEnum {
  queued._(r'queued'),
  running._(r'running'),
  succeeded._(r'succeeded'),
  failed._(r'failed'),
  cancelled._(r'cancelled'),
  interrupted._(r'interrupted'),
  ;

  /// Instantiate a new enum with the provided value.
  const FilesArchiveSubmissionStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [FilesArchiveSubmissionStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static FilesArchiveSubmissionStateEnum? fromJson(dynamic value) => FilesArchiveSubmissionStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [FilesArchiveSubmissionStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<FilesArchiveSubmissionStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesArchiveSubmissionStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesArchiveSubmissionStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [FilesArchiveSubmissionStateEnum] to String,
/// and [decode] dynamic data back to [FilesArchiveSubmissionStateEnum].
class FilesArchiveSubmissionStateEnumTypeTransformer {
  factory FilesArchiveSubmissionStateEnumTypeTransformer() => _instance ??= const FilesArchiveSubmissionStateEnumTypeTransformer._();

  const FilesArchiveSubmissionStateEnumTypeTransformer._();

  String encode(FilesArchiveSubmissionStateEnum data) => data._value;

  /// Returns the instance of [FilesArchiveSubmissionStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  FilesArchiveSubmissionStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is FilesArchiveSubmissionStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'queued': return FilesArchiveSubmissionStateEnum.queued;
        case r'running': return FilesArchiveSubmissionStateEnum.running;
        case r'succeeded': return FilesArchiveSubmissionStateEnum.succeeded;
        case r'failed': return FilesArchiveSubmissionStateEnum.failed;
        case r'cancelled': return FilesArchiveSubmissionStateEnum.cancelled;
        case r'interrupted': return FilesArchiveSubmissionStateEnum.interrupted;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static FilesArchiveSubmissionStateEnumTypeTransformer? _instance;
}
