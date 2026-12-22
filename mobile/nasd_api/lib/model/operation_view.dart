//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OperationView {
  /// Returns a new [OperationView] instance.
  OperationView({
    required this.uid,
    required this.kind,
    required this.target,
    required this.state,
    required this.danger,
    required this.confirm,
    required this.progressDone,
    required this.progressTotal,
    this.result,
    this.errorMessage,
    required this.createdAt,
    this.startedAt,
    this.finishedAt,
    required this.updatedAt,
  });

  String uid;

  String kind;

  String target;

  OperationViewStateEnum state;

  OperationViewDangerEnum danger;

  OperationViewConfirmEnum confirm;

  int progressDone;

  int progressTotal;

  /// result_json 逐字(终态前省略)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? result;

  /// 原文透传,不折叠不改写
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? errorMessage;

  String createdAt;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? startedAt;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? finishedAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OperationView &&
    other.uid == uid &&
    other.kind == kind &&
    other.target == target &&
    other.state == state &&
    other.danger == danger &&
    other.confirm == confirm &&
    other.progressDone == progressDone &&
    other.progressTotal == progressTotal &&
    other.result == result &&
    other.errorMessage == errorMessage &&
    other.createdAt == createdAt &&
    other.startedAt == startedAt &&
    other.finishedAt == finishedAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (kind.hashCode) +
    (target.hashCode) +
    (state.hashCode) +
    (danger.hashCode) +
    (confirm.hashCode) +
    (progressDone.hashCode) +
    (progressTotal.hashCode) +
    (result == null ? 0 : result!.hashCode) +
    (errorMessage == null ? 0 : errorMessage!.hashCode) +
    (createdAt.hashCode) +
    (startedAt == null ? 0 : startedAt!.hashCode) +
    (finishedAt == null ? 0 : finishedAt!.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'OperationView[uid=$uid, kind=$kind, target=$target, state=$state, danger=$danger, confirm=$confirm, progressDone=$progressDone, progressTotal=$progressTotal, result=$result, errorMessage=$errorMessage, createdAt=$createdAt, startedAt=$startedAt, finishedAt=$finishedAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'kind'] = this.kind;
      json[r'target'] = this.target;
      json[r'state'] = this.state;
      json[r'danger'] = this.danger;
      json[r'confirm'] = this.confirm;
      json[r'progressDone'] = this.progressDone;
      json[r'progressTotal'] = this.progressTotal;
    if (this.result != null) {
      json[r'result'] = this.result;
    } else {
      json[r'result'] = null;
    }
    if (this.errorMessage != null) {
      json[r'errorMessage'] = this.errorMessage;
    } else {
      json[r'errorMessage'] = null;
    }
      json[r'createdAt'] = this.createdAt;
    if (this.startedAt != null) {
      json[r'startedAt'] = this.startedAt;
    } else {
      json[r'startedAt'] = null;
    }
    if (this.finishedAt != null) {
      json[r'finishedAt'] = this.finishedAt;
    } else {
      json[r'finishedAt'] = null;
    }
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [OperationView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OperationView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "OperationView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "OperationView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "OperationView[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "OperationView[kind]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "OperationView[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "OperationView[target]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "OperationView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "OperationView[state]" has a null value in JSON.');
        assert(json.containsKey(r'danger'), 'Required key "OperationView[danger]" is missing from JSON.');
        assert(json[r'danger'] != null, 'Required key "OperationView[danger]" has a null value in JSON.');
        assert(json.containsKey(r'confirm'), 'Required key "OperationView[confirm]" is missing from JSON.');
        assert(json[r'confirm'] != null, 'Required key "OperationView[confirm]" has a null value in JSON.');
        assert(json.containsKey(r'progressDone'), 'Required key "OperationView[progressDone]" is missing from JSON.');
        assert(json[r'progressDone'] != null, 'Required key "OperationView[progressDone]" has a null value in JSON.');
        assert(json.containsKey(r'progressTotal'), 'Required key "OperationView[progressTotal]" is missing from JSON.');
        assert(json[r'progressTotal'] != null, 'Required key "OperationView[progressTotal]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "OperationView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "OperationView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "OperationView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "OperationView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return OperationView(
        uid: mapValueOfType<String>(json, r'uid')!,
        kind: mapValueOfType<String>(json, r'kind')!,
        target: mapValueOfType<String>(json, r'target')!,
        state: OperationViewStateEnum.fromJson(json[r'state'])!,
        danger: OperationViewDangerEnum.fromJson(json[r'danger'])!,
        confirm: OperationViewConfirmEnum.fromJson(json[r'confirm'])!,
        progressDone: mapValueOfType<int>(json, r'progressDone')!,
        progressTotal: mapValueOfType<int>(json, r'progressTotal')!,
        result: mapValueOfType<String>(json, r'result'),
        errorMessage: mapValueOfType<String>(json, r'errorMessage'),
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        startedAt: mapValueOfType<String>(json, r'startedAt'),
        finishedAt: mapValueOfType<String>(json, r'finishedAt'),
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<OperationView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OperationView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OperationView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OperationView> mapFromJson(dynamic json) {
    final map = <String, OperationView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OperationView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OperationView-objects as value to a dart map
  static Map<String, List<OperationView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OperationView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OperationView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'kind',
    'target',
    'state',
    'danger',
    'confirm',
    'progressDone',
    'progressTotal',
    'createdAt',
    'updatedAt',
  };
}


enum OperationViewStateEnum {
  queued._(r'queued'),
  running._(r'running'),
  succeeded._(r'succeeded'),
  failed._(r'failed'),
  cancelled._(r'cancelled'),
  interrupted._(r'interrupted'),
  ;

  /// Instantiate a new enum with the provided value.
  const OperationViewStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [OperationViewStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static OperationViewStateEnum? fromJson(dynamic value) => OperationViewStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [OperationViewStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<OperationViewStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OperationViewStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OperationViewStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [OperationViewStateEnum] to String,
/// and [decode] dynamic data back to [OperationViewStateEnum].
class OperationViewStateEnumTypeTransformer {
  factory OperationViewStateEnumTypeTransformer() => _instance ??= const OperationViewStateEnumTypeTransformer._();

  const OperationViewStateEnumTypeTransformer._();

  String encode(OperationViewStateEnum data) => data._value;

  /// Returns the instance of [OperationViewStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  OperationViewStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is OperationViewStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'queued': return OperationViewStateEnum.queued;
        case r'running': return OperationViewStateEnum.running;
        case r'succeeded': return OperationViewStateEnum.succeeded;
        case r'failed': return OperationViewStateEnum.failed;
        case r'cancelled': return OperationViewStateEnum.cancelled;
        case r'interrupted': return OperationViewStateEnum.interrupted;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static OperationViewStateEnumTypeTransformer? _instance;
}



enum OperationViewDangerEnum {
  NORMAL._(r'NORMAL'),
  DANGEROUS._(r'DANGEROUS'),
  ;

  /// Instantiate a new enum with the provided value.
  const OperationViewDangerEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [OperationViewDangerEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static OperationViewDangerEnum? fromJson(dynamic value) => OperationViewDangerEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [OperationViewDangerEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<OperationViewDangerEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OperationViewDangerEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OperationViewDangerEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [OperationViewDangerEnum] to String,
/// and [decode] dynamic data back to [OperationViewDangerEnum].
class OperationViewDangerEnumTypeTransformer {
  factory OperationViewDangerEnumTypeTransformer() => _instance ??= const OperationViewDangerEnumTypeTransformer._();

  const OperationViewDangerEnumTypeTransformer._();

  String encode(OperationViewDangerEnum data) => data._value;

  /// Returns the instance of [OperationViewDangerEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  OperationViewDangerEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is OperationViewDangerEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'NORMAL': return OperationViewDangerEnum.NORMAL;
        case r'DANGEROUS': return OperationViewDangerEnum.DANGEROUS;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static OperationViewDangerEnumTypeTransformer? _instance;
}



enum OperationViewConfirmEnum {
  NOT_REQUIRED._(r'NOT_REQUIRED'),
  PENDING._(r'PENDING'),
  CONFIRMED._(r'CONFIRMED'),
  ;

  /// Instantiate a new enum with the provided value.
  const OperationViewConfirmEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [OperationViewConfirmEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static OperationViewConfirmEnum? fromJson(dynamic value) => OperationViewConfirmEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [OperationViewConfirmEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<OperationViewConfirmEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OperationViewConfirmEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OperationViewConfirmEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [OperationViewConfirmEnum] to String,
/// and [decode] dynamic data back to [OperationViewConfirmEnum].
class OperationViewConfirmEnumTypeTransformer {
  factory OperationViewConfirmEnumTypeTransformer() => _instance ??= const OperationViewConfirmEnumTypeTransformer._();

  const OperationViewConfirmEnumTypeTransformer._();

  String encode(OperationViewConfirmEnum data) => data._value;

  /// Returns the instance of [OperationViewConfirmEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  OperationViewConfirmEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is OperationViewConfirmEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'NOT_REQUIRED': return OperationViewConfirmEnum.NOT_REQUIRED;
        case r'PENDING': return OperationViewConfirmEnum.PENDING;
        case r'CONFIRMED': return OperationViewConfirmEnum.CONFIRMED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static OperationViewConfirmEnumTypeTransformer? _instance;
}
