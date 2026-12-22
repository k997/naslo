//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageGrantView {
  /// Returns a new [StorageGrantView] instance.
  StorageGrantView({
    required this.spaceUid,
    required this.subject,
    required this.createdAt,
    required this.updatedAt,
  });

  String spaceUid;

  /// 策略主体串(裸主体 UID 或 \"group:<组UID>\")
  String subject;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageGrantView &&
    other.spaceUid == spaceUid &&
    other.subject == subject &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (subject.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'StorageGrantView[spaceUid=$spaceUid, subject=$subject, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'subject'] = this.subject;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [StorageGrantView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageGrantView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageGrantView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageGrantView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'subject'), 'Required key "StorageGrantView[subject]" is missing from JSON.');
        assert(json[r'subject'] != null, 'Required key "StorageGrantView[subject]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "StorageGrantView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "StorageGrantView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "StorageGrantView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "StorageGrantView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return StorageGrantView(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        subject: mapValueOfType<String>(json, r'subject')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<StorageGrantView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageGrantView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageGrantView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageGrantView> mapFromJson(dynamic json) {
    final map = <String, StorageGrantView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageGrantView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageGrantView-objects as value to a dart map
  static Map<String, List<StorageGrantView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageGrantView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageGrantView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'subject',
    'createdAt',
    'updatedAt',
  };
}
