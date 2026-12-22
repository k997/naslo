//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class RootsGrantRequest {
  /// Returns a new [RootsGrantRequest] instance.
  RootsGrantRequest({
    required this.subject,
  });

  /// 被授权主体(裸 UID 或 \"group:<组UID>\")
  String subject;

  @override
  bool operator ==(Object other) => identical(this, other) || other is RootsGrantRequest &&
    other.subject == subject;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (subject.hashCode);

  @override
  String toString() => 'RootsGrantRequest[subject=$subject]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'subject'] = this.subject;
    return json;
  }

  /// Returns a new [RootsGrantRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static RootsGrantRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'subject'), 'Required key "RootsGrantRequest[subject]" is missing from JSON.');
        assert(json[r'subject'] != null, 'Required key "RootsGrantRequest[subject]" has a null value in JSON.');
        return true;
      }());

      return RootsGrantRequest(
        subject: mapValueOfType<String>(json, r'subject')!,
      );
    }
    return null;
  }

  static List<RootsGrantRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <RootsGrantRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = RootsGrantRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, RootsGrantRequest> mapFromJson(dynamic json) {
    final map = <String, RootsGrantRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = RootsGrantRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of RootsGrantRequest-objects as value to a dart map
  static Map<String, List<RootsGrantRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<RootsGrantRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = RootsGrantRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'subject',
  };
}
