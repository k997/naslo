//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalCandidatesView {
  /// Returns a new [ExternalCandidatesView] instance.
  ExternalCandidatesView({
    this.candidates = const [],
  });

  List<ExternalCandidate> candidates;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalCandidatesView &&
    _deepEquality.equals(other.candidates, candidates);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (candidates.hashCode);

  @override
  String toString() => 'ExternalCandidatesView[candidates=$candidates]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'candidates'] = this.candidates;
    return json;
  }

  /// Returns a new [ExternalCandidatesView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalCandidatesView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'candidates'), 'Required key "ExternalCandidatesView[candidates]" is missing from JSON.');
        assert(json[r'candidates'] != null, 'Required key "ExternalCandidatesView[candidates]" has a null value in JSON.');
        return true;
      }());

      return ExternalCandidatesView(
        candidates: ExternalCandidate.listFromJson(json[r'candidates']),
      );
    }
    return null;
  }

  static List<ExternalCandidatesView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalCandidatesView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalCandidatesView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalCandidatesView> mapFromJson(dynamic json) {
    final map = <String, ExternalCandidatesView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalCandidatesView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalCandidatesView-objects as value to a dart map
  static Map<String, List<ExternalCandidatesView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalCandidatesView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalCandidatesView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'candidates',
  };
}
