//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingBindingDeleteViewLastBindingDisposition {
  /// Returns a new [SharingBindingDeleteViewLastBindingDisposition] instance.
  SharingBindingDeleteViewLastBindingDisposition({
    required this.protocol,
    this.providerKind,
    this.instances = const [],
    this.detail,
  });

  String protocol;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? providerKind;

  /// 按该协议服务 Provider 类别的登记行逐一陈述;空集 = 本装配对该协议没有登记实例面(诚实缺席)
  List<SharingBindingDeleteViewLastBindingDispositionInstancesInner> instances;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingBindingDeleteViewLastBindingDisposition &&
    other.protocol == protocol &&
    other.providerKind == providerKind &&
    _deepEquality.equals(other.instances, instances) &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (protocol.hashCode) +
    (providerKind == null ? 0 : providerKind!.hashCode) +
    (instances.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SharingBindingDeleteViewLastBindingDisposition[protocol=$protocol, providerKind=$providerKind, instances=$instances, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'protocol'] = this.protocol;
    if (this.providerKind != null) {
      json[r'providerKind'] = this.providerKind;
    } else {
      json[r'providerKind'] = null;
    }
      json[r'instances'] = this.instances;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SharingBindingDeleteViewLastBindingDisposition] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingBindingDeleteViewLastBindingDisposition? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'protocol'), 'Required key "SharingBindingDeleteViewLastBindingDisposition[protocol]" is missing from JSON.');
        assert(json[r'protocol'] != null, 'Required key "SharingBindingDeleteViewLastBindingDisposition[protocol]" has a null value in JSON.');
        assert(json.containsKey(r'instances'), 'Required key "SharingBindingDeleteViewLastBindingDisposition[instances]" is missing from JSON.');
        assert(json[r'instances'] != null, 'Required key "SharingBindingDeleteViewLastBindingDisposition[instances]" has a null value in JSON.');
        return true;
      }());

      return SharingBindingDeleteViewLastBindingDisposition(
        protocol: mapValueOfType<String>(json, r'protocol')!,
        providerKind: mapValueOfType<String>(json, r'providerKind'),
        instances: SharingBindingDeleteViewLastBindingDispositionInstancesInner.listFromJson(json[r'instances']),
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SharingBindingDeleteViewLastBindingDisposition> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingBindingDeleteViewLastBindingDisposition>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingBindingDeleteViewLastBindingDisposition.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingBindingDeleteViewLastBindingDisposition> mapFromJson(dynamic json) {
    final map = <String, SharingBindingDeleteViewLastBindingDisposition>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingBindingDeleteViewLastBindingDisposition.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingBindingDeleteViewLastBindingDisposition-objects as value to a dart map
  static Map<String, List<SharingBindingDeleteViewLastBindingDisposition>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingBindingDeleteViewLastBindingDisposition>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingBindingDeleteViewLastBindingDisposition.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'protocol',
    'instances',
  };
}
