//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NotificationRuleSpec {
  /// Returns a new [NotificationRuleSpec] instance.
  NotificationRuleSpec({
    required this.name,
    required this.recipient,
    required this.channel,
    required this.selector,
  });

  String name;

  String recipient;

  String channel;

  NotificationRuleSelector selector;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NotificationRuleSpec &&
    other.name == name &&
    other.recipient == recipient &&
    other.channel == channel &&
    other.selector == selector;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (recipient.hashCode) +
    (channel.hashCode) +
    (selector.hashCode);

  @override
  String toString() => 'NotificationRuleSpec[name=$name, recipient=$recipient, channel=$channel, selector=$selector]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'recipient'] = this.recipient;
      json[r'channel'] = this.channel;
      json[r'selector'] = this.selector;
    return json;
  }

  /// Returns a new [NotificationRuleSpec] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NotificationRuleSpec? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "NotificationRuleSpec[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "NotificationRuleSpec[name]" has a null value in JSON.');
        assert(json.containsKey(r'recipient'), 'Required key "NotificationRuleSpec[recipient]" is missing from JSON.');
        assert(json[r'recipient'] != null, 'Required key "NotificationRuleSpec[recipient]" has a null value in JSON.');
        assert(json.containsKey(r'channel'), 'Required key "NotificationRuleSpec[channel]" is missing from JSON.');
        assert(json[r'channel'] != null, 'Required key "NotificationRuleSpec[channel]" has a null value in JSON.');
        assert(json.containsKey(r'selector'), 'Required key "NotificationRuleSpec[selector]" is missing from JSON.');
        assert(json[r'selector'] != null, 'Required key "NotificationRuleSpec[selector]" has a null value in JSON.');
        return true;
      }());

      return NotificationRuleSpec(
        name: mapValueOfType<String>(json, r'name')!,
        recipient: mapValueOfType<String>(json, r'recipient')!,
        channel: mapValueOfType<String>(json, r'channel')!,
        selector: NotificationRuleSelector.fromJson(json[r'selector'])!,
      );
    }
    return null;
  }

  static List<NotificationRuleSpec> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NotificationRuleSpec>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NotificationRuleSpec.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NotificationRuleSpec> mapFromJson(dynamic json) {
    final map = <String, NotificationRuleSpec>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NotificationRuleSpec.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NotificationRuleSpec-objects as value to a dart map
  static Map<String, List<NotificationRuleSpec>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NotificationRuleSpec>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NotificationRuleSpec.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'recipient',
    'channel',
    'selector',
  };
}
