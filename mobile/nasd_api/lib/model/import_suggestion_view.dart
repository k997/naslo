//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ImportSuggestionView {
  /// Returns a new [ImportSuggestionView] instance.
  ImportSuggestionView({
    required this.name,
    required this.uid,
    required this.gid,
    this.home,
    this.shell,
    required this.class_,
    required this.imported,
    this.principalUid,
  });

  String name;

  int uid;

  int gid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? home;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? shell;

  ImportSuggestionViewClass_Enum class_;

  /// true = 已在产品身份体系(不是建议)
  bool imported;

  /// imported=true 时指向已导入主体
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? principalUid;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ImportSuggestionView &&
    other.name == name &&
    other.uid == uid &&
    other.gid == gid &&
    other.home == home &&
    other.shell == shell &&
    other.class_ == class_ &&
    other.imported == imported &&
    other.principalUid == principalUid;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (uid.hashCode) +
    (gid.hashCode) +
    (home == null ? 0 : home!.hashCode) +
    (shell == null ? 0 : shell!.hashCode) +
    (class_.hashCode) +
    (imported.hashCode) +
    (principalUid == null ? 0 : principalUid!.hashCode);

  @override
  String toString() => 'ImportSuggestionView[name=$name, uid=$uid, gid=$gid, home=$home, shell=$shell, class_=$class_, imported=$imported, principalUid=$principalUid]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'uid'] = this.uid;
      json[r'gid'] = this.gid;
    if (this.home != null) {
      json[r'home'] = this.home;
    } else {
      json[r'home'] = null;
    }
    if (this.shell != null) {
      json[r'shell'] = this.shell;
    } else {
      json[r'shell'] = null;
    }
      json[r'class'] = this.class_;
      json[r'imported'] = this.imported;
    if (this.principalUid != null) {
      json[r'principalUid'] = this.principalUid;
    } else {
      json[r'principalUid'] = null;
    }
    return json;
  }

  /// Returns a new [ImportSuggestionView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ImportSuggestionView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "ImportSuggestionView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "ImportSuggestionView[name]" has a null value in JSON.');
        assert(json.containsKey(r'uid'), 'Required key "ImportSuggestionView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "ImportSuggestionView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'gid'), 'Required key "ImportSuggestionView[gid]" is missing from JSON.');
        assert(json[r'gid'] != null, 'Required key "ImportSuggestionView[gid]" has a null value in JSON.');
        assert(json.containsKey(r'class'), 'Required key "ImportSuggestionView[class]" is missing from JSON.');
        assert(json[r'class'] != null, 'Required key "ImportSuggestionView[class]" has a null value in JSON.');
        assert(json.containsKey(r'imported'), 'Required key "ImportSuggestionView[imported]" is missing from JSON.');
        assert(json[r'imported'] != null, 'Required key "ImportSuggestionView[imported]" has a null value in JSON.');
        return true;
      }());

      return ImportSuggestionView(
        name: mapValueOfType<String>(json, r'name')!,
        uid: mapValueOfType<int>(json, r'uid')!,
        gid: mapValueOfType<int>(json, r'gid')!,
        home: mapValueOfType<String>(json, r'home'),
        shell: mapValueOfType<String>(json, r'shell'),
        class_: ImportSuggestionViewClass_Enum.fromJson(json[r'class'])!,
        imported: mapValueOfType<bool>(json, r'imported')!,
        principalUid: mapValueOfType<String>(json, r'principalUid'),
      );
    }
    return null;
  }

  static List<ImportSuggestionView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ImportSuggestionView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ImportSuggestionView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ImportSuggestionView> mapFromJson(dynamic json) {
    final map = <String, ImportSuggestionView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ImportSuggestionView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ImportSuggestionView-objects as value to a dart map
  static Map<String, List<ImportSuggestionView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ImportSuggestionView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ImportSuggestionView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'uid',
    'gid',
    'class',
    'imported',
  };
}


enum ImportSuggestionViewClass_Enum {
  NORMAL._(r'NORMAL'),
  ;

  /// Instantiate a new enum with the provided value.
  const ImportSuggestionViewClass_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ImportSuggestionViewClass_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ImportSuggestionViewClass_Enum? fromJson(dynamic value) => ImportSuggestionViewClass_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ImportSuggestionViewClass_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ImportSuggestionViewClass_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ImportSuggestionViewClass_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ImportSuggestionViewClass_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ImportSuggestionViewClass_Enum] to String,
/// and [decode] dynamic data back to [ImportSuggestionViewClass_Enum].
class ImportSuggestionViewClass_EnumTypeTransformer {
  factory ImportSuggestionViewClass_EnumTypeTransformer() => _instance ??= const ImportSuggestionViewClass_EnumTypeTransformer._();

  const ImportSuggestionViewClass_EnumTypeTransformer._();

  String encode(ImportSuggestionViewClass_Enum data) => data._value;

  /// Returns the instance of [ImportSuggestionViewClass_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ImportSuggestionViewClass_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ImportSuggestionViewClass_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'NORMAL': return ImportSuggestionViewClass_Enum.NORMAL;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ImportSuggestionViewClass_EnumTypeTransformer? _instance;
}
