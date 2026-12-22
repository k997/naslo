//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AuditEvent {
  /// Returns a new [AuditEvent] instance.
  AuditEvent({
    required this.id,
    required this.at,
    required this.source_,
    this.actorId,
    required this.action,
    this.target,
    required this.result,
    this.details = const {},
    required this.createdAt,
  });

  String id;

  String at;

  String source_;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? actorId;

  String action;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? target;

  String result;

  Map<String, String> details;

  String createdAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AuditEvent &&
    other.id == id &&
    other.at == at &&
    other.source_ == source_ &&
    other.actorId == actorId &&
    other.action == action &&
    other.target == target &&
    other.result == result &&
    _deepEquality.equals(other.details, details) &&
    other.createdAt == createdAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (at.hashCode) +
    (source_.hashCode) +
    (actorId == null ? 0 : actorId!.hashCode) +
    (action.hashCode) +
    (target == null ? 0 : target!.hashCode) +
    (result.hashCode) +
    (details.hashCode) +
    (createdAt.hashCode);

  @override
  String toString() => 'AuditEvent[id=$id, at=$at, source_=$source_, actorId=$actorId, action=$action, target=$target, result=$result, details=$details, createdAt=$createdAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'at'] = this.at;
      json[r'source'] = this.source_;
    if (this.actorId != null) {
      json[r'actorId'] = this.actorId;
    } else {
      json[r'actorId'] = null;
    }
      json[r'action'] = this.action;
    if (this.target != null) {
      json[r'target'] = this.target;
    } else {
      json[r'target'] = null;
    }
      json[r'result'] = this.result;
      json[r'details'] = this.details;
      json[r'createdAt'] = this.createdAt;
    return json;
  }

  /// Returns a new [AuditEvent] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AuditEvent? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "AuditEvent[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "AuditEvent[id]" has a null value in JSON.');
        assert(json.containsKey(r'at'), 'Required key "AuditEvent[at]" is missing from JSON.');
        assert(json[r'at'] != null, 'Required key "AuditEvent[at]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "AuditEvent[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "AuditEvent[source]" has a null value in JSON.');
        assert(json.containsKey(r'action'), 'Required key "AuditEvent[action]" is missing from JSON.');
        assert(json[r'action'] != null, 'Required key "AuditEvent[action]" has a null value in JSON.');
        assert(json.containsKey(r'result'), 'Required key "AuditEvent[result]" is missing from JSON.');
        assert(json[r'result'] != null, 'Required key "AuditEvent[result]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "AuditEvent[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "AuditEvent[createdAt]" has a null value in JSON.');
        return true;
      }());

      return AuditEvent(
        id: mapValueOfType<String>(json, r'id')!,
        at: mapValueOfType<String>(json, r'at')!,
        source_: mapValueOfType<String>(json, r'source')!,
        actorId: mapValueOfType<String>(json, r'actorId'),
        action: mapValueOfType<String>(json, r'action')!,
        target: mapValueOfType<String>(json, r'target'),
        result: mapValueOfType<String>(json, r'result')!,
        details: mapCastOfType<String, String>(json, r'details') ?? const {},
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
      );
    }
    return null;
  }

  static List<AuditEvent> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AuditEvent>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AuditEvent.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AuditEvent> mapFromJson(dynamic json) {
    final map = <String, AuditEvent>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AuditEvent.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AuditEvent-objects as value to a dart map
  static Map<String, List<AuditEvent>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AuditEvent>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AuditEvent.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'at',
    'source',
    'action',
    'result',
    'createdAt',
  };
}
