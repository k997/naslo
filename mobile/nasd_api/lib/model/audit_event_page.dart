//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AuditEventPage {
  /// Returns a new [AuditEventPage] instance.
  AuditEventPage({
    this.events = const [],
    required this.hasMore,
    this.nextAfterAt,
    this.nextAfterId,
  });

  List<AuditEvent> events;

  bool hasMore;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? nextAfterAt;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? nextAfterId;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AuditEventPage &&
    _deepEquality.equals(other.events, events) &&
    other.hasMore == hasMore &&
    other.nextAfterAt == nextAfterAt &&
    other.nextAfterId == nextAfterId;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (events.hashCode) +
    (hasMore.hashCode) +
    (nextAfterAt == null ? 0 : nextAfterAt!.hashCode) +
    (nextAfterId == null ? 0 : nextAfterId!.hashCode);

  @override
  String toString() => 'AuditEventPage[events=$events, hasMore=$hasMore, nextAfterAt=$nextAfterAt, nextAfterId=$nextAfterId]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'events'] = this.events;
      json[r'hasMore'] = this.hasMore;
    if (this.nextAfterAt != null) {
      json[r'nextAfterAt'] = this.nextAfterAt;
    } else {
      json[r'nextAfterAt'] = null;
    }
    if (this.nextAfterId != null) {
      json[r'nextAfterId'] = this.nextAfterId;
    } else {
      json[r'nextAfterId'] = null;
    }
    return json;
  }

  /// Returns a new [AuditEventPage] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AuditEventPage? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'events'), 'Required key "AuditEventPage[events]" is missing from JSON.');
        assert(json[r'events'] != null, 'Required key "AuditEventPage[events]" has a null value in JSON.');
        assert(json.containsKey(r'hasMore'), 'Required key "AuditEventPage[hasMore]" is missing from JSON.');
        assert(json[r'hasMore'] != null, 'Required key "AuditEventPage[hasMore]" has a null value in JSON.');
        return true;
      }());

      return AuditEventPage(
        events: AuditEvent.listFromJson(json[r'events']),
        hasMore: mapValueOfType<bool>(json, r'hasMore')!,
        nextAfterAt: mapValueOfType<String>(json, r'nextAfterAt'),
        nextAfterId: mapValueOfType<String>(json, r'nextAfterId'),
      );
    }
    return null;
  }

  static List<AuditEventPage> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AuditEventPage>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AuditEventPage.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AuditEventPage> mapFromJson(dynamic json) {
    final map = <String, AuditEventPage>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AuditEventPage.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AuditEventPage-objects as value to a dart map
  static Map<String, List<AuditEventPage>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AuditEventPage>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AuditEventPage.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'events',
    'hasMore',
  };
}
