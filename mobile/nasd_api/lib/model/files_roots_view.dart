//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesRootsView {
  /// Returns a new [FilesRootsView] instance.
  FilesRootsView({
    this.roots = const [],
    required this.virtualRootId,
  });

  List<FilesRoot> roots;

  /// 虚拟聚合根标记(恒 vroot:aggregate);不可寻址
  String virtualRootId;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesRootsView &&
    _deepEquality.equals(other.roots, roots) &&
    other.virtualRootId == virtualRootId;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (roots.hashCode) +
    (virtualRootId.hashCode);

  @override
  String toString() => 'FilesRootsView[roots=$roots, virtualRootId=$virtualRootId]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'roots'] = this.roots;
      json[r'virtualRootId'] = this.virtualRootId;
    return json;
  }

  /// Returns a new [FilesRootsView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesRootsView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'roots'), 'Required key "FilesRootsView[roots]" is missing from JSON.');
        assert(json[r'roots'] != null, 'Required key "FilesRootsView[roots]" has a null value in JSON.');
        assert(json.containsKey(r'virtualRootId'), 'Required key "FilesRootsView[virtualRootId]" is missing from JSON.');
        assert(json[r'virtualRootId'] != null, 'Required key "FilesRootsView[virtualRootId]" has a null value in JSON.');
        return true;
      }());

      return FilesRootsView(
        roots: FilesRoot.listFromJson(json[r'roots']),
        virtualRootId: mapValueOfType<String>(json, r'virtualRootId')!,
      );
    }
    return null;
  }

  static List<FilesRootsView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesRootsView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesRootsView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesRootsView> mapFromJson(dynamic json) {
    final map = <String, FilesRootsView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesRootsView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesRootsView-objects as value to a dart map
  static Map<String, List<FilesRootsView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesRootsView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesRootsView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'roots',
    'virtualRootId',
  };
}
