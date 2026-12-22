//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NotificationChannelsView {
  /// Returns a new [NotificationChannelsView] instance.
  NotificationChannelsView({
    this.channels = const [],
  });

  /// 注册名(升序;空注册表 = [];凭据永不过面)
  List<String> channels;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NotificationChannelsView &&
    _deepEquality.equals(other.channels, channels);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (channels.hashCode);

  @override
  String toString() => 'NotificationChannelsView[channels=$channels]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'channels'] = this.channels;
    return json;
  }

  /// Returns a new [NotificationChannelsView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NotificationChannelsView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'channels'), 'Required key "NotificationChannelsView[channels]" is missing from JSON.');
        assert(json[r'channels'] != null, 'Required key "NotificationChannelsView[channels]" has a null value in JSON.');
        return true;
      }());

      return NotificationChannelsView(
        channels: json[r'channels'] is Iterable
            ? (json[r'channels'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<NotificationChannelsView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NotificationChannelsView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NotificationChannelsView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NotificationChannelsView> mapFromJson(dynamic json) {
    final map = <String, NotificationChannelsView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NotificationChannelsView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NotificationChannelsView-objects as value to a dart map
  static Map<String, List<NotificationChannelsView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NotificationChannelsView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NotificationChannelsView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'channels',
  };
}
