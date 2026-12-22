//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class UploadAdjudicateRequest {
  /// Returns a new [UploadAdjudicateRequest] instance.
  UploadAdjudicateRequest({
    required this.decision,
  });

  /// CONFIRM|ABANDON(词汇校验单点在域)
  String decision;

  @override
  bool operator ==(Object other) => identical(this, other) || other is UploadAdjudicateRequest &&
    other.decision == decision;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (decision.hashCode);

  @override
  String toString() => 'UploadAdjudicateRequest[decision=$decision]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'decision'] = this.decision;
    return json;
  }

  /// Returns a new [UploadAdjudicateRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static UploadAdjudicateRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'decision'), 'Required key "UploadAdjudicateRequest[decision]" is missing from JSON.');
        assert(json[r'decision'] != null, 'Required key "UploadAdjudicateRequest[decision]" has a null value in JSON.');
        return true;
      }());

      return UploadAdjudicateRequest(
        decision: mapValueOfType<String>(json, r'decision')!,
      );
    }
    return null;
  }

  static List<UploadAdjudicateRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UploadAdjudicateRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UploadAdjudicateRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, UploadAdjudicateRequest> mapFromJson(dynamic json) {
    final map = <String, UploadAdjudicateRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = UploadAdjudicateRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of UploadAdjudicateRequest-objects as value to a dart map
  static Map<String, List<UploadAdjudicateRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<UploadAdjudicateRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = UploadAdjudicateRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'decision',
  };
}
