//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalCandidateContainer {
  /// Returns a new [ExternalCandidateContainer] instance.
  ExternalCandidateContainer({
    required this.id,
    required this.name,
    this.image,
    required this.state,
  });

  /// 容器 ID(引擎原词
  String id;

  String name;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? image;

  /// 引擎原词
  String state;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalCandidateContainer &&
    other.id == id &&
    other.name == name &&
    other.image == image &&
    other.state == state;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (name.hashCode) +
    (image == null ? 0 : image!.hashCode) +
    (state.hashCode);

  @override
  String toString() => 'ExternalCandidateContainer[id=$id, name=$name, image=$image, state=$state]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'name'] = this.name;
    if (this.image != null) {
      json[r'image'] = this.image;
    } else {
      json[r'image'] = null;
    }
      json[r'state'] = this.state;
    return json;
  }

  /// Returns a new [ExternalCandidateContainer] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalCandidateContainer? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "ExternalCandidateContainer[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "ExternalCandidateContainer[id]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "ExternalCandidateContainer[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "ExternalCandidateContainer[name]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "ExternalCandidateContainer[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "ExternalCandidateContainer[state]" has a null value in JSON.');
        return true;
      }());

      return ExternalCandidateContainer(
        id: mapValueOfType<String>(json, r'id')!,
        name: mapValueOfType<String>(json, r'name')!,
        image: mapValueOfType<String>(json, r'image'),
        state: mapValueOfType<String>(json, r'state')!,
      );
    }
    return null;
  }

  static List<ExternalCandidateContainer> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalCandidateContainer>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalCandidateContainer.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalCandidateContainer> mapFromJson(dynamic json) {
    final map = <String, ExternalCandidateContainer>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalCandidateContainer.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalCandidateContainer-objects as value to a dart map
  static Map<String, List<ExternalCandidateContainer>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalCandidateContainer>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalCandidateContainer.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'name',
    'state',
  };
}
