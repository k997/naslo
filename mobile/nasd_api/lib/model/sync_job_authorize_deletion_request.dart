//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncJobAuthorizeDeletionRequest {
  /// Returns a new [SyncJobAuthorizeDeletionRequest] instance.
  SyncJobAuthorizeDeletionRequest({
    this.deletionsExpected,
  });

  /// 删除计数回执(naslo-kwppx,裁决 a):预览被截断 (ItemsTruncated=true)且存在待删除项时必带,值 = 预览 应答的 deletions 总数;与当前投影不符 typed 409 OBSERVATION_STALE(重预览后重确认)。未截断时字段可选, 空体 = 无字段命令(既有语义不变)。
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? deletionsExpected;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncJobAuthorizeDeletionRequest &&
    other.deletionsExpected == deletionsExpected;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (deletionsExpected == null ? 0 : deletionsExpected!.hashCode);

  @override
  String toString() => 'SyncJobAuthorizeDeletionRequest[deletionsExpected=$deletionsExpected]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.deletionsExpected != null) {
      json[r'deletionsExpected'] = this.deletionsExpected;
    } else {
      json[r'deletionsExpected'] = null;
    }
    return json;
  }

  /// Returns a new [SyncJobAuthorizeDeletionRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncJobAuthorizeDeletionRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return SyncJobAuthorizeDeletionRequest(
        deletionsExpected: mapValueOfType<int>(json, r'deletionsExpected'),
      );
    }
    return null;
  }

  static List<SyncJobAuthorizeDeletionRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncJobAuthorizeDeletionRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncJobAuthorizeDeletionRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncJobAuthorizeDeletionRequest> mapFromJson(dynamic json) {
    final map = <String, SyncJobAuthorizeDeletionRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncJobAuthorizeDeletionRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncJobAuthorizeDeletionRequest-objects as value to a dart map
  static Map<String, List<SyncJobAuthorizeDeletionRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncJobAuthorizeDeletionRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncJobAuthorizeDeletionRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
