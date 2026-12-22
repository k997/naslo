//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkRoute {
  /// Returns a new [NetworkRoute] instance.
  NetworkRoute({
    required this.default_,
    this.dst,
    this.via,
    required this.dev,
    this.proto,
    this.scope,
    this.src,
    required this.metric,
    this.linkDown,
  });

  bool default_;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? dst;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? via;

  String dev;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? proto;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? scope;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? src;

  int metric;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? linkDown;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkRoute &&
    other.default_ == default_ &&
    other.dst == dst &&
    other.via == via &&
    other.dev == dev &&
    other.proto == proto &&
    other.scope == scope &&
    other.src == src &&
    other.metric == metric &&
    other.linkDown == linkDown;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (default_.hashCode) +
    (dst == null ? 0 : dst!.hashCode) +
    (via == null ? 0 : via!.hashCode) +
    (dev.hashCode) +
    (proto == null ? 0 : proto!.hashCode) +
    (scope == null ? 0 : scope!.hashCode) +
    (src == null ? 0 : src!.hashCode) +
    (metric.hashCode) +
    (linkDown == null ? 0 : linkDown!.hashCode);

  @override
  String toString() => 'NetworkRoute[default_=$default_, dst=$dst, via=$via, dev=$dev, proto=$proto, scope=$scope, src=$src, metric=$metric, linkDown=$linkDown]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'default'] = this.default_;
    if (this.dst != null) {
      json[r'dst'] = this.dst;
    } else {
      json[r'dst'] = null;
    }
    if (this.via != null) {
      json[r'via'] = this.via;
    } else {
      json[r'via'] = null;
    }
      json[r'dev'] = this.dev;
    if (this.proto != null) {
      json[r'proto'] = this.proto;
    } else {
      json[r'proto'] = null;
    }
    if (this.scope != null) {
      json[r'scope'] = this.scope;
    } else {
      json[r'scope'] = null;
    }
    if (this.src != null) {
      json[r'src'] = this.src;
    } else {
      json[r'src'] = null;
    }
      json[r'metric'] = this.metric;
    if (this.linkDown != null) {
      json[r'linkDown'] = this.linkDown;
    } else {
      json[r'linkDown'] = null;
    }
    return json;
  }

  /// Returns a new [NetworkRoute] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkRoute? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'default'), 'Required key "NetworkRoute[default]" is missing from JSON.');
        assert(json[r'default'] != null, 'Required key "NetworkRoute[default]" has a null value in JSON.');
        assert(json.containsKey(r'dev'), 'Required key "NetworkRoute[dev]" is missing from JSON.');
        assert(json[r'dev'] != null, 'Required key "NetworkRoute[dev]" has a null value in JSON.');
        assert(json.containsKey(r'metric'), 'Required key "NetworkRoute[metric]" is missing from JSON.');
        assert(json[r'metric'] != null, 'Required key "NetworkRoute[metric]" has a null value in JSON.');
        return true;
      }());

      return NetworkRoute(
        default_: mapValueOfType<bool>(json, r'default')!,
        dst: mapValueOfType<String>(json, r'dst'),
        via: mapValueOfType<String>(json, r'via'),
        dev: mapValueOfType<String>(json, r'dev')!,
        proto: mapValueOfType<String>(json, r'proto'),
        scope: mapValueOfType<String>(json, r'scope'),
        src: mapValueOfType<String>(json, r'src'),
        metric: mapValueOfType<int>(json, r'metric')!,
        linkDown: mapValueOfType<bool>(json, r'linkDown'),
      );
    }
    return null;
  }

  static List<NetworkRoute> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkRoute>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkRoute.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkRoute> mapFromJson(dynamic json) {
    final map = <String, NetworkRoute>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkRoute.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkRoute-objects as value to a dart map
  static Map<String, List<NetworkRoute>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkRoute>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkRoute.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'default',
    'dev',
    'metric',
  };
}
