//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageScanView {
  /// Returns a new [StorageScanView] instance.
  StorageScanView({
    required this.scanId,
    required this.bootId,
    required this.coverage,
    required this.fresh,
    required this.startedAt,
    required this.collectedAt,
    required this.committedAt,
    this.sourceErrs = const [],
  });

  String scanId;

  String bootId;

  StorageScanViewCoverageEnum coverage;

  bool fresh;

  String startedAt;

  String collectedAt;

  String committedAt;

  List<String> sourceErrs;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageScanView &&
    other.scanId == scanId &&
    other.bootId == bootId &&
    other.coverage == coverage &&
    other.fresh == fresh &&
    other.startedAt == startedAt &&
    other.collectedAt == collectedAt &&
    other.committedAt == committedAt &&
    _deepEquality.equals(other.sourceErrs, sourceErrs);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (scanId.hashCode) +
    (bootId.hashCode) +
    (coverage.hashCode) +
    (fresh.hashCode) +
    (startedAt.hashCode) +
    (collectedAt.hashCode) +
    (committedAt.hashCode) +
    (sourceErrs.hashCode);

  @override
  String toString() => 'StorageScanView[scanId=$scanId, bootId=$bootId, coverage=$coverage, fresh=$fresh, startedAt=$startedAt, collectedAt=$collectedAt, committedAt=$committedAt, sourceErrs=$sourceErrs]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'scanId'] = this.scanId;
      json[r'bootId'] = this.bootId;
      json[r'coverage'] = this.coverage;
      json[r'fresh'] = this.fresh;
      json[r'startedAt'] = this.startedAt;
      json[r'collectedAt'] = this.collectedAt;
      json[r'committedAt'] = this.committedAt;
      json[r'sourceErrs'] = this.sourceErrs;
    return json;
  }

  /// Returns a new [StorageScanView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageScanView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'scanId'), 'Required key "StorageScanView[scanId]" is missing from JSON.');
        assert(json[r'scanId'] != null, 'Required key "StorageScanView[scanId]" has a null value in JSON.');
        assert(json.containsKey(r'bootId'), 'Required key "StorageScanView[bootId]" is missing from JSON.');
        assert(json[r'bootId'] != null, 'Required key "StorageScanView[bootId]" has a null value in JSON.');
        assert(json.containsKey(r'coverage'), 'Required key "StorageScanView[coverage]" is missing from JSON.');
        assert(json[r'coverage'] != null, 'Required key "StorageScanView[coverage]" has a null value in JSON.');
        assert(json.containsKey(r'fresh'), 'Required key "StorageScanView[fresh]" is missing from JSON.');
        assert(json[r'fresh'] != null, 'Required key "StorageScanView[fresh]" has a null value in JSON.');
        assert(json.containsKey(r'startedAt'), 'Required key "StorageScanView[startedAt]" is missing from JSON.');
        assert(json[r'startedAt'] != null, 'Required key "StorageScanView[startedAt]" has a null value in JSON.');
        assert(json.containsKey(r'collectedAt'), 'Required key "StorageScanView[collectedAt]" is missing from JSON.');
        assert(json[r'collectedAt'] != null, 'Required key "StorageScanView[collectedAt]" has a null value in JSON.');
        assert(json.containsKey(r'committedAt'), 'Required key "StorageScanView[committedAt]" is missing from JSON.');
        assert(json[r'committedAt'] != null, 'Required key "StorageScanView[committedAt]" has a null value in JSON.');
        return true;
      }());

      return StorageScanView(
        scanId: mapValueOfType<String>(json, r'scanId')!,
        bootId: mapValueOfType<String>(json, r'bootId')!,
        coverage: StorageScanViewCoverageEnum.fromJson(json[r'coverage'])!,
        fresh: mapValueOfType<bool>(json, r'fresh')!,
        startedAt: mapValueOfType<String>(json, r'startedAt')!,
        collectedAt: mapValueOfType<String>(json, r'collectedAt')!,
        committedAt: mapValueOfType<String>(json, r'committedAt')!,
        sourceErrs: json[r'sourceErrs'] is Iterable
            ? (json[r'sourceErrs'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<StorageScanView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageScanView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageScanView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageScanView> mapFromJson(dynamic json) {
    final map = <String, StorageScanView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageScanView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageScanView-objects as value to a dart map
  static Map<String, List<StorageScanView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageScanView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageScanView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'scanId',
    'bootId',
    'coverage',
    'fresh',
    'startedAt',
    'collectedAt',
    'committedAt',
  };
}


enum StorageScanViewCoverageEnum {
  COMPLETE._(r'COMPLETE'),
  PARTIAL._(r'PARTIAL'),
  FAILED._(r'FAILED'),
  ;

  /// Instantiate a new enum with the provided value.
  const StorageScanViewCoverageEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [StorageScanViewCoverageEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static StorageScanViewCoverageEnum? fromJson(dynamic value) => StorageScanViewCoverageEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [StorageScanViewCoverageEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<StorageScanViewCoverageEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageScanViewCoverageEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageScanViewCoverageEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [StorageScanViewCoverageEnum] to String,
/// and [decode] dynamic data back to [StorageScanViewCoverageEnum].
class StorageScanViewCoverageEnumTypeTransformer {
  factory StorageScanViewCoverageEnumTypeTransformer() => _instance ??= const StorageScanViewCoverageEnumTypeTransformer._();

  const StorageScanViewCoverageEnumTypeTransformer._();

  String encode(StorageScanViewCoverageEnum data) => data._value;

  /// Returns the instance of [StorageScanViewCoverageEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  StorageScanViewCoverageEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is StorageScanViewCoverageEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'COMPLETE': return StorageScanViewCoverageEnum.COMPLETE;
        case r'PARTIAL': return StorageScanViewCoverageEnum.PARTIAL;
        case r'FAILED': return StorageScanViewCoverageEnum.FAILED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static StorageScanViewCoverageEnumTypeTransformer? _instance;
}
