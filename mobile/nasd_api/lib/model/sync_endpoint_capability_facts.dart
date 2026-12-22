//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncEndpointCapabilityFacts {
  /// Returns a new [SyncEndpointCapabilityFacts] instance.
  SyncEndpointCapabilityFacts({
    required this.enumeration,
    required this.fencedWrite,
    required this.contentIdentity,
    required this.conditionalDeletion,
  });

  bool enumeration;

  bool fencedWrite;

  bool contentIdentity;

  bool conditionalDeletion;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncEndpointCapabilityFacts &&
    other.enumeration == enumeration &&
    other.fencedWrite == fencedWrite &&
    other.contentIdentity == contentIdentity &&
    other.conditionalDeletion == conditionalDeletion;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (enumeration.hashCode) +
    (fencedWrite.hashCode) +
    (contentIdentity.hashCode) +
    (conditionalDeletion.hashCode);

  @override
  String toString() => 'SyncEndpointCapabilityFacts[enumeration=$enumeration, fencedWrite=$fencedWrite, contentIdentity=$contentIdentity, conditionalDeletion=$conditionalDeletion]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'enumeration'] = this.enumeration;
      json[r'fencedWrite'] = this.fencedWrite;
      json[r'contentIdentity'] = this.contentIdentity;
      json[r'conditionalDeletion'] = this.conditionalDeletion;
    return json;
  }

  /// Returns a new [SyncEndpointCapabilityFacts] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncEndpointCapabilityFacts? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'enumeration'), 'Required key "SyncEndpointCapabilityFacts[enumeration]" is missing from JSON.');
        assert(json[r'enumeration'] != null, 'Required key "SyncEndpointCapabilityFacts[enumeration]" has a null value in JSON.');
        assert(json.containsKey(r'fencedWrite'), 'Required key "SyncEndpointCapabilityFacts[fencedWrite]" is missing from JSON.');
        assert(json[r'fencedWrite'] != null, 'Required key "SyncEndpointCapabilityFacts[fencedWrite]" has a null value in JSON.');
        assert(json.containsKey(r'contentIdentity'), 'Required key "SyncEndpointCapabilityFacts[contentIdentity]" is missing from JSON.');
        assert(json[r'contentIdentity'] != null, 'Required key "SyncEndpointCapabilityFacts[contentIdentity]" has a null value in JSON.');
        assert(json.containsKey(r'conditionalDeletion'), 'Required key "SyncEndpointCapabilityFacts[conditionalDeletion]" is missing from JSON.');
        assert(json[r'conditionalDeletion'] != null, 'Required key "SyncEndpointCapabilityFacts[conditionalDeletion]" has a null value in JSON.');
        return true;
      }());

      return SyncEndpointCapabilityFacts(
        enumeration: mapValueOfType<bool>(json, r'enumeration')!,
        fencedWrite: mapValueOfType<bool>(json, r'fencedWrite')!,
        contentIdentity: mapValueOfType<bool>(json, r'contentIdentity')!,
        conditionalDeletion: mapValueOfType<bool>(json, r'conditionalDeletion')!,
      );
    }
    return null;
  }

  static List<SyncEndpointCapabilityFacts> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncEndpointCapabilityFacts>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncEndpointCapabilityFacts.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncEndpointCapabilityFacts> mapFromJson(dynamic json) {
    final map = <String, SyncEndpointCapabilityFacts>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncEndpointCapabilityFacts.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncEndpointCapabilityFacts-objects as value to a dart map
  static Map<String, List<SyncEndpointCapabilityFacts>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncEndpointCapabilityFacts>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncEndpointCapabilityFacts.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'enumeration',
    'fencedWrite',
    'contentIdentity',
    'conditionalDeletion',
  };
}
