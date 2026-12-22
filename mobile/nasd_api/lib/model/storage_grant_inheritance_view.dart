//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageGrantInheritanceView {
  /// Returns a new [StorageGrantInheritanceView] instance.
  StorageGrantInheritanceView({
    required this.subject,
    required this.sourceSpaceUid,
    required this.sourceSpaceName,
    required this.sourceSpacePath,
  });

  String subject;

  String sourceSpaceUid;

  String sourceSpaceName;

  /// 来源祖先空间的绑定路径
  String sourceSpacePath;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageGrantInheritanceView &&
    other.subject == subject &&
    other.sourceSpaceUid == sourceSpaceUid &&
    other.sourceSpaceName == sourceSpaceName &&
    other.sourceSpacePath == sourceSpacePath;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (subject.hashCode) +
    (sourceSpaceUid.hashCode) +
    (sourceSpaceName.hashCode) +
    (sourceSpacePath.hashCode);

  @override
  String toString() => 'StorageGrantInheritanceView[subject=$subject, sourceSpaceUid=$sourceSpaceUid, sourceSpaceName=$sourceSpaceName, sourceSpacePath=$sourceSpacePath]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'subject'] = this.subject;
      json[r'sourceSpaceUid'] = this.sourceSpaceUid;
      json[r'sourceSpaceName'] = this.sourceSpaceName;
      json[r'sourceSpacePath'] = this.sourceSpacePath;
    return json;
  }

  /// Returns a new [StorageGrantInheritanceView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageGrantInheritanceView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'subject'), 'Required key "StorageGrantInheritanceView[subject]" is missing from JSON.');
        assert(json[r'subject'] != null, 'Required key "StorageGrantInheritanceView[subject]" has a null value in JSON.');
        assert(json.containsKey(r'sourceSpaceUid'), 'Required key "StorageGrantInheritanceView[sourceSpaceUid]" is missing from JSON.');
        assert(json[r'sourceSpaceUid'] != null, 'Required key "StorageGrantInheritanceView[sourceSpaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'sourceSpaceName'), 'Required key "StorageGrantInheritanceView[sourceSpaceName]" is missing from JSON.');
        assert(json[r'sourceSpaceName'] != null, 'Required key "StorageGrantInheritanceView[sourceSpaceName]" has a null value in JSON.');
        assert(json.containsKey(r'sourceSpacePath'), 'Required key "StorageGrantInheritanceView[sourceSpacePath]" is missing from JSON.');
        assert(json[r'sourceSpacePath'] != null, 'Required key "StorageGrantInheritanceView[sourceSpacePath]" has a null value in JSON.');
        return true;
      }());

      return StorageGrantInheritanceView(
        subject: mapValueOfType<String>(json, r'subject')!,
        sourceSpaceUid: mapValueOfType<String>(json, r'sourceSpaceUid')!,
        sourceSpaceName: mapValueOfType<String>(json, r'sourceSpaceName')!,
        sourceSpacePath: mapValueOfType<String>(json, r'sourceSpacePath')!,
      );
    }
    return null;
  }

  static List<StorageGrantInheritanceView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageGrantInheritanceView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageGrantInheritanceView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageGrantInheritanceView> mapFromJson(dynamic json) {
    final map = <String, StorageGrantInheritanceView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageGrantInheritanceView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageGrantInheritanceView-objects as value to a dart map
  static Map<String, List<StorageGrantInheritanceView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageGrantInheritanceView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageGrantInheritanceView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'subject',
    'sourceSpaceUid',
    'sourceSpaceName',
    'sourceSpacePath',
  };
}
