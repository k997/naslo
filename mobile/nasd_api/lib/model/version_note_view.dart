//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class VersionNoteView {
  /// Returns a new [VersionNoteView] instance.
  VersionNoteView({
    required this.ref,
    required this.reason,
  });

  String ref;

  /// 披露性非条目的 typed 词
  VersionNoteViewReasonEnum reason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is VersionNoteView &&
    other.ref == ref &&
    other.reason == reason;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (ref.hashCode) +
    (reason.hashCode);

  @override
  String toString() => 'VersionNoteView[ref=$ref, reason=$reason]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'ref'] = this.ref;
      json[r'reason'] = this.reason;
    return json;
  }

  /// Returns a new [VersionNoteView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static VersionNoteView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'ref'), 'Required key "VersionNoteView[ref]" is missing from JSON.');
        assert(json[r'ref'] != null, 'Required key "VersionNoteView[ref]" has a null value in JSON.');
        assert(json.containsKey(r'reason'), 'Required key "VersionNoteView[reason]" is missing from JSON.');
        assert(json[r'reason'] != null, 'Required key "VersionNoteView[reason]" has a null value in JSON.');
        return true;
      }());

      return VersionNoteView(
        ref: mapValueOfType<String>(json, r'ref')!,
        reason: VersionNoteViewReasonEnum.fromJson(json[r'reason'])!,
      );
    }
    return null;
  }

  static List<VersionNoteView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <VersionNoteView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = VersionNoteView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, VersionNoteView> mapFromJson(dynamic json) {
    final map = <String, VersionNoteView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = VersionNoteView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of VersionNoteView-objects as value to a dart map
  static Map<String, List<VersionNoteView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<VersionNoteView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = VersionNoteView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'ref',
    'reason',
  };
}

/// 披露性非条目的 typed 词
enum VersionNoteViewReasonEnum {
  POINT_REMOVED._(r'POINT_REMOVED'),
  POINT_MISSING._(r'POINT_MISSING'),
  POINT_DAMAGED._(r'POINT_DAMAGED'),
  ANCHOR_DRIFT._(r'ANCHOR_DRIFT'),
  ;

  /// Instantiate a new enum with the provided value.
  const VersionNoteViewReasonEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [VersionNoteViewReasonEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static VersionNoteViewReasonEnum? fromJson(dynamic value) => VersionNoteViewReasonEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [VersionNoteViewReasonEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<VersionNoteViewReasonEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <VersionNoteViewReasonEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = VersionNoteViewReasonEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [VersionNoteViewReasonEnum] to String,
/// and [decode] dynamic data back to [VersionNoteViewReasonEnum].
class VersionNoteViewReasonEnumTypeTransformer {
  factory VersionNoteViewReasonEnumTypeTransformer() => _instance ??= const VersionNoteViewReasonEnumTypeTransformer._();

  const VersionNoteViewReasonEnumTypeTransformer._();

  String encode(VersionNoteViewReasonEnum data) => data._value;

  /// Returns the instance of [VersionNoteViewReasonEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  VersionNoteViewReasonEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is VersionNoteViewReasonEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'POINT_REMOVED': return VersionNoteViewReasonEnum.POINT_REMOVED;
        case r'POINT_MISSING': return VersionNoteViewReasonEnum.POINT_MISSING;
        case r'POINT_DAMAGED': return VersionNoteViewReasonEnum.POINT_DAMAGED;
        case r'ANCHOR_DRIFT': return VersionNoteViewReasonEnum.ANCHOR_DRIFT;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static VersionNoteViewReasonEnumTypeTransformer? _instance;
}
