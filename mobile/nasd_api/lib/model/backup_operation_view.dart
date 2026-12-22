//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupOperationView {
  /// Returns a new [BackupOperationView] instance.
  BackupOperationView({
    required this.uid,
    required this.kind,
    required this.target,
    required this.state,
    required this.danger,
    required this.confirm,
    this.errorMessage,
    this.result,
  });

  String uid;

  String kind;

  String target;

  String state;

  String danger;

  String confirm;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? errorMessage;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? result;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupOperationView &&
    other.uid == uid &&
    other.kind == kind &&
    other.target == target &&
    other.state == state &&
    other.danger == danger &&
    other.confirm == confirm &&
    other.errorMessage == errorMessage &&
    other.result == result;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (kind.hashCode) +
    (target.hashCode) +
    (state.hashCode) +
    (danger.hashCode) +
    (confirm.hashCode) +
    (errorMessage == null ? 0 : errorMessage!.hashCode) +
    (result == null ? 0 : result!.hashCode);

  @override
  String toString() => 'BackupOperationView[uid=$uid, kind=$kind, target=$target, state=$state, danger=$danger, confirm=$confirm, errorMessage=$errorMessage, result=$result]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'kind'] = this.kind;
      json[r'target'] = this.target;
      json[r'state'] = this.state;
      json[r'danger'] = this.danger;
      json[r'confirm'] = this.confirm;
    if (this.errorMessage != null) {
      json[r'errorMessage'] = this.errorMessage;
    } else {
      json[r'errorMessage'] = null;
    }
    if (this.result != null) {
      json[r'result'] = this.result;
    } else {
      json[r'result'] = null;
    }
    return json;
  }

  /// Returns a new [BackupOperationView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupOperationView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "BackupOperationView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "BackupOperationView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "BackupOperationView[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "BackupOperationView[kind]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "BackupOperationView[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "BackupOperationView[target]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "BackupOperationView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "BackupOperationView[state]" has a null value in JSON.');
        assert(json.containsKey(r'danger'), 'Required key "BackupOperationView[danger]" is missing from JSON.');
        assert(json[r'danger'] != null, 'Required key "BackupOperationView[danger]" has a null value in JSON.');
        assert(json.containsKey(r'confirm'), 'Required key "BackupOperationView[confirm]" is missing from JSON.');
        assert(json[r'confirm'] != null, 'Required key "BackupOperationView[confirm]" has a null value in JSON.');
        return true;
      }());

      return BackupOperationView(
        uid: mapValueOfType<String>(json, r'uid')!,
        kind: mapValueOfType<String>(json, r'kind')!,
        target: mapValueOfType<String>(json, r'target')!,
        state: mapValueOfType<String>(json, r'state')!,
        danger: mapValueOfType<String>(json, r'danger')!,
        confirm: mapValueOfType<String>(json, r'confirm')!,
        errorMessage: mapValueOfType<String>(json, r'errorMessage'),
        result: mapValueOfType<String>(json, r'result'),
      );
    }
    return null;
  }

  static List<BackupOperationView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupOperationView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupOperationView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupOperationView> mapFromJson(dynamic json) {
    final map = <String, BackupOperationView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupOperationView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupOperationView-objects as value to a dart map
  static Map<String, List<BackupOperationView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupOperationView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupOperationView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'kind',
    'target',
    'state',
    'danger',
    'confirm',
  };
}
