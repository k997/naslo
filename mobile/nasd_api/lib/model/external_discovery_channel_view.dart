//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalDiscoveryChannelView {
  /// Returns a new [ExternalDiscoveryChannelView] instance.
  ExternalDiscoveryChannelView({
    required this.channel,
    required this.available,
    required this.reason,
    this.detail,
    required this.linesSeen,
    required this.rowsEmitted,
    required this.unrecognized,
  });

  String channel;

  bool available;

  /// AVAILABLE/BINARY_ABSENT/NO_FILES/PARSER_UNPINNED/SCAN_FAILED/TRUNCATED(通道自身可用性事实,降级如实)
  String reason;

  /// 人读细节(缺席原因等;凭据与内容永不入此字段)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  int linesSeen;

  int rowsEmitted;

  /// 未识别行只计数不投影(视图声明自己没展示什么)
  int unrecognized;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalDiscoveryChannelView &&
    other.channel == channel &&
    other.available == available &&
    other.reason == reason &&
    other.detail == detail &&
    other.linesSeen == linesSeen &&
    other.rowsEmitted == rowsEmitted &&
    other.unrecognized == unrecognized;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (channel.hashCode) +
    (available.hashCode) +
    (reason.hashCode) +
    (detail == null ? 0 : detail!.hashCode) +
    (linesSeen.hashCode) +
    (rowsEmitted.hashCode) +
    (unrecognized.hashCode);

  @override
  String toString() => 'ExternalDiscoveryChannelView[channel=$channel, available=$available, reason=$reason, detail=$detail, linesSeen=$linesSeen, rowsEmitted=$rowsEmitted, unrecognized=$unrecognized]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'channel'] = this.channel;
      json[r'available'] = this.available;
      json[r'reason'] = this.reason;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
      json[r'linesSeen'] = this.linesSeen;
      json[r'rowsEmitted'] = this.rowsEmitted;
      json[r'unrecognized'] = this.unrecognized;
    return json;
  }

  /// Returns a new [ExternalDiscoveryChannelView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalDiscoveryChannelView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'channel'), 'Required key "ExternalDiscoveryChannelView[channel]" is missing from JSON.');
        assert(json[r'channel'] != null, 'Required key "ExternalDiscoveryChannelView[channel]" has a null value in JSON.');
        assert(json.containsKey(r'available'), 'Required key "ExternalDiscoveryChannelView[available]" is missing from JSON.');
        assert(json[r'available'] != null, 'Required key "ExternalDiscoveryChannelView[available]" has a null value in JSON.');
        assert(json.containsKey(r'reason'), 'Required key "ExternalDiscoveryChannelView[reason]" is missing from JSON.');
        assert(json[r'reason'] != null, 'Required key "ExternalDiscoveryChannelView[reason]" has a null value in JSON.');
        assert(json.containsKey(r'linesSeen'), 'Required key "ExternalDiscoveryChannelView[linesSeen]" is missing from JSON.');
        assert(json[r'linesSeen'] != null, 'Required key "ExternalDiscoveryChannelView[linesSeen]" has a null value in JSON.');
        assert(json.containsKey(r'rowsEmitted'), 'Required key "ExternalDiscoveryChannelView[rowsEmitted]" is missing from JSON.');
        assert(json[r'rowsEmitted'] != null, 'Required key "ExternalDiscoveryChannelView[rowsEmitted]" has a null value in JSON.');
        assert(json.containsKey(r'unrecognized'), 'Required key "ExternalDiscoveryChannelView[unrecognized]" is missing from JSON.');
        assert(json[r'unrecognized'] != null, 'Required key "ExternalDiscoveryChannelView[unrecognized]" has a null value in JSON.');
        return true;
      }());

      return ExternalDiscoveryChannelView(
        channel: mapValueOfType<String>(json, r'channel')!,
        available: mapValueOfType<bool>(json, r'available')!,
        reason: mapValueOfType<String>(json, r'reason')!,
        detail: mapValueOfType<String>(json, r'detail'),
        linesSeen: mapValueOfType<int>(json, r'linesSeen')!,
        rowsEmitted: mapValueOfType<int>(json, r'rowsEmitted')!,
        unrecognized: mapValueOfType<int>(json, r'unrecognized')!,
      );
    }
    return null;
  }

  static List<ExternalDiscoveryChannelView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalDiscoveryChannelView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalDiscoveryChannelView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalDiscoveryChannelView> mapFromJson(dynamic json) {
    final map = <String, ExternalDiscoveryChannelView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalDiscoveryChannelView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalDiscoveryChannelView-objects as value to a dart map
  static Map<String, List<ExternalDiscoveryChannelView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalDiscoveryChannelView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalDiscoveryChannelView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'channel',
    'available',
    'reason',
    'linesSeen',
    'rowsEmitted',
    'unrecognized',
  };
}
