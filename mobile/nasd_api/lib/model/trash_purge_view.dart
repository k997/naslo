//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class TrashPurgeView {
  /// Returns a new [TrashPurgeView] instance.
  TrashPurgeView({
    required this.uid,
    required this.kind,
    required this.target,
    required this.state,
    required this.danger,
    required this.confirm,
    this.errorMessage,
    this.result,
  });

  String uid;

  String kind;

  String target;

  /// queued/running/succeeded/failed/cancelled/interrupted
  String state;

  String danger;

  TrashPurgeViewConfirmEnum confirm;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? errorMessage;

  /// result_json 逐字(终态前省略)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? result;

  @override
  bool operator ==(Object other) => identical(this, other) || other is TrashPurgeView &&
    other.uid == uid &&
    other.kind == kind &&
    other.target == target &&
    other.state == state &&
    other.danger == danger &&
    other.confirm == confirm &&
    other.errorMessage == errorMessage &&
    other.result == result;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (kind.hashCode) +
    (target.hashCode) +
    (state.hashCode) +
    (danger.hashCode) +
    (confirm.hashCode) +
    (errorMessage == null ? 0 : errorMessage!.hashCode) +
    (result == null ? 0 : result!.hashCode);

  @override
  String toString() => 'TrashPurgeView[uid=$uid, kind=$kind, target=$target, state=$state, danger=$danger, confirm=$confirm, errorMessage=$errorMessage, result=$result]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'kind'] = this.kind;
      json[r'target'] = this.target;
      json[r'state'] = this.state;
      json[r'danger'] = this.danger;
      json[r'confirm'] = this.confirm;
    if (this.errorMessage != null) {
      json[r'errorMessage'] = this.errorMessage;
    } else {
      json[r'errorMessage'] = null;
    }
    if (this.result != null) {
      json[r'result'] = this.result;
    } else {
      json[r'result'] = null;
    }
    return json;
  }

  /// Returns a new [TrashPurgeView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static TrashPurgeView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "TrashPurgeView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "TrashPurgeView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "TrashPurgeView[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "TrashPurgeView[kind]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "TrashPurgeView[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "TrashPurgeView[target]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "TrashPurgeView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "TrashPurgeView[state]" has a null value in JSON.');
        assert(json.containsKey(r'danger'), 'Required key "TrashPurgeView[danger]" is missing from JSON.');
        assert(json[r'danger'] != null, 'Required key "TrashPurgeView[danger]" has a null value in JSON.');
        assert(json.containsKey(r'confirm'), 'Required key "TrashPurgeView[confirm]" is missing from JSON.');
        assert(json[r'confirm'] != null, 'Required key "TrashPurgeView[confirm]" has a null value in JSON.');
        return true;
      }());

      return TrashPurgeView(
        uid: mapValueOfType<String>(json, r'uid')!,
        kind: mapValueOfType<String>(json, r'kind')!,
        target: mapValueOfType<String>(json, r'target')!,
        state: mapValueOfType<String>(json, r'state')!,
        danger: mapValueOfType<String>(json, r'danger')!,
        confirm: TrashPurgeViewConfirmEnum.fromJson(json[r'confirm'])!,
        errorMessage: mapValueOfType<String>(json, r'errorMessage'),
        result: mapValueOfType<String>(json, r'result'),
      );
    }
    return null;
  }

  static List<TrashPurgeView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TrashPurgeView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TrashPurgeView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, TrashPurgeView> mapFromJson(dynamic json) {
    final map = <String, TrashPurgeView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = TrashPurgeView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of TrashPurgeView-objects as value to a dart map
  static Map<String, List<TrashPurgeView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<TrashPurgeView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = TrashPurgeView.listFromJson(entry.value, growable: growable,);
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
  };
}


enum TrashPurgeViewConfirmEnum {
  NOT_REQUIRED._(r'NOT_REQUIRED'),
  PENDING._(r'PENDING'),
  CONFIRMED._(r'CONFIRMED'),
  ;

  /// Instantiate a new enum with the provided value.
  const TrashPurgeViewConfirmEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [TrashPurgeViewConfirmEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static TrashPurgeViewConfirmEnum? fromJson(dynamic value) => TrashPurgeViewConfirmEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [TrashPurgeViewConfirmEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<TrashPurgeViewConfirmEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TrashPurgeViewConfirmEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TrashPurgeViewConfirmEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [TrashPurgeViewConfirmEnum] to String,
/// and [decode] dynamic data back to [TrashPurgeViewConfirmEnum].
class TrashPurgeViewConfirmEnumTypeTransformer {
  factory TrashPurgeViewConfirmEnumTypeTransformer() => _instance ??= const TrashPurgeViewConfirmEnumTypeTransformer._();

  const TrashPurgeViewConfirmEnumTypeTransformer._();

  String encode(TrashPurgeViewConfirmEnum data) => data._value;

  /// Returns the instance of [TrashPurgeViewConfirmEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  TrashPurgeViewConfirmEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is TrashPurgeViewConfirmEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'NOT_REQUIRED': return TrashPurgeViewConfirmEnum.NOT_REQUIRED;
        case r'PENDING': return TrashPurgeViewConfirmEnum.PENDING;
        case r'CONFIRMED': return TrashPurgeViewConfirmEnum.CONFIRMED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static TrashPurgeViewConfirmEnumTypeTransformer? _instance;
}
