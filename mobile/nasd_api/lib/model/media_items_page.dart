//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaItemsPage {
  /// Returns a new [MediaItemsPage] instance.
  MediaItemsPage({
    this.items = const [],
    required this.total,
  });

  List<MediaItemView> items;

  /// 上游计数照实投影
  int total;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaItemsPage &&
    _deepEquality.equals(other.items, items) &&
    other.total == total;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (items.hashCode) +
    (total.hashCode);

  @override
  String toString() => 'MediaItemsPage[items=$items, total=$total]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'items'] = this.items;
      json[r'total'] = this.total;
    return json;
  }

  /// Returns a new [MediaItemsPage] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaItemsPage? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'items'), 'Required key "MediaItemsPage[items]" is missing from JSON.');
        assert(json[r'items'] != null, 'Required key "MediaItemsPage[items]" has a null value in JSON.');
        assert(json.containsKey(r'total'), 'Required key "MediaItemsPage[total]" is missing from JSON.');
        assert(json[r'total'] != null, 'Required key "MediaItemsPage[total]" has a null value in JSON.');
        return true;
      }());

      return MediaItemsPage(
        items: MediaItemView.listFromJson(json[r'items']),
        total: mapValueOfType<int>(json, r'total')!,
      );
    }
    return null;
  }

  static List<MediaItemsPage> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaItemsPage>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaItemsPage.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaItemsPage> mapFromJson(dynamic json) {
    final map = <String, MediaItemsPage>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaItemsPage.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaItemsPage-objects as value to a dart map
  static Map<String, List<MediaItemsPage>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaItemsPage>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaItemsPage.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'items',
    'total',
  };
}
