//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingS3GatewayBucket {
  /// Returns a new [SharingS3GatewayBucket] instance.
  SharingS3GatewayBucket({
    required this.name,
    this.grants = const [],
  });

  /// 严格 S3 命名(3..63 字节小写字母数字连字符点;实机大写名 InvalidBucketName 钉死)
  String name;

  List<SharingS3GatewayGrant> grants;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingS3GatewayBucket &&
    other.name == name &&
    _deepEquality.equals(other.grants, grants);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (grants.hashCode);

  @override
  String toString() => 'SharingS3GatewayBucket[name=$name, grants=$grants]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'grants'] = this.grants;
    return json;
  }

  /// Returns a new [SharingS3GatewayBucket] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingS3GatewayBucket? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "SharingS3GatewayBucket[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "SharingS3GatewayBucket[name]" has a null value in JSON.');
        return true;
      }());

      return SharingS3GatewayBucket(
        name: mapValueOfType<String>(json, r'name')!,
        grants: SharingS3GatewayGrant.listFromJson(json[r'grants']),
      );
    }
    return null;
  }

  static List<SharingS3GatewayBucket> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayBucket>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayBucket.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingS3GatewayBucket> mapFromJson(dynamic json) {
    final map = <String, SharingS3GatewayBucket>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingS3GatewayBucket.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingS3GatewayBucket-objects as value to a dart map
  static Map<String, List<SharingS3GatewayBucket>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingS3GatewayBucket>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingS3GatewayBucket.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
  };
}
