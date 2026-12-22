//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaLibraryPatchACLRequest {
  /// Returns a new [MediaLibraryPatchACLRequest] instance.
  MediaLibraryPatchACLRequest({
    this.allowedPrincipals = const [],
  });

  List<String> allowedPrincipals;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaLibraryPatchACLRequest &&
    _deepEquality.equals(other.allowedPrincipals, allowedPrincipals);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (allowedPrincipals.hashCode);

  @override
  String toString() => 'MediaLibraryPatchACLRequest[allowedPrincipals=$allowedPrincipals]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'allowedPrincipals'] = this.allowedPrincipals;
    return json;
  }

  /// Returns a new [MediaLibraryPatchACLRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaLibraryPatchACLRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'allowedPrincipals'), 'Required key "MediaLibraryPatchACLRequest[allowedPrincipals]" is missing from JSON.');
        assert(json[r'allowedPrincipals'] != null, 'Required key "MediaLibraryPatchACLRequest[allowedPrincipals]" has a null value in JSON.');
        return true;
      }());

      return MediaLibraryPatchACLRequest(
        allowedPrincipals: json[r'allowedPrincipals'] is Iterable
            ? (json[r'allowedPrincipals'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<MediaLibraryPatchACLRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaLibraryPatchACLRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaLibraryPatchACLRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaLibraryPatchACLRequest> mapFromJson(dynamic json) {
    final map = <String, MediaLibraryPatchACLRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaLibraryPatchACLRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaLibraryPatchACLRequest-objects as value to a dart map
  static Map<String, List<MediaLibraryPatchACLRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaLibraryPatchACLRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaLibraryPatchACLRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'allowedPrincipals',
  };
}
