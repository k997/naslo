//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaLibraryView {
  /// Returns a new [MediaLibraryView] instance.
  MediaLibraryView({
    required this.libraryUid,
    required this.name,
    required this.collectionType,
    required this.mountPath,
    this.sharedFolders = const [],
    this.allowedPrincipals = const [],
    required this.refreshStatus,
    this.drift,
  });

  String libraryUid;

  String name;

  String collectionType;

  String mountPath;

  List<String> sharedFolders;

  List<String> allowedPrincipals;

  String refreshStatus;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? drift;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaLibraryView &&
    other.libraryUid == libraryUid &&
    other.name == name &&
    other.collectionType == collectionType &&
    other.mountPath == mountPath &&
    _deepEquality.equals(other.sharedFolders, sharedFolders) &&
    _deepEquality.equals(other.allowedPrincipals, allowedPrincipals) &&
    other.refreshStatus == refreshStatus &&
    other.drift == drift;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (libraryUid.hashCode) +
    (name.hashCode) +
    (collectionType.hashCode) +
    (mountPath.hashCode) +
    (sharedFolders.hashCode) +
    (allowedPrincipals.hashCode) +
    (refreshStatus.hashCode) +
    (drift == null ? 0 : drift!.hashCode);

  @override
  String toString() => 'MediaLibraryView[libraryUid=$libraryUid, name=$name, collectionType=$collectionType, mountPath=$mountPath, sharedFolders=$sharedFolders, allowedPrincipals=$allowedPrincipals, refreshStatus=$refreshStatus, drift=$drift]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'libraryUid'] = this.libraryUid;
      json[r'name'] = this.name;
      json[r'collectionType'] = this.collectionType;
      json[r'mountPath'] = this.mountPath;
      json[r'sharedFolders'] = this.sharedFolders;
      json[r'allowedPrincipals'] = this.allowedPrincipals;
      json[r'refreshStatus'] = this.refreshStatus;
    if (this.drift != null) {
      json[r'drift'] = this.drift;
    } else {
      json[r'drift'] = null;
    }
    return json;
  }

  /// Returns a new [MediaLibraryView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaLibraryView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'libraryUid'), 'Required key "MediaLibraryView[libraryUid]" is missing from JSON.');
        assert(json[r'libraryUid'] != null, 'Required key "MediaLibraryView[libraryUid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "MediaLibraryView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "MediaLibraryView[name]" has a null value in JSON.');
        assert(json.containsKey(r'collectionType'), 'Required key "MediaLibraryView[collectionType]" is missing from JSON.');
        assert(json[r'collectionType'] != null, 'Required key "MediaLibraryView[collectionType]" has a null value in JSON.');
        assert(json.containsKey(r'mountPath'), 'Required key "MediaLibraryView[mountPath]" is missing from JSON.');
        assert(json[r'mountPath'] != null, 'Required key "MediaLibraryView[mountPath]" has a null value in JSON.');
        assert(json.containsKey(r'sharedFolders'), 'Required key "MediaLibraryView[sharedFolders]" is missing from JSON.');
        assert(json[r'sharedFolders'] != null, 'Required key "MediaLibraryView[sharedFolders]" has a null value in JSON.');
        assert(json.containsKey(r'allowedPrincipals'), 'Required key "MediaLibraryView[allowedPrincipals]" is missing from JSON.');
        assert(json[r'allowedPrincipals'] != null, 'Required key "MediaLibraryView[allowedPrincipals]" has a null value in JSON.');
        assert(json.containsKey(r'refreshStatus'), 'Required key "MediaLibraryView[refreshStatus]" is missing from JSON.');
        assert(json[r'refreshStatus'] != null, 'Required key "MediaLibraryView[refreshStatus]" has a null value in JSON.');
        return true;
      }());

      return MediaLibraryView(
        libraryUid: mapValueOfType<String>(json, r'libraryUid')!,
        name: mapValueOfType<String>(json, r'name')!,
        collectionType: mapValueOfType<String>(json, r'collectionType')!,
        mountPath: mapValueOfType<String>(json, r'mountPath')!,
        sharedFolders: json[r'sharedFolders'] is Iterable
            ? (json[r'sharedFolders'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        allowedPrincipals: json[r'allowedPrincipals'] is Iterable
            ? (json[r'allowedPrincipals'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        refreshStatus: mapValueOfType<String>(json, r'refreshStatus')!,
        drift: mapValueOfType<String>(json, r'drift'),
      );
    }
    return null;
  }

  static List<MediaLibraryView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaLibraryView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaLibraryView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaLibraryView> mapFromJson(dynamic json) {
    final map = <String, MediaLibraryView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaLibraryView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaLibraryView-objects as value to a dart map
  static Map<String, List<MediaLibraryView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaLibraryView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaLibraryView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'libraryUid',
    'name',
    'collectionType',
    'mountPath',
    'sharedFolders',
    'allowedPrincipals',
    'refreshStatus',
  };
}
