//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalRestoreRequest {
  /// Returns a new [ExternalRestoreRequest] instance.
  ExternalRestoreRequest({
    required this.targetRootId,
    required this.targetRel,
  });

  /// 已登记 Storage root UID;目标身份绑定到该 root
  String targetRootId;

  /// 目标 Storage root 内相对路径; symlink 或 mount 逃逸拒绝
  String targetRel;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalRestoreRequest &&
    other.targetRootId == targetRootId &&
    other.targetRel == targetRel;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (targetRootId.hashCode) +
    (targetRel.hashCode);

  @override
  String toString() => 'ExternalRestoreRequest[targetRootId=$targetRootId, targetRel=$targetRel]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'targetRootId'] = this.targetRootId;
      json[r'targetRel'] = this.targetRel;
    return json;
  }

  /// Returns a new [ExternalRestoreRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalRestoreRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'targetRootId'), 'Required key "ExternalRestoreRequest[targetRootId]" is missing from JSON.');
        assert(json[r'targetRootId'] != null, 'Required key "ExternalRestoreRequest[targetRootId]" has a null value in JSON.');
        assert(json.containsKey(r'targetRel'), 'Required key "ExternalRestoreRequest[targetRel]" is missing from JSON.');
        assert(json[r'targetRel'] != null, 'Required key "ExternalRestoreRequest[targetRel]" has a null value in JSON.');
        return true;
      }());

      return ExternalRestoreRequest(
        targetRootId: mapValueOfType<String>(json, r'targetRootId')!,
        targetRel: mapValueOfType<String>(json, r'targetRel')!,
      );
    }
    return null;
  }

  static List<ExternalRestoreRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalRestoreRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalRestoreRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalRestoreRequest> mapFromJson(dynamic json) {
    final map = <String, ExternalRestoreRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalRestoreRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalRestoreRequest-objects as value to a dart map
  static Map<String, List<ExternalRestoreRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalRestoreRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalRestoreRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'targetRootId',
    'targetRel',
  };
}
