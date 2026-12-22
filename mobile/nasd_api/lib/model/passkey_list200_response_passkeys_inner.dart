//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PasskeyList200ResponsePasskeysInner {
  /// Returns a new [PasskeyList200ResponsePasskeysInner] instance.
  PasskeyList200ResponsePasskeysInner({
    this.id,
    this.label,
    this.aaguid,
    this.transports = const [],
    this.backupEligible,
    this.backupState,
    this.signCount,
    this.createdAt,
    this.lastUsedAt,
  });

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? id;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? label;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? aaguid;

  List<String> transports;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? backupEligible;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? backupState;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? signCount;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? createdAt;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? lastUsedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PasskeyList200ResponsePasskeysInner &&
    other.id == id &&
    other.label == label &&
    other.aaguid == aaguid &&
    _deepEquality.equals(other.transports, transports) &&
    other.backupEligible == backupEligible &&
    other.backupState == backupState &&
    other.signCount == signCount &&
    other.createdAt == createdAt &&
    other.lastUsedAt == lastUsedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id == null ? 0 : id!.hashCode) +
    (label == null ? 0 : label!.hashCode) +
    (aaguid == null ? 0 : aaguid!.hashCode) +
    (transports.hashCode) +
    (backupEligible == null ? 0 : backupEligible!.hashCode) +
    (backupState == null ? 0 : backupState!.hashCode) +
    (signCount == null ? 0 : signCount!.hashCode) +
    (createdAt == null ? 0 : createdAt!.hashCode) +
    (lastUsedAt == null ? 0 : lastUsedAt!.hashCode);

  @override
  String toString() => 'PasskeyList200ResponsePasskeysInner[id=$id, label=$label, aaguid=$aaguid, transports=$transports, backupEligible=$backupEligible, backupState=$backupState, signCount=$signCount, createdAt=$createdAt, lastUsedAt=$lastUsedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.id != null) {
      json[r'id'] = this.id;
    } else {
      json[r'id'] = null;
    }
    if (this.label != null) {
      json[r'label'] = this.label;
    } else {
      json[r'label'] = null;
    }
    if (this.aaguid != null) {
      json[r'aaguid'] = this.aaguid;
    } else {
      json[r'aaguid'] = null;
    }
      json[r'transports'] = this.transports;
    if (this.backupEligible != null) {
      json[r'backupEligible'] = this.backupEligible;
    } else {
      json[r'backupEligible'] = null;
    }
    if (this.backupState != null) {
      json[r'backupState'] = this.backupState;
    } else {
      json[r'backupState'] = null;
    }
    if (this.signCount != null) {
      json[r'signCount'] = this.signCount;
    } else {
      json[r'signCount'] = null;
    }
    if (this.createdAt != null) {
      json[r'createdAt'] = this.createdAt;
    } else {
      json[r'createdAt'] = null;
    }
    if (this.lastUsedAt != null) {
      json[r'lastUsedAt'] = this.lastUsedAt;
    } else {
      json[r'lastUsedAt'] = null;
    }
    return json;
  }

  /// Returns a new [PasskeyList200ResponsePasskeysInner] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PasskeyList200ResponsePasskeysInner? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return PasskeyList200ResponsePasskeysInner(
        id: mapValueOfType<String>(json, r'id'),
        label: mapValueOfType<String>(json, r'label'),
        aaguid: mapValueOfType<String>(json, r'aaguid'),
        transports: json[r'transports'] is Iterable
            ? (json[r'transports'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        backupEligible: mapValueOfType<bool>(json, r'backupEligible'),
        backupState: mapValueOfType<bool>(json, r'backupState'),
        signCount: mapValueOfType<int>(json, r'signCount'),
        createdAt: mapValueOfType<String>(json, r'createdAt'),
        lastUsedAt: mapValueOfType<String>(json, r'lastUsedAt'),
      );
    }
    return null;
  }

  static List<PasskeyList200ResponsePasskeysInner> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PasskeyList200ResponsePasskeysInner>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PasskeyList200ResponsePasskeysInner.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PasskeyList200ResponsePasskeysInner> mapFromJson(dynamic json) {
    final map = <String, PasskeyList200ResponsePasskeysInner>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PasskeyList200ResponsePasskeysInner.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PasskeyList200ResponsePasskeysInner-objects as value to a dart map
  static Map<String, List<PasskeyList200ResponsePasskeysInner>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PasskeyList200ResponsePasskeysInner>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PasskeyList200ResponsePasskeysInner.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
