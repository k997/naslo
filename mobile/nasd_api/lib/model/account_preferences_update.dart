//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AccountPreferencesUpdate {
  /// Returns a new [AccountPreferencesUpdate] instance.
  AccountPreferencesUpdate({
    this.locale,
    this.theme,
    this.shortcutsEnabled,
  });

  AccountPreferencesUpdateLocaleEnum? locale;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? theme;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? shortcutsEnabled;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AccountPreferencesUpdate &&
    other.locale == locale &&
    other.theme == theme &&
    other.shortcutsEnabled == shortcutsEnabled;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (locale == null ? 0 : locale!.hashCode) +
    (theme == null ? 0 : theme!.hashCode) +
    (shortcutsEnabled == null ? 0 : shortcutsEnabled!.hashCode);

  @override
  String toString() => 'AccountPreferencesUpdate[locale=$locale, theme=$theme, shortcutsEnabled=$shortcutsEnabled]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.locale != null) {
      json[r'locale'] = this.locale;
    } else {
      json[r'locale'] = null;
    }
    if (this.theme != null) {
      json[r'theme'] = this.theme;
    } else {
      json[r'theme'] = null;
    }
    if (this.shortcutsEnabled != null) {
      json[r'shortcutsEnabled'] = this.shortcutsEnabled;
    } else {
      json[r'shortcutsEnabled'] = null;
    }
    return json;
  }

  /// Returns a new [AccountPreferencesUpdate] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AccountPreferencesUpdate? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return AccountPreferencesUpdate(
        locale: AccountPreferencesUpdateLocaleEnum.fromJson(json[r'locale']),
        theme: mapValueOfType<String>(json, r'theme'),
        shortcutsEnabled: mapValueOfType<bool>(json, r'shortcutsEnabled'),
      );
    }
    return null;
  }

  static List<AccountPreferencesUpdate> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountPreferencesUpdate>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountPreferencesUpdate.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AccountPreferencesUpdate> mapFromJson(dynamic json) {
    final map = <String, AccountPreferencesUpdate>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AccountPreferencesUpdate.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AccountPreferencesUpdate-objects as value to a dart map
  static Map<String, List<AccountPreferencesUpdate>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AccountPreferencesUpdate>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AccountPreferencesUpdate.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}


enum AccountPreferencesUpdateLocaleEnum {
  en._(r'en'),
  zh._(r'zh'),
  ;

  /// Instantiate a new enum with the provided value.
  const AccountPreferencesUpdateLocaleEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [AccountPreferencesUpdateLocaleEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static AccountPreferencesUpdateLocaleEnum? fromJson(dynamic value) => AccountPreferencesUpdateLocaleEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [AccountPreferencesUpdateLocaleEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<AccountPreferencesUpdateLocaleEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountPreferencesUpdateLocaleEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountPreferencesUpdateLocaleEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [AccountPreferencesUpdateLocaleEnum] to String,
/// and [decode] dynamic data back to [AccountPreferencesUpdateLocaleEnum].
class AccountPreferencesUpdateLocaleEnumTypeTransformer {
  factory AccountPreferencesUpdateLocaleEnumTypeTransformer() => _instance ??= const AccountPreferencesUpdateLocaleEnumTypeTransformer._();

  const AccountPreferencesUpdateLocaleEnumTypeTransformer._();

  String encode(AccountPreferencesUpdateLocaleEnum data) => data._value;

  /// Returns the instance of [AccountPreferencesUpdateLocaleEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  AccountPreferencesUpdateLocaleEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is AccountPreferencesUpdateLocaleEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'en': return AccountPreferencesUpdateLocaleEnum.en;
        case r'zh': return AccountPreferencesUpdateLocaleEnum.zh;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static AccountPreferencesUpdateLocaleEnumTypeTransformer? _instance;
}
