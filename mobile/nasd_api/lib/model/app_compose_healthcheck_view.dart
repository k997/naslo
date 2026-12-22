//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppComposeHealthcheckView {
  /// Returns a new [AppComposeHealthcheckView] instance.
  AppComposeHealthcheckView({
    this.test = const [],
    this.interval,
    this.timeout,
    this.startPeriod,
    this.retries,
    this.disable,
  });

  List<String> test;

  /// Go 时长串;省略 = 未声明
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? interval;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? timeout;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? startPeriod;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? retries;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? disable;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppComposeHealthcheckView &&
    _deepEquality.equals(other.test, test) &&
    other.interval == interval &&
    other.timeout == timeout &&
    other.startPeriod == startPeriod &&
    other.retries == retries &&
    other.disable == disable;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (test.hashCode) +
    (interval == null ? 0 : interval!.hashCode) +
    (timeout == null ? 0 : timeout!.hashCode) +
    (startPeriod == null ? 0 : startPeriod!.hashCode) +
    (retries == null ? 0 : retries!.hashCode) +
    (disable == null ? 0 : disable!.hashCode);

  @override
  String toString() => 'AppComposeHealthcheckView[test=$test, interval=$interval, timeout=$timeout, startPeriod=$startPeriod, retries=$retries, disable=$disable]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'test'] = this.test;
    if (this.interval != null) {
      json[r'interval'] = this.interval;
    } else {
      json[r'interval'] = null;
    }
    if (this.timeout != null) {
      json[r'timeout'] = this.timeout;
    } else {
      json[r'timeout'] = null;
    }
    if (this.startPeriod != null) {
      json[r'startPeriod'] = this.startPeriod;
    } else {
      json[r'startPeriod'] = null;
    }
    if (this.retries != null) {
      json[r'retries'] = this.retries;
    } else {
      json[r'retries'] = null;
    }
    if (this.disable != null) {
      json[r'disable'] = this.disable;
    } else {
      json[r'disable'] = null;
    }
    return json;
  }

  /// Returns a new [AppComposeHealthcheckView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppComposeHealthcheckView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return AppComposeHealthcheckView(
        test: json[r'test'] is Iterable
            ? (json[r'test'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        interval: mapValueOfType<String>(json, r'interval'),
        timeout: mapValueOfType<String>(json, r'timeout'),
        startPeriod: mapValueOfType<String>(json, r'startPeriod'),
        retries: mapValueOfType<int>(json, r'retries'),
        disable: mapValueOfType<bool>(json, r'disable'),
      );
    }
    return null;
  }

  static List<AppComposeHealthcheckView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppComposeHealthcheckView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppComposeHealthcheckView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppComposeHealthcheckView> mapFromJson(dynamic json) {
    final map = <String, AppComposeHealthcheckView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppComposeHealthcheckView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppComposeHealthcheckView-objects as value to a dart map
  static Map<String, List<AppComposeHealthcheckView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppComposeHealthcheckView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppComposeHealthcheckView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
