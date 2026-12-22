//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalRepoIdentityView {
  /// Returns a new [ExternalRepoIdentityView] instance.
  ExternalRepoIdentityView({
    required this.repoId,
    required this.formatVersion,
    required this.engineSeries,
    required this.engineVersion,
    required this.snapshotCount,
  });

  String repoId;

  int formatVersion;

  String engineSeries;

  String engineVersion;

  int snapshotCount;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalRepoIdentityView &&
    other.repoId == repoId &&
    other.formatVersion == formatVersion &&
    other.engineSeries == engineSeries &&
    other.engineVersion == engineVersion &&
    other.snapshotCount == snapshotCount;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (repoId.hashCode) +
    (formatVersion.hashCode) +
    (engineSeries.hashCode) +
    (engineVersion.hashCode) +
    (snapshotCount.hashCode);

  @override
  String toString() => 'ExternalRepoIdentityView[repoId=$repoId, formatVersion=$formatVersion, engineSeries=$engineSeries, engineVersion=$engineVersion, snapshotCount=$snapshotCount]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'repoId'] = this.repoId;
      json[r'formatVersion'] = this.formatVersion;
      json[r'engineSeries'] = this.engineSeries;
      json[r'engineVersion'] = this.engineVersion;
      json[r'snapshotCount'] = this.snapshotCount;
    return json;
  }

  /// Returns a new [ExternalRepoIdentityView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalRepoIdentityView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'repoId'), 'Required key "ExternalRepoIdentityView[repoId]" is missing from JSON.');
        assert(json[r'repoId'] != null, 'Required key "ExternalRepoIdentityView[repoId]" has a null value in JSON.');
        assert(json.containsKey(r'formatVersion'), 'Required key "ExternalRepoIdentityView[formatVersion]" is missing from JSON.');
        assert(json[r'formatVersion'] != null, 'Required key "ExternalRepoIdentityView[formatVersion]" has a null value in JSON.');
        assert(json.containsKey(r'engineSeries'), 'Required key "ExternalRepoIdentityView[engineSeries]" is missing from JSON.');
        assert(json[r'engineSeries'] != null, 'Required key "ExternalRepoIdentityView[engineSeries]" has a null value in JSON.');
        assert(json.containsKey(r'engineVersion'), 'Required key "ExternalRepoIdentityView[engineVersion]" is missing from JSON.');
        assert(json[r'engineVersion'] != null, 'Required key "ExternalRepoIdentityView[engineVersion]" has a null value in JSON.');
        assert(json.containsKey(r'snapshotCount'), 'Required key "ExternalRepoIdentityView[snapshotCount]" is missing from JSON.');
        assert(json[r'snapshotCount'] != null, 'Required key "ExternalRepoIdentityView[snapshotCount]" has a null value in JSON.');
        return true;
      }());

      return ExternalRepoIdentityView(
        repoId: mapValueOfType<String>(json, r'repoId')!,
        formatVersion: mapValueOfType<int>(json, r'formatVersion')!,
        engineSeries: mapValueOfType<String>(json, r'engineSeries')!,
        engineVersion: mapValueOfType<String>(json, r'engineVersion')!,
        snapshotCount: mapValueOfType<int>(json, r'snapshotCount')!,
      );
    }
    return null;
  }

  static List<ExternalRepoIdentityView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalRepoIdentityView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalRepoIdentityView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalRepoIdentityView> mapFromJson(dynamic json) {
    final map = <String, ExternalRepoIdentityView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalRepoIdentityView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalRepoIdentityView-objects as value to a dart map
  static Map<String, List<ExternalRepoIdentityView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalRepoIdentityView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalRepoIdentityView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'repoId',
    'formatVersion',
    'engineSeries',
    'engineVersion',
    'snapshotCount',
  };
}
