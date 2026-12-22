//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageGrantsView {
  /// Returns a new [StorageGrantsView] instance.
  StorageGrantsView({
    required this.spaceUid,
    this.grants = const [],
    this.inherited = const [],
  });

  String spaceUid;

  List<StorageGrantView> grants;

  /// 祖先空间授权行对本空间的继承覆盖(相等路径不算后代;无绑定不可达)
  List<StorageGrantInheritanceView> inherited;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageGrantsView &&
    other.spaceUid == spaceUid &&
    _deepEquality.equals(other.grants, grants) &&
    _deepEquality.equals(other.inherited, inherited);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (grants.hashCode) +
    (inherited.hashCode);

  @override
  String toString() => 'StorageGrantsView[spaceUid=$spaceUid, grants=$grants, inherited=$inherited]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'grants'] = this.grants;
      json[r'inherited'] = this.inherited;
    return json;
  }

  /// Returns a new [StorageGrantsView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageGrantsView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageGrantsView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageGrantsView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'grants'), 'Required key "StorageGrantsView[grants]" is missing from JSON.');
        assert(json[r'grants'] != null, 'Required key "StorageGrantsView[grants]" has a null value in JSON.');
        assert(json.containsKey(r'inherited'), 'Required key "StorageGrantsView[inherited]" is missing from JSON.');
        assert(json[r'inherited'] != null, 'Required key "StorageGrantsView[inherited]" has a null value in JSON.');
        return true;
      }());

      return StorageGrantsView(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        grants: StorageGrantView.listFromJson(json[r'grants']),
        inherited: StorageGrantInheritanceView.listFromJson(json[r'inherited']),
      );
    }
    return null;
  }

  static List<StorageGrantsView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageGrantsView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageGrantsView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageGrantsView> mapFromJson(dynamic json) {
    final map = <String, StorageGrantsView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageGrantsView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageGrantsView-objects as value to a dart map
  static Map<String, List<StorageGrantsView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageGrantsView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageGrantsView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'grants',
    'inherited',
  };
}
