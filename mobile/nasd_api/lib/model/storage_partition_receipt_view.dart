//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StoragePartitionReceiptView {
  /// Returns a new [StoragePartitionReceiptView] instance.
  StoragePartitionReceiptView({
    required this.nodePath,
    required this.number,
    required this.label,
    required this.majorMinor,
    required this.sizeBytes,
  });

  String nodePath;

  int number;

  String label;

  String majorMinor;

  int sizeBytes;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StoragePartitionReceiptView &&
    other.nodePath == nodePath &&
    other.number == number &&
    other.label == label &&
    other.majorMinor == majorMinor &&
    other.sizeBytes == sizeBytes;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (nodePath.hashCode) +
    (number.hashCode) +
    (label.hashCode) +
    (majorMinor.hashCode) +
    (sizeBytes.hashCode);

  @override
  String toString() => 'StoragePartitionReceiptView[nodePath=$nodePath, number=$number, label=$label, majorMinor=$majorMinor, sizeBytes=$sizeBytes]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'nodePath'] = this.nodePath;
      json[r'number'] = this.number;
      json[r'label'] = this.label;
      json[r'majorMinor'] = this.majorMinor;
      json[r'sizeBytes'] = this.sizeBytes;
    return json;
  }

  /// Returns a new [StoragePartitionReceiptView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StoragePartitionReceiptView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'nodePath'), 'Required key "StoragePartitionReceiptView[nodePath]" is missing from JSON.');
        assert(json[r'nodePath'] != null, 'Required key "StoragePartitionReceiptView[nodePath]" has a null value in JSON.');
        assert(json.containsKey(r'number'), 'Required key "StoragePartitionReceiptView[number]" is missing from JSON.');
        assert(json[r'number'] != null, 'Required key "StoragePartitionReceiptView[number]" has a null value in JSON.');
        assert(json.containsKey(r'label'), 'Required key "StoragePartitionReceiptView[label]" is missing from JSON.');
        assert(json[r'label'] != null, 'Required key "StoragePartitionReceiptView[label]" has a null value in JSON.');
        assert(json.containsKey(r'majorMinor'), 'Required key "StoragePartitionReceiptView[majorMinor]" is missing from JSON.');
        assert(json[r'majorMinor'] != null, 'Required key "StoragePartitionReceiptView[majorMinor]" has a null value in JSON.');
        assert(json.containsKey(r'sizeBytes'), 'Required key "StoragePartitionReceiptView[sizeBytes]" is missing from JSON.');
        assert(json[r'sizeBytes'] != null, 'Required key "StoragePartitionReceiptView[sizeBytes]" has a null value in JSON.');
        return true;
      }());

      return StoragePartitionReceiptView(
        nodePath: mapValueOfType<String>(json, r'nodePath')!,
        number: mapValueOfType<int>(json, r'number')!,
        label: mapValueOfType<String>(json, r'label')!,
        majorMinor: mapValueOfType<String>(json, r'majorMinor')!,
        sizeBytes: mapValueOfType<int>(json, r'sizeBytes')!,
      );
    }
    return null;
  }

  static List<StoragePartitionReceiptView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StoragePartitionReceiptView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StoragePartitionReceiptView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StoragePartitionReceiptView> mapFromJson(dynamic json) {
    final map = <String, StoragePartitionReceiptView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StoragePartitionReceiptView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StoragePartitionReceiptView-objects as value to a dart map
  static Map<String, List<StoragePartitionReceiptView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StoragePartitionReceiptView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StoragePartitionReceiptView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'nodePath',
    'number',
    'label',
    'majorMinor',
    'sizeBytes',
  };
}
