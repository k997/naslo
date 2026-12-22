//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalDiscoveriesView {
  /// Returns a new [ExternalDiscoveriesView] instance.
  ExternalDiscoveriesView({
    this.discoveries = const [],
    this.channels = const [],
  });

  /// 发现行(发现行不是登记行——纯读投影,零持久化,不进 externalrepo 账本)
  List<ExternalBackupDiscoveryView> discoveries;

  /// 每条已接线通道一条盘点行(降级词如实,不静默降级)
  List<ExternalDiscoveryChannelView> channels;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalDiscoveriesView &&
    _deepEquality.equals(other.discoveries, discoveries) &&
    _deepEquality.equals(other.channels, channels);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (discoveries.hashCode) +
    (channels.hashCode);

  @override
  String toString() => 'ExternalDiscoveriesView[discoveries=$discoveries, channels=$channels]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'discoveries'] = this.discoveries;
      json[r'channels'] = this.channels;
    return json;
  }

  /// Returns a new [ExternalDiscoveriesView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalDiscoveriesView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'discoveries'), 'Required key "ExternalDiscoveriesView[discoveries]" is missing from JSON.');
        assert(json[r'discoveries'] != null, 'Required key "ExternalDiscoveriesView[discoveries]" has a null value in JSON.');
        assert(json.containsKey(r'channels'), 'Required key "ExternalDiscoveriesView[channels]" is missing from JSON.');
        assert(json[r'channels'] != null, 'Required key "ExternalDiscoveriesView[channels]" has a null value in JSON.');
        return true;
      }());

      return ExternalDiscoveriesView(
        discoveries: ExternalBackupDiscoveryView.listFromJson(json[r'discoveries']),
        channels: ExternalDiscoveryChannelView.listFromJson(json[r'channels']),
      );
    }
    return null;
  }

  static List<ExternalDiscoveriesView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalDiscoveriesView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalDiscoveriesView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalDiscoveriesView> mapFromJson(dynamic json) {
    final map = <String, ExternalDiscoveriesView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalDiscoveriesView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalDiscoveriesView-objects as value to a dart map
  static Map<String, List<ExternalDiscoveriesView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalDiscoveriesView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalDiscoveriesView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'discoveries',
    'channels',
  };
}
