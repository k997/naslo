//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AccountPreferences {
  /// Returns a new [AccountPreferences] instance.
  AccountPreferences({
    required this.locale,
    required this.theme,
    required this.shortcutsEnabled,
  });

  /// UI 语言(qna/07 §I.1 语言集裁决)
  AccountPreferencesLocaleEnum locale;

  /// 主题 id 形状校验(服务端不拥有主题目录
  String theme;

  /// 键盘快捷键总开关(缺省启用)
  bool shortcutsEnabled;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AccountPreferences &&
    other.locale == locale &&
    other.theme == theme &&
    other.shortcutsEnabled == shortcutsEnabled;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (locale.hashCode) +
    (theme.hashCode) +
    (shortcutsEnabled.hashCode);

  @override
  String toString() => 'AccountPreferences[locale=$locale, theme=$theme, shortcutsEnabled=$shortcutsEnabled]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'locale'] = this.locale;
      json[r'theme'] = this.theme;
      json[r'shortcutsEnabled'] = this.shortcutsEnabled;
    return json;
  }

  /// Returns a new [AccountPreferences] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AccountPreferences? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'locale'), 'Required key "AccountPreferences[locale]" is missing from JSON.');
        assert(json[r'locale'] != null, 'Required key "AccountPreferences[locale]" has a null value in JSON.');
        assert(json.containsKey(r'theme'), 'Required key "AccountPreferences[theme]" is missing from JSON.');
        assert(json[r'theme'] != null, 'Required key "AccountPreferences[theme]" has a null value in JSON.');
        assert(json.containsKey(r'shortcutsEnabled'), 'Required key "AccountPreferences[shortcutsEnabled]" is missing from JSON.');
        assert(json[r'shortcutsEnabled'] != null, 'Required key "AccountPreferences[shortcutsEnabled]" has a null value in JSON.');
        return true;
      }());

      return AccountPreferences(
        locale: AccountPreferencesLocaleEnum.fromJson(json[r'locale'])!,
        theme: mapValueOfType<String>(json, r'theme')!,
        shortcutsEnabled: mapValueOfType<bool>(json, r'shortcutsEnabled')!,
      );
    }
    return null;
  }

  static List<AccountPreferences> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountPreferences>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountPreferences.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AccountPreferences> mapFromJson(dynamic json) {
    final map = <String, AccountPreferences>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AccountPreferences.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AccountPreferences-objects as value to a dart map
  static Map<String, List<AccountPreferences>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AccountPreferences>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AccountPreferences.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'locale',
    'theme',
    'shortcutsEnabled',
  };
}

/// UI 语言(qna/07 §I.1 语言集裁决)
enum AccountPreferencesLocaleEnum {
  en._(r'en'),
  zh._(r'zh'),
  ;

  /// Instantiate a new enum with the provided value.
  const AccountPreferencesLocaleEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [AccountPreferencesLocaleEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static AccountPreferencesLocaleEnum? fromJson(dynamic value) => AccountPreferencesLocaleEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [AccountPreferencesLocaleEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<AccountPreferencesLocaleEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountPreferencesLocaleEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountPreferencesLocaleEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [AccountPreferencesLocaleEnum] to String,
/// and [decode] dynamic data back to [AccountPreferencesLocaleEnum].
class AccountPreferencesLocaleEnumTypeTransformer {
  factory AccountPreferencesLocaleEnumTypeTransformer() => _instance ??= const AccountPreferencesLocaleEnumTypeTransformer._();

  const AccountPreferencesLocaleEnumTypeTransformer._();

  String encode(AccountPreferencesLocaleEnum data) => data._value;

  /// Returns the instance of [AccountPreferencesLocaleEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  AccountPreferencesLocaleEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is AccountPreferencesLocaleEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'en': return AccountPreferencesLocaleEnum.en;
        case r'zh': return AccountPreferencesLocaleEnum.zh;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static AccountPreferencesLocaleEnumTypeTransformer? _instance;
}
