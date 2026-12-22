//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class TrashBatchSubmitRequest {
  /// Returns a new [TrashBatchSubmitRequest] instance.
  TrashBatchSubmitRequest({
    required this.folderUid,
    required this.rootId,
    this.items = const [],
  });

  /// 启用了回收站的 SharedFolder(策略键;锚空间须与 rootId 一致)
  String folderUid;

  /// Storage Space UID(源根)
  String rootId;

  List<TrashBatchSubmitRequestItemsInner> items;

  @override
  bool operator ==(Object other) => identical(this, other) || other is TrashBatchSubmitRequest &&
    other.folderUid == folderUid &&
    other.rootId == rootId &&
    _deepEquality.equals(other.items, items);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folderUid.hashCode) +
    (rootId.hashCode) +
    (items.hashCode);

  @override
  String toString() => 'TrashBatchSubmitRequest[folderUid=$folderUid, rootId=$rootId, items=$items]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'folderUid'] = this.folderUid;
      json[r'rootId'] = this.rootId;
      json[r'items'] = this.items;
    return json;
  }

  /// Returns a new [TrashBatchSubmitRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static TrashBatchSubmitRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'folderUid'), 'Required key "TrashBatchSubmitRequest[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "TrashBatchSubmitRequest[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'rootId'), 'Required key "TrashBatchSubmitRequest[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "TrashBatchSubmitRequest[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'items'), 'Required key "TrashBatchSubmitRequest[items]" is missing from JSON.');
        assert(json[r'items'] != null, 'Required key "TrashBatchSubmitRequest[items]" has a null value in JSON.');
        return true;
      }());

      return TrashBatchSubmitRequest(
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        rootId: mapValueOfType<String>(json, r'rootId')!,
        items: TrashBatchSubmitRequestItemsInner.listFromJson(json[r'items']),
      );
    }
    return null;
  }

  static List<TrashBatchSubmitRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TrashBatchSubmitRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TrashBatchSubmitRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, TrashBatchSubmitRequest> mapFromJson(dynamic json) {
    final map = <String, TrashBatchSubmitRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = TrashBatchSubmitRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of TrashBatchSubmitRequest-objects as value to a dart map
  static Map<String, List<TrashBatchSubmitRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<TrashBatchSubmitRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = TrashBatchSubmitRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'folderUid',
    'rootId',
    'items',
  };
}
