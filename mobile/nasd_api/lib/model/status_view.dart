//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StatusView {
  /// Returns a new [StatusView] instance.
  StatusView({
    required this.collectedAt,
    this.cpuPercent,
    this.mem,
    this.temps = const [],
    this.disks = const [],
    this.ups,
    this.notes = const [],
  });

  String collectedAt;

  /// nil = 本样不可观察
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  double? cpuPercent;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  MemView? mem;

  List<TempView> temps;

  /// 空集 = 磁盘观察通道缺席(原因进 notes)
  List<DiskView> disks;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  UpsView? ups;

  List<String> notes;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StatusView &&
    other.collectedAt == collectedAt &&
    other.cpuPercent == cpuPercent &&
    other.mem == mem &&
    _deepEquality.equals(other.temps, temps) &&
    _deepEquality.equals(other.disks, disks) &&
    other.ups == ups &&
    _deepEquality.equals(other.notes, notes);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (collectedAt.hashCode) +
    (cpuPercent == null ? 0 : cpuPercent!.hashCode) +
    (mem == null ? 0 : mem!.hashCode) +
    (temps.hashCode) +
    (disks.hashCode) +
    (ups == null ? 0 : ups!.hashCode) +
    (notes.hashCode);

  @override
  String toString() => 'StatusView[collectedAt=$collectedAt, cpuPercent=$cpuPercent, mem=$mem, temps=$temps, disks=$disks, ups=$ups, notes=$notes]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'collectedAt'] = this.collectedAt;
    if (this.cpuPercent != null) {
      json[r'cpuPercent'] = this.cpuPercent;
    } else {
      json[r'cpuPercent'] = null;
    }
    if (this.mem != null) {
      json[r'mem'] = this.mem;
    } else {
      json[r'mem'] = null;
    }
      json[r'temps'] = this.temps;
      json[r'disks'] = this.disks;
    if (this.ups != null) {
      json[r'ups'] = this.ups;
    } else {
      json[r'ups'] = null;
    }
      json[r'notes'] = this.notes;
    return json;
  }

  /// Returns a new [StatusView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StatusView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'collectedAt'), 'Required key "StatusView[collectedAt]" is missing from JSON.');
        assert(json[r'collectedAt'] != null, 'Required key "StatusView[collectedAt]" has a null value in JSON.');
        assert(json.containsKey(r'temps'), 'Required key "StatusView[temps]" is missing from JSON.');
        assert(json[r'temps'] != null, 'Required key "StatusView[temps]" has a null value in JSON.');
        assert(json.containsKey(r'disks'), 'Required key "StatusView[disks]" is missing from JSON.');
        assert(json[r'disks'] != null, 'Required key "StatusView[disks]" has a null value in JSON.');
        return true;
      }());

      return StatusView(
        collectedAt: mapValueOfType<String>(json, r'collectedAt')!,
        cpuPercent: mapValueOfType<double>(json, r'cpuPercent'),
        mem: MemView.fromJson(json[r'mem']),
        temps: TempView.listFromJson(json[r'temps']),
        disks: DiskView.listFromJson(json[r'disks']),
        ups: UpsView.fromJson(json[r'ups']),
        notes: json[r'notes'] is Iterable
            ? (json[r'notes'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<StatusView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StatusView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StatusView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StatusView> mapFromJson(dynamic json) {
    final map = <String, StatusView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StatusView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StatusView-objects as value to a dart map
  static Map<String, List<StatusView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StatusView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StatusView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'collectedAt',
    'temps',
    'disks',
  };
}
