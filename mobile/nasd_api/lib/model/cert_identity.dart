//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CertIdentity {
  /// Returns a new [CertIdentity] instance.
  CertIdentity({
    required this.fingerprint,
    required this.subject,
    this.dnsNames = const [],
    this.ipAddresses = const [],
    required this.notBefore,
    required this.notAfter,
    required this.selfSigned,
    required this.source_,
    this.generation,
    required this.expired,
  });

  String fingerprint;

  String subject;

  List<String> dnsNames;

  List<String> ipAddresses;

  String notBefore;

  String notAfter;

  bool selfSigned;

  String source_;

  /// 空 = 初始对(从未轮换),省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? generation;

  /// 服务端按当下判定
  bool expired;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CertIdentity &&
    other.fingerprint == fingerprint &&
    other.subject == subject &&
    _deepEquality.equals(other.dnsNames, dnsNames) &&
    _deepEquality.equals(other.ipAddresses, ipAddresses) &&
    other.notBefore == notBefore &&
    other.notAfter == notAfter &&
    other.selfSigned == selfSigned &&
    other.source_ == source_ &&
    other.generation == generation &&
    other.expired == expired;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (fingerprint.hashCode) +
    (subject.hashCode) +
    (dnsNames.hashCode) +
    (ipAddresses.hashCode) +
    (notBefore.hashCode) +
    (notAfter.hashCode) +
    (selfSigned.hashCode) +
    (source_.hashCode) +
    (generation == null ? 0 : generation!.hashCode) +
    (expired.hashCode);

  @override
  String toString() => 'CertIdentity[fingerprint=$fingerprint, subject=$subject, dnsNames=$dnsNames, ipAddresses=$ipAddresses, notBefore=$notBefore, notAfter=$notAfter, selfSigned=$selfSigned, source_=$source_, generation=$generation, expired=$expired]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'fingerprint'] = this.fingerprint;
      json[r'subject'] = this.subject;
      json[r'dnsNames'] = this.dnsNames;
      json[r'ipAddresses'] = this.ipAddresses;
      json[r'notBefore'] = this.notBefore;
      json[r'notAfter'] = this.notAfter;
      json[r'selfSigned'] = this.selfSigned;
      json[r'source'] = this.source_;
    if (this.generation != null) {
      json[r'generation'] = this.generation;
    } else {
      json[r'generation'] = null;
    }
      json[r'expired'] = this.expired;
    return json;
  }

  /// Returns a new [CertIdentity] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CertIdentity? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'fingerprint'), 'Required key "CertIdentity[fingerprint]" is missing from JSON.');
        assert(json[r'fingerprint'] != null, 'Required key "CertIdentity[fingerprint]" has a null value in JSON.');
        assert(json.containsKey(r'subject'), 'Required key "CertIdentity[subject]" is missing from JSON.');
        assert(json[r'subject'] != null, 'Required key "CertIdentity[subject]" has a null value in JSON.');
        assert(json.containsKey(r'dnsNames'), 'Required key "CertIdentity[dnsNames]" is missing from JSON.');
        assert(json[r'dnsNames'] != null, 'Required key "CertIdentity[dnsNames]" has a null value in JSON.');
        assert(json.containsKey(r'ipAddresses'), 'Required key "CertIdentity[ipAddresses]" is missing from JSON.');
        assert(json[r'ipAddresses'] != null, 'Required key "CertIdentity[ipAddresses]" has a null value in JSON.');
        assert(json.containsKey(r'notBefore'), 'Required key "CertIdentity[notBefore]" is missing from JSON.');
        assert(json[r'notBefore'] != null, 'Required key "CertIdentity[notBefore]" has a null value in JSON.');
        assert(json.containsKey(r'notAfter'), 'Required key "CertIdentity[notAfter]" is missing from JSON.');
        assert(json[r'notAfter'] != null, 'Required key "CertIdentity[notAfter]" has a null value in JSON.');
        assert(json.containsKey(r'selfSigned'), 'Required key "CertIdentity[selfSigned]" is missing from JSON.');
        assert(json[r'selfSigned'] != null, 'Required key "CertIdentity[selfSigned]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "CertIdentity[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "CertIdentity[source]" has a null value in JSON.');
        assert(json.containsKey(r'expired'), 'Required key "CertIdentity[expired]" is missing from JSON.');
        assert(json[r'expired'] != null, 'Required key "CertIdentity[expired]" has a null value in JSON.');
        return true;
      }());

      return CertIdentity(
        fingerprint: mapValueOfType<String>(json, r'fingerprint')!,
        subject: mapValueOfType<String>(json, r'subject')!,
        dnsNames: json[r'dnsNames'] is Iterable
            ? (json[r'dnsNames'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        ipAddresses: json[r'ipAddresses'] is Iterable
            ? (json[r'ipAddresses'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        notBefore: mapValueOfType<String>(json, r'notBefore')!,
        notAfter: mapValueOfType<String>(json, r'notAfter')!,
        selfSigned: mapValueOfType<bool>(json, r'selfSigned')!,
        source_: mapValueOfType<String>(json, r'source')!,
        generation: mapValueOfType<String>(json, r'generation'),
        expired: mapValueOfType<bool>(json, r'expired')!,
      );
    }
    return null;
  }

  static List<CertIdentity> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CertIdentity>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CertIdentity.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CertIdentity> mapFromJson(dynamic json) {
    final map = <String, CertIdentity>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CertIdentity.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CertIdentity-objects as value to a dart map
  static Map<String, List<CertIdentity>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CertIdentity>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CertIdentity.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'fingerprint',
    'subject',
    'dnsNames',
    'ipAddresses',
    'notBefore',
    'notAfter',
    'selfSigned',
    'source',
    'expired',
  };
}
