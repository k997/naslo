//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkIntentVerdict {
  /// Returns a new [NetworkIntentVerdict] instance.
  NetworkIntentVerdict({
    required this.index,
    required this.kind,
    required this.status,
    this.reason,
    this.message,
  });

  int index;

  String kind;

  String status;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? reason;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? message;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkIntentVerdict &&
    other.index == index &&
    other.kind == kind &&
    other.status == status &&
    other.reason == reason &&
    other.message == message;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (index.hashCode) +
    (kind.hashCode) +
    (status.hashCode) +
    (reason == null ? 0 : reason!.hashCode) +
    (message == null ? 0 : message!.hashCode);

  @override
  String toString() => 'NetworkIntentVerdict[index=$index, kind=$kind, status=$status, reason=$reason, message=$message]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'index'] = this.index;
      json[r'kind'] = this.kind;
      json[r'status'] = this.status;
    if (this.reason != null) {
      json[r'reason'] = this.reason;
    } else {
      json[r'reason'] = null;
    }
    if (this.message != null) {
      json[r'message'] = this.message;
    } else {
      json[r'message'] = null;
    }
    return json;
  }

  /// Returns a new [NetworkIntentVerdict] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkIntentVerdict? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'index'), 'Required key "NetworkIntentVerdict[index]" is missing from JSON.');
        assert(json[r'index'] != null, 'Required key "NetworkIntentVerdict[index]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "NetworkIntentVerdict[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "NetworkIntentVerdict[kind]" has a null value in JSON.');
        assert(json.containsKey(r'status'), 'Required key "NetworkIntentVerdict[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "NetworkIntentVerdict[status]" has a null value in JSON.');
        return true;
      }());

      return NetworkIntentVerdict(
        index: mapValueOfType<int>(json, r'index')!,
        kind: mapValueOfType<String>(json, r'kind')!,
        status: mapValueOfType<String>(json, r'status')!,
        reason: mapValueOfType<String>(json, r'reason'),
        message: mapValueOfType<String>(json, r'message'),
      );
    }
    return null;
  }

  static List<NetworkIntentVerdict> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkIntentVerdict>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkIntentVerdict.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkIntentVerdict> mapFromJson(dynamic json) {
    final map = <String, NetworkIntentVerdict>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkIntentVerdict.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkIntentVerdict-objects as value to a dart map
  static Map<String, List<NetworkIntentVerdict>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkIntentVerdict>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkIntentVerdict.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'index',
    'kind',
    'status',
  };
}
