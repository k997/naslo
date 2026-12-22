//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NativeServiceControl {
  /// Returns a new [NativeServiceControl] instance.
  NativeServiceControl({
    required this.uid,
    required this.unit,
    required this.verb,
    required this.state,
    required this.activeWord,
    required this.activeKnown,
    this.detail,
  });

  String uid;

  String unit;

  NativeServiceControlVerbEnum verb;

  NativeServiceControlStateEnum state;

  /// 结算读回的 is-active 词(通道缺席时空)
  String activeWord;

  bool activeKnown;

  /// helper 腿的如实细节(失败终态/结果不明原因;空 = 结算观察独立成立)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NativeServiceControl &&
    other.uid == uid &&
    other.unit == unit &&
    other.verb == verb &&
    other.state == state &&
    other.activeWord == activeWord &&
    other.activeKnown == activeKnown &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (unit.hashCode) +
    (verb.hashCode) +
    (state.hashCode) +
    (activeWord.hashCode) +
    (activeKnown.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'NativeServiceControl[uid=$uid, unit=$unit, verb=$verb, state=$state, activeWord=$activeWord, activeKnown=$activeKnown, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'unit'] = this.unit;
      json[r'verb'] = this.verb;
      json[r'state'] = this.state;
      json[r'activeWord'] = this.activeWord;
      json[r'activeKnown'] = this.activeKnown;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [NativeServiceControl] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NativeServiceControl? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "NativeServiceControl[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "NativeServiceControl[uid]" has a null value in JSON.');
        assert(json.containsKey(r'unit'), 'Required key "NativeServiceControl[unit]" is missing from JSON.');
        assert(json[r'unit'] != null, 'Required key "NativeServiceControl[unit]" has a null value in JSON.');
        assert(json.containsKey(r'verb'), 'Required key "NativeServiceControl[verb]" is missing from JSON.');
        assert(json[r'verb'] != null, 'Required key "NativeServiceControl[verb]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "NativeServiceControl[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "NativeServiceControl[state]" has a null value in JSON.');
        assert(json.containsKey(r'activeWord'), 'Required key "NativeServiceControl[activeWord]" is missing from JSON.');
        assert(json[r'activeWord'] != null, 'Required key "NativeServiceControl[activeWord]" has a null value in JSON.');
        assert(json.containsKey(r'activeKnown'), 'Required key "NativeServiceControl[activeKnown]" is missing from JSON.');
        assert(json[r'activeKnown'] != null, 'Required key "NativeServiceControl[activeKnown]" has a null value in JSON.');
        return true;
      }());

      return NativeServiceControl(
        uid: mapValueOfType<String>(json, r'uid')!,
        unit: mapValueOfType<String>(json, r'unit')!,
        verb: NativeServiceControlVerbEnum.fromJson(json[r'verb'])!,
        state: NativeServiceControlStateEnum.fromJson(json[r'state'])!,
        activeWord: mapValueOfType<String>(json, r'activeWord')!,
        activeKnown: mapValueOfType<bool>(json, r'activeKnown')!,
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<NativeServiceControl> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceControl>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceControl.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NativeServiceControl> mapFromJson(dynamic json) {
    final map = <String, NativeServiceControl>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NativeServiceControl.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NativeServiceControl-objects as value to a dart map
  static Map<String, List<NativeServiceControl>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NativeServiceControl>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NativeServiceControl.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'unit',
    'verb',
    'state',
    'activeWord',
    'activeKnown',
  };
}


enum NativeServiceControlVerbEnum {
  start._(r'start'),
  stop._(r'stop'),
  ;

  /// Instantiate a new enum with the provided value.
  const NativeServiceControlVerbEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NativeServiceControlVerbEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NativeServiceControlVerbEnum? fromJson(dynamic value) => NativeServiceControlVerbEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NativeServiceControlVerbEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NativeServiceControlVerbEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceControlVerbEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceControlVerbEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NativeServiceControlVerbEnum] to String,
/// and [decode] dynamic data back to [NativeServiceControlVerbEnum].
class NativeServiceControlVerbEnumTypeTransformer {
  factory NativeServiceControlVerbEnumTypeTransformer() => _instance ??= const NativeServiceControlVerbEnumTypeTransformer._();

  const NativeServiceControlVerbEnumTypeTransformer._();

  String encode(NativeServiceControlVerbEnum data) => data._value;

  /// Returns the instance of [NativeServiceControlVerbEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NativeServiceControlVerbEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NativeServiceControlVerbEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'start': return NativeServiceControlVerbEnum.start;
        case r'stop': return NativeServiceControlVerbEnum.stop;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NativeServiceControlVerbEnumTypeTransformer? _instance;
}



enum NativeServiceControlStateEnum {
  succeeded._(r'Succeeded'),
  failed._(r'Failed'),
  unknown._(r'Unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const NativeServiceControlStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NativeServiceControlStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NativeServiceControlStateEnum? fromJson(dynamic value) => NativeServiceControlStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NativeServiceControlStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NativeServiceControlStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceControlStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceControlStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NativeServiceControlStateEnum] to String,
/// and [decode] dynamic data back to [NativeServiceControlStateEnum].
class NativeServiceControlStateEnumTypeTransformer {
  factory NativeServiceControlStateEnumTypeTransformer() => _instance ??= const NativeServiceControlStateEnumTypeTransformer._();

  const NativeServiceControlStateEnumTypeTransformer._();

  String encode(NativeServiceControlStateEnum data) => data._value;

  /// Returns the instance of [NativeServiceControlStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NativeServiceControlStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NativeServiceControlStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Succeeded': return NativeServiceControlStateEnum.succeeded;
        case r'Failed': return NativeServiceControlStateEnum.failed;
        case r'Unknown': return NativeServiceControlStateEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NativeServiceControlStateEnumTypeTransformer? _instance;
}
