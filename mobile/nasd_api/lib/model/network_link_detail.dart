//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkLinkDetail {
  /// Returns a new [NetworkLinkDetail] instance.
  NetworkLinkDetail({
    this.bondMode,
    this.bondMiimon,
    this.bondPrimary,
    this.vlanId,
    this.vlanProto,
    this.bridgeStp,
  });

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? bondMode;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? bondMiimon;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? bondPrimary;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? vlanId;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? vlanProto;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? bridgeStp;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkLinkDetail &&
    other.bondMode == bondMode &&
    other.bondMiimon == bondMiimon &&
    other.bondPrimary == bondPrimary &&
    other.vlanId == vlanId &&
    other.vlanProto == vlanProto &&
    other.bridgeStp == bridgeStp;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (bondMode == null ? 0 : bondMode!.hashCode) +
    (bondMiimon == null ? 0 : bondMiimon!.hashCode) +
    (bondPrimary == null ? 0 : bondPrimary!.hashCode) +
    (vlanId == null ? 0 : vlanId!.hashCode) +
    (vlanProto == null ? 0 : vlanProto!.hashCode) +
    (bridgeStp == null ? 0 : bridgeStp!.hashCode);

  @override
  String toString() => 'NetworkLinkDetail[bondMode=$bondMode, bondMiimon=$bondMiimon, bondPrimary=$bondPrimary, vlanId=$vlanId, vlanProto=$vlanProto, bridgeStp=$bridgeStp]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.bondMode != null) {
      json[r'bondMode'] = this.bondMode;
    } else {
      json[r'bondMode'] = null;
    }
    if (this.bondMiimon != null) {
      json[r'bondMiimon'] = this.bondMiimon;
    } else {
      json[r'bondMiimon'] = null;
    }
    if (this.bondPrimary != null) {
      json[r'bondPrimary'] = this.bondPrimary;
    } else {
      json[r'bondPrimary'] = null;
    }
    if (this.vlanId != null) {
      json[r'vlanId'] = this.vlanId;
    } else {
      json[r'vlanId'] = null;
    }
    if (this.vlanProto != null) {
      json[r'vlanProto'] = this.vlanProto;
    } else {
      json[r'vlanProto'] = null;
    }
    if (this.bridgeStp != null) {
      json[r'bridgeStp'] = this.bridgeStp;
    } else {
      json[r'bridgeStp'] = null;
    }
    return json;
  }

  /// Returns a new [NetworkLinkDetail] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkLinkDetail? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return NetworkLinkDetail(
        bondMode: mapValueOfType<String>(json, r'bondMode'),
        bondMiimon: mapValueOfType<int>(json, r'bondMiimon'),
        bondPrimary: mapValueOfType<String>(json, r'bondPrimary'),
        vlanId: mapValueOfType<int>(json, r'vlanId'),
        vlanProto: mapValueOfType<String>(json, r'vlanProto'),
        bridgeStp: mapValueOfType<bool>(json, r'bridgeStp'),
      );
    }
    return null;
  }

  static List<NetworkLinkDetail> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkLinkDetail>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkLinkDetail.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkLinkDetail> mapFromJson(dynamic json) {
    final map = <String, NetworkLinkDetail>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkLinkDetail.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkLinkDetail-objects as value to a dart map
  static Map<String, List<NetworkLinkDetail>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkLinkDetail>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkLinkDetail.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
