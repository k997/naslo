//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NotificationRule {
  /// Returns a new [NotificationRule] instance.
  NotificationRule({
    required this.uid,
    required this.name,
    required this.recipient,
    required this.channel,
    required this.selector,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  String name;

  String recipient;

  String channel;

  NotificationRuleSelector selector;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NotificationRule &&
    other.uid == uid &&
    other.name == name &&
    other.recipient == recipient &&
    other.channel == channel &&
    other.selector == selector &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (recipient.hashCode) +
    (channel.hashCode) +
    (selector.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'NotificationRule[uid=$uid, name=$name, recipient=$recipient, channel=$channel, selector=$selector, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'recipient'] = this.recipient;
      json[r'channel'] = this.channel;
      json[r'selector'] = this.selector;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [NotificationRule] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NotificationRule? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "NotificationRule[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "NotificationRule[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "NotificationRule[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "NotificationRule[name]" has a null value in JSON.');
        assert(json.containsKey(r'recipient'), 'Required key "NotificationRule[recipient]" is missing from JSON.');
        assert(json[r'recipient'] != null, 'Required key "NotificationRule[recipient]" has a null value in JSON.');
        assert(json.containsKey(r'channel'), 'Required key "NotificationRule[channel]" is missing from JSON.');
        assert(json[r'channel'] != null, 'Required key "NotificationRule[channel]" has a null value in JSON.');
        assert(json.containsKey(r'selector'), 'Required key "NotificationRule[selector]" is missing from JSON.');
        assert(json[r'selector'] != null, 'Required key "NotificationRule[selector]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "NotificationRule[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "NotificationRule[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "NotificationRule[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "NotificationRule[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return NotificationRule(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        recipient: mapValueOfType<String>(json, r'recipient')!,
        channel: mapValueOfType<String>(json, r'channel')!,
        selector: NotificationRuleSelector.fromJson(json[r'selector'])!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<NotificationRule> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NotificationRule>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NotificationRule.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NotificationRule> mapFromJson(dynamic json) {
    final map = <String, NotificationRule>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NotificationRule.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NotificationRule-objects as value to a dart map
  static Map<String, List<NotificationRule>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NotificationRule>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NotificationRule.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'name',
    'recipient',
    'channel',
    'selector',
    'createdAt',
    'updatedAt',
  };
}
