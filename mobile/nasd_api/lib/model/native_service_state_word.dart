//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NativeServiceStateWord {
  /// Returns a new [NativeServiceStateWord] instance.
  NativeServiceStateWord({
    required this.word,
    required this.known,
    this.notFound,
    this.detail,
  });

  /// 状态词逐字(active/inactive/failed/enabled/static/…;通道缺席时空)
  String word;

  /// 词在封闭词表内;false = 通道缺席/词表外
  bool known;

  /// systemctl exit 4——unit 未加载/未找到的独立事实(与 word 并存)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? notFound;

  /// 通道失败/不可解析的如实细节(known=false 时非空)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NativeServiceStateWord &&
    other.word == word &&
    other.known == known &&
    other.notFound == notFound &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (word.hashCode) +
    (known.hashCode) +
    (notFound == null ? 0 : notFound!.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'NativeServiceStateWord[word=$word, known=$known, notFound=$notFound, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'word'] = this.word;
      json[r'known'] = this.known;
    if (this.notFound != null) {
      json[r'notFound'] = this.notFound;
    } else {
      json[r'notFound'] = null;
    }
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [NativeServiceStateWord] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NativeServiceStateWord? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'word'), 'Required key "NativeServiceStateWord[word]" is missing from JSON.');
        assert(json[r'word'] != null, 'Required key "NativeServiceStateWord[word]" has a null value in JSON.');
        assert(json.containsKey(r'known'), 'Required key "NativeServiceStateWord[known]" is missing from JSON.');
        assert(json[r'known'] != null, 'Required key "NativeServiceStateWord[known]" has a null value in JSON.');
        return true;
      }());

      return NativeServiceStateWord(
        word: mapValueOfType<String>(json, r'word')!,
        known: mapValueOfType<bool>(json, r'known')!,
        notFound: mapValueOfType<bool>(json, r'notFound'),
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<NativeServiceStateWord> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceStateWord>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceStateWord.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NativeServiceStateWord> mapFromJson(dynamic json) {
    final map = <String, NativeServiceStateWord>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NativeServiceStateWord.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NativeServiceStateWord-objects as value to a dart map
  static Map<String, List<NativeServiceStateWord>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NativeServiceStateWord>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NativeServiceStateWord.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'word',
    'known',
  };
}
