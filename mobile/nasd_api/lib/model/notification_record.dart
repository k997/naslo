//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NotificationRecord {
  /// Returns a new [NotificationRecord] instance.
  NotificationRecord({
    required this.uid,
    required this.kind,
    this.incidentKey,
    required this.title,
    required this.body,
    required this.severity,
    this.subjectRef,
    this.recipient,
    this.channel,
    required this.state,
    required this.attempts,
    required this.occurrences,
    this.lastError,
    this.readAt,
    this.sentAt,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  String kind;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? incidentKey;

  String title;

  String body;

  String severity;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? subjectRef;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? recipient;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? channel;

  String state;

  int attempts;

  /// 合并窗吸收的次数
  int occurrences;

  /// 渠道错误原文逐字(uty.6 纪律)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? lastError;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? readAt;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? sentAt;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NotificationRecord &&
    other.uid == uid &&
    other.kind == kind &&
    other.incidentKey == incidentKey &&
    other.title == title &&
    other.body == body &&
    other.severity == severity &&
    other.subjectRef == subjectRef &&
    other.recipient == recipient &&
    other.channel == channel &&
    other.state == state &&
    other.attempts == attempts &&
    other.occurrences == occurrences &&
    other.lastError == lastError &&
    other.readAt == readAt &&
    other.sentAt == sentAt &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (kind.hashCode) +
    (incidentKey == null ? 0 : incidentKey!.hashCode) +
    (title.hashCode) +
    (body.hashCode) +
    (severity.hashCode) +
    (subjectRef == null ? 0 : subjectRef!.hashCode) +
    (recipient == null ? 0 : recipient!.hashCode) +
    (channel == null ? 0 : channel!.hashCode) +
    (state.hashCode) +
    (attempts.hashCode) +
    (occurrences.hashCode) +
    (lastError == null ? 0 : lastError!.hashCode) +
    (readAt == null ? 0 : readAt!.hashCode) +
    (sentAt == null ? 0 : sentAt!.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'NotificationRecord[uid=$uid, kind=$kind, incidentKey=$incidentKey, title=$title, body=$body, severity=$severity, subjectRef=$subjectRef, recipient=$recipient, channel=$channel, state=$state, attempts=$attempts, occurrences=$occurrences, lastError=$lastError, readAt=$readAt, sentAt=$sentAt, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'kind'] = this.kind;
    if (this.incidentKey != null) {
      json[r'incidentKey'] = this.incidentKey;
    } else {
      json[r'incidentKey'] = null;
    }
      json[r'title'] = this.title;
      json[r'body'] = this.body;
      json[r'severity'] = this.severity;
    if (this.subjectRef != null) {
      json[r'subjectRef'] = this.subjectRef;
    } else {
      json[r'subjectRef'] = null;
    }
    if (this.recipient != null) {
      json[r'recipient'] = this.recipient;
    } else {
      json[r'recipient'] = null;
    }
    if (this.channel != null) {
      json[r'channel'] = this.channel;
    } else {
      json[r'channel'] = null;
    }
      json[r'state'] = this.state;
      json[r'attempts'] = this.attempts;
      json[r'occurrences'] = this.occurrences;
    if (this.lastError != null) {
      json[r'lastError'] = this.lastError;
    } else {
      json[r'lastError'] = null;
    }
    if (this.readAt != null) {
      json[r'readAt'] = this.readAt;
    } else {
      json[r'readAt'] = null;
    }
    if (this.sentAt != null) {
      json[r'sentAt'] = this.sentAt;
    } else {
      json[r'sentAt'] = null;
    }
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [NotificationRecord] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NotificationRecord? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "NotificationRecord[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "NotificationRecord[uid]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "NotificationRecord[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "NotificationRecord[kind]" has a null value in JSON.');
        assert(json.containsKey(r'title'), 'Required key "NotificationRecord[title]" is missing from JSON.');
        assert(json[r'title'] != null, 'Required key "NotificationRecord[title]" has a null value in JSON.');
        assert(json.containsKey(r'body'), 'Required key "NotificationRecord[body]" is missing from JSON.');
        assert(json[r'body'] != null, 'Required key "NotificationRecord[body]" has a null value in JSON.');
        assert(json.containsKey(r'severity'), 'Required key "NotificationRecord[severity]" is missing from JSON.');
        assert(json[r'severity'] != null, 'Required key "NotificationRecord[severity]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "NotificationRecord[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "NotificationRecord[state]" has a null value in JSON.');
        assert(json.containsKey(r'attempts'), 'Required key "NotificationRecord[attempts]" is missing from JSON.');
        assert(json[r'attempts'] != null, 'Required key "NotificationRecord[attempts]" has a null value in JSON.');
        assert(json.containsKey(r'occurrences'), 'Required key "NotificationRecord[occurrences]" is missing from JSON.');
        assert(json[r'occurrences'] != null, 'Required key "NotificationRecord[occurrences]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "NotificationRecord[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "NotificationRecord[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "NotificationRecord[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "NotificationRecord[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return NotificationRecord(
        uid: mapValueOfType<String>(json, r'uid')!,
        kind: mapValueOfType<String>(json, r'kind')!,
        incidentKey: mapValueOfType<String>(json, r'incidentKey'),
        title: mapValueOfType<String>(json, r'title')!,
        body: mapValueOfType<String>(json, r'body')!,
        severity: mapValueOfType<String>(json, r'severity')!,
        subjectRef: mapValueOfType<String>(json, r'subjectRef'),
        recipient: mapValueOfType<String>(json, r'recipient'),
        channel: mapValueOfType<String>(json, r'channel'),
        state: mapValueOfType<String>(json, r'state')!,
        attempts: mapValueOfType<int>(json, r'attempts')!,
        occurrences: mapValueOfType<int>(json, r'occurrences')!,
        lastError: mapValueOfType<String>(json, r'lastError'),
        readAt: mapValueOfType<String>(json, r'readAt'),
        sentAt: mapValueOfType<String>(json, r'sentAt'),
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<NotificationRecord> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NotificationRecord>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NotificationRecord.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NotificationRecord> mapFromJson(dynamic json) {
    final map = <String, NotificationRecord>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NotificationRecord.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NotificationRecord-objects as value to a dart map
  static Map<String, List<NotificationRecord>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NotificationRecord>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NotificationRecord.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'kind',
    'title',
    'body',
    'severity',
    'state',
    'attempts',
    'occurrences',
    'createdAt',
    'updatedAt',
  };
}
