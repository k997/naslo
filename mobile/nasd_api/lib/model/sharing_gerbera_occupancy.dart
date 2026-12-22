//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingGerberaOccupancy {
  /// Returns a new [SharingGerberaOccupancy] instance.
  SharingGerberaOccupancy({
    required this.udpOccupied,
    this.udpHolders = const [],
    required this.tcpOccupied,
    this.tcpHolders = const [],
    this.unreadableRows,
  });

  bool udpOccupied;

  List<String> udpHolders;

  bool tcpOccupied;

  List<String> tcpHolders;

  /// 不符合已知形状的 ss 行数(证据没赚到
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? unreadableRows;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingGerberaOccupancy &&
    other.udpOccupied == udpOccupied &&
    _deepEquality.equals(other.udpHolders, udpHolders) &&
    other.tcpOccupied == tcpOccupied &&
    _deepEquality.equals(other.tcpHolders, tcpHolders) &&
    other.unreadableRows == unreadableRows;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (udpOccupied.hashCode) +
    (udpHolders.hashCode) +
    (tcpOccupied.hashCode) +
    (tcpHolders.hashCode) +
    (unreadableRows == null ? 0 : unreadableRows!.hashCode);

  @override
  String toString() => 'SharingGerberaOccupancy[udpOccupied=$udpOccupied, udpHolders=$udpHolders, tcpOccupied=$tcpOccupied, tcpHolders=$tcpHolders, unreadableRows=$unreadableRows]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'udpOccupied'] = this.udpOccupied;
      json[r'udpHolders'] = this.udpHolders;
      json[r'tcpOccupied'] = this.tcpOccupied;
      json[r'tcpHolders'] = this.tcpHolders;
    if (this.unreadableRows != null) {
      json[r'unreadableRows'] = this.unreadableRows;
    } else {
      json[r'unreadableRows'] = null;
    }
    return json;
  }

  /// Returns a new [SharingGerberaOccupancy] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingGerberaOccupancy? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'udpOccupied'), 'Required key "SharingGerberaOccupancy[udpOccupied]" is missing from JSON.');
        assert(json[r'udpOccupied'] != null, 'Required key "SharingGerberaOccupancy[udpOccupied]" has a null value in JSON.');
        assert(json.containsKey(r'tcpOccupied'), 'Required key "SharingGerberaOccupancy[tcpOccupied]" is missing from JSON.');
        assert(json[r'tcpOccupied'] != null, 'Required key "SharingGerberaOccupancy[tcpOccupied]" has a null value in JSON.');
        return true;
      }());

      return SharingGerberaOccupancy(
        udpOccupied: mapValueOfType<bool>(json, r'udpOccupied')!,
        udpHolders: json[r'udpHolders'] is Iterable
            ? (json[r'udpHolders'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        tcpOccupied: mapValueOfType<bool>(json, r'tcpOccupied')!,
        tcpHolders: json[r'tcpHolders'] is Iterable
            ? (json[r'tcpHolders'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        unreadableRows: mapValueOfType<int>(json, r'unreadableRows'),
      );
    }
    return null;
  }

  static List<SharingGerberaOccupancy> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingGerberaOccupancy>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingGerberaOccupancy.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingGerberaOccupancy> mapFromJson(dynamic json) {
    final map = <String, SharingGerberaOccupancy>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingGerberaOccupancy.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingGerberaOccupancy-objects as value to a dart map
  static Map<String, List<SharingGerberaOccupancy>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingGerberaOccupancy>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingGerberaOccupancy.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'udpOccupied',
    'tcpOccupied',
  };
}
