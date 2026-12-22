//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ErrorBody {
  /// Returns a new [ErrorBody] instance.
  ErrorBody({
    required this.code,
    required this.message,
    this.details = const {},
  });

  ApiErrorCode code;

  String message;

  /// 小型非敏感键值上下文(如 field/limitBytes/webOnly/operation/reason)
  Map<String, String> details;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ErrorBody &&
    other.code == code &&
    other.message == message &&
    _deepEquality.equals(other.details, details);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (code.hashCode) +
    (message.hashCode) +
    (details.hashCode);

  @override
  String toString() => 'ErrorBody[code=$code, message=$message, details=$details]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'code'] = this.code;
      json[r'message'] = this.message;
      json[r'details'] = this.details;
    return json;
  }

  /// Returns a new [ErrorBody] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ErrorBody? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'code'), 'Required key "ErrorBody[code]" is missing from JSON.');
        assert(json[r'code'] != null, 'Required key "ErrorBody[code]" has a null value in JSON.');
        assert(json.containsKey(r'message'), 'Required key "ErrorBody[message]" is missing from JSON.');
        assert(json[r'message'] != null, 'Required key "ErrorBody[message]" has a null value in JSON.');
        return true;
      }());

      return ErrorBody(
        code: ApiErrorCode.fromJson(json[r'code'])!,
        message: mapValueOfType<String>(json, r'message')!,
        details: mapCastOfType<String, String>(json, r'details') ?? const {},
      );
    }
    return null;
  }

  static List<ErrorBody> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ErrorBody>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ErrorBody.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ErrorBody> mapFromJson(dynamic json) {
    final map = <String, ErrorBody>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ErrorBody.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ErrorBody-objects as value to a dart map
  static Map<String, List<ErrorBody>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ErrorBody>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ErrorBody.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'code',
    'message',
  };
}
