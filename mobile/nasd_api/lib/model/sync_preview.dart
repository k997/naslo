//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncPreview {
  /// Returns a new [SyncPreview] instance.
  SyncPreview({
    required this.jobUid,
    required this.mode,
    required this.deleteAuthorized,
    required this.baselineState,
    required this.complete,
    required this.sourceItems,
    required this.destItems,
    this.creates,
    this.updates,
    this.keeps,
    this.keptRemote,
    this.deletions,
    this.items = const [],
    this.itemsTruncated,
  });

  String jobUid;

  /// MIRROR_UPDATE / MIRROR_MIRROR;legacy Profile 无镜像预览
  String mode;

  bool deleteAuthorized;

  /// 基线头有效性词
  String baselineState;

  bool complete;

  int sourceItems;

  int destItems;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? creates;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? updates;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? keeps;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? keptRemote;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? deletions;

  List<SyncPreviewItem> items;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? itemsTruncated;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncPreview &&
    other.jobUid == jobUid &&
    other.mode == mode &&
    other.deleteAuthorized == deleteAuthorized &&
    other.baselineState == baselineState &&
    other.complete == complete &&
    other.sourceItems == sourceItems &&
    other.destItems == destItems &&
    other.creates == creates &&
    other.updates == updates &&
    other.keeps == keeps &&
    other.keptRemote == keptRemote &&
    other.deletions == deletions &&
    _deepEquality.equals(other.items, items) &&
    other.itemsTruncated == itemsTruncated;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (jobUid.hashCode) +
    (mode.hashCode) +
    (deleteAuthorized.hashCode) +
    (baselineState.hashCode) +
    (complete.hashCode) +
    (sourceItems.hashCode) +
    (destItems.hashCode) +
    (creates == null ? 0 : creates!.hashCode) +
    (updates == null ? 0 : updates!.hashCode) +
    (keeps == null ? 0 : keeps!.hashCode) +
    (keptRemote == null ? 0 : keptRemote!.hashCode) +
    (deletions == null ? 0 : deletions!.hashCode) +
    (items.hashCode) +
    (itemsTruncated == null ? 0 : itemsTruncated!.hashCode);

  @override
  String toString() => 'SyncPreview[jobUid=$jobUid, mode=$mode, deleteAuthorized=$deleteAuthorized, baselineState=$baselineState, complete=$complete, sourceItems=$sourceItems, destItems=$destItems, creates=$creates, updates=$updates, keeps=$keeps, keptRemote=$keptRemote, deletions=$deletions, items=$items, itemsTruncated=$itemsTruncated]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'jobUid'] = this.jobUid;
      json[r'mode'] = this.mode;
      json[r'deleteAuthorized'] = this.deleteAuthorized;
      json[r'baselineState'] = this.baselineState;
      json[r'complete'] = this.complete;
      json[r'sourceItems'] = this.sourceItems;
      json[r'destItems'] = this.destItems;
    if (this.creates != null) {
      json[r'creates'] = this.creates;
    } else {
      json[r'creates'] = null;
    }
    if (this.updates != null) {
      json[r'updates'] = this.updates;
    } else {
      json[r'updates'] = null;
    }
    if (this.keeps != null) {
      json[r'keeps'] = this.keeps;
    } else {
      json[r'keeps'] = null;
    }
    if (this.keptRemote != null) {
      json[r'keptRemote'] = this.keptRemote;
    } else {
      json[r'keptRemote'] = null;
    }
    if (this.deletions != null) {
      json[r'deletions'] = this.deletions;
    } else {
      json[r'deletions'] = null;
    }
      json[r'items'] = this.items;
    if (this.itemsTruncated != null) {
      json[r'itemsTruncated'] = this.itemsTruncated;
    } else {
      json[r'itemsTruncated'] = null;
    }
    return json;
  }

  /// Returns a new [SyncPreview] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncPreview? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'jobUid'), 'Required key "SyncPreview[jobUid]" is missing from JSON.');
        assert(json[r'jobUid'] != null, 'Required key "SyncPreview[jobUid]" has a null value in JSON.');
        assert(json.containsKey(r'mode'), 'Required key "SyncPreview[mode]" is missing from JSON.');
        assert(json[r'mode'] != null, 'Required key "SyncPreview[mode]" has a null value in JSON.');
        assert(json.containsKey(r'deleteAuthorized'), 'Required key "SyncPreview[deleteAuthorized]" is missing from JSON.');
        assert(json[r'deleteAuthorized'] != null, 'Required key "SyncPreview[deleteAuthorized]" has a null value in JSON.');
        assert(json.containsKey(r'baselineState'), 'Required key "SyncPreview[baselineState]" is missing from JSON.');
        assert(json[r'baselineState'] != null, 'Required key "SyncPreview[baselineState]" has a null value in JSON.');
        assert(json.containsKey(r'complete'), 'Required key "SyncPreview[complete]" is missing from JSON.');
        assert(json[r'complete'] != null, 'Required key "SyncPreview[complete]" has a null value in JSON.');
        assert(json.containsKey(r'sourceItems'), 'Required key "SyncPreview[sourceItems]" is missing from JSON.');
        assert(json[r'sourceItems'] != null, 'Required key "SyncPreview[sourceItems]" has a null value in JSON.');
        assert(json.containsKey(r'destItems'), 'Required key "SyncPreview[destItems]" is missing from JSON.');
        assert(json[r'destItems'] != null, 'Required key "SyncPreview[destItems]" has a null value in JSON.');
        assert(json.containsKey(r'items'), 'Required key "SyncPreview[items]" is missing from JSON.');
        assert(json[r'items'] != null, 'Required key "SyncPreview[items]" has a null value in JSON.');
        return true;
      }());

      return SyncPreview(
        jobUid: mapValueOfType<String>(json, r'jobUid')!,
        mode: mapValueOfType<String>(json, r'mode')!,
        deleteAuthorized: mapValueOfType<bool>(json, r'deleteAuthorized')!,
        baselineState: mapValueOfType<String>(json, r'baselineState')!,
        complete: mapValueOfType<bool>(json, r'complete')!,
        sourceItems: mapValueOfType<int>(json, r'sourceItems')!,
        destItems: mapValueOfType<int>(json, r'destItems')!,
        creates: mapValueOfType<int>(json, r'creates'),
        updates: mapValueOfType<int>(json, r'updates'),
        keeps: mapValueOfType<int>(json, r'keeps'),
        keptRemote: mapValueOfType<int>(json, r'keptRemote'),
        deletions: mapValueOfType<int>(json, r'deletions'),
        items: SyncPreviewItem.listFromJson(json[r'items']),
        itemsTruncated: mapValueOfType<bool>(json, r'itemsTruncated'),
      );
    }
    return null;
  }

  static List<SyncPreview> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncPreview>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncPreview.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncPreview> mapFromJson(dynamic json) {
    final map = <String, SyncPreview>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncPreview.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncPreview-objects as value to a dart map
  static Map<String, List<SyncPreview>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncPreview>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncPreview.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'jobUid',
    'mode',
    'deleteAuthorized',
    'baselineState',
    'complete',
    'sourceItems',
    'destItems',
    'items',
  };
}
