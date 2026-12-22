//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageOptionView {
  /// Returns a new [StorageOptionView] instance.
  StorageOptionView({
    required this.kind,
    this.deviceMajorMinor,
    this.deviceName,
    this.deviceRef,
    this.expectedWwn,
    this.expectedSerial,
    this.expectedSizeBytes,
    this.capacityBytes,
    this.fileSystem,
    this.risks = const [],
    this.backend,
    this.layout,
    this.usableBytes,
    this.minimumMembers,
    this.memberMajorMinors = const [],
    this.memberNames = const [],
    this.memberDeviceRefs = const [],
    this.memberExpectedWwns = const [],
    this.memberExpectedSerials = const [],
    this.memberExpectedSizeBytes = const [],
  });

  String kind;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? deviceMajorMinor;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? deviceName;

  /// 已观察到的 by-id/by-path 稳定设备引用;缺失时单盘创建入口保持只读
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? deviceRef;

  /// 方案时刻观察到的 WWN;执行面在成员仍提供该字段时重核
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? expectedWwn;

  /// 方案时刻观察到的序列号;执行面在成员仍提供该字段时重核
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? expectedSerial;

  /// 方案时刻观察到的成员容量
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? expectedSizeBytes;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? capacityBytes;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? fileSystem;

  List<String> risks;

  /// 冗余方案的后端身份
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? backend;

  /// 冗余方案的冻结布局词
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? layout;

  /// 冗余方案承诺的可用容量
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? usableBytes;

  /// 冗余布局的后端最小成员数;方案是该约束的权威来源
  ///
  /// Minimum value: 1
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? minimumMembers;

  /// 冗余方案选定成员盘的 boot 期 major:minor 身份,执行面逐成员重核
  List<String> memberMajorMinors;

  /// 与 memberMajorMinors 同序的设备名(仅用于展示)
  List<String> memberNames;

  /// 与 memberMajorMinors 同序的已观察 by-id/by-path 设备引用;任一成员缺少稳定引用时整体缺席,避免提供不完整创建材料
  List<String> memberDeviceRefs;

  /// 与 memberMajorMinors 同序的方案时刻 WWN;无 WWN 的成员对应空字符串
  List<String> memberExpectedWwns;

  /// 与 memberMajorMinors 同序的方案时刻序列号;无序列号的成员对应空字符串
  List<String> memberExpectedSerials;

  /// 与 memberMajorMinors 同序的方案时刻容量;任一容量不可观察时整体缺席,避免部分钉扎
  List<int> memberExpectedSizeBytes;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageOptionView &&
    other.kind == kind &&
    other.deviceMajorMinor == deviceMajorMinor &&
    other.deviceName == deviceName &&
    other.deviceRef == deviceRef &&
    other.expectedWwn == expectedWwn &&
    other.expectedSerial == expectedSerial &&
    other.expectedSizeBytes == expectedSizeBytes &&
    other.capacityBytes == capacityBytes &&
    other.fileSystem == fileSystem &&
    _deepEquality.equals(other.risks, risks) &&
    other.backend == backend &&
    other.layout == layout &&
    other.usableBytes == usableBytes &&
    other.minimumMembers == minimumMembers &&
    _deepEquality.equals(other.memberMajorMinors, memberMajorMinors) &&
    _deepEquality.equals(other.memberNames, memberNames) &&
    _deepEquality.equals(other.memberDeviceRefs, memberDeviceRefs) &&
    _deepEquality.equals(other.memberExpectedWwns, memberExpectedWwns) &&
    _deepEquality.equals(other.memberExpectedSerials, memberExpectedSerials) &&
    _deepEquality.equals(other.memberExpectedSizeBytes, memberExpectedSizeBytes);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (kind.hashCode) +
    (deviceMajorMinor == null ? 0 : deviceMajorMinor!.hashCode) +
    (deviceName == null ? 0 : deviceName!.hashCode) +
    (deviceRef == null ? 0 : deviceRef!.hashCode) +
    (expectedWwn == null ? 0 : expectedWwn!.hashCode) +
    (expectedSerial == null ? 0 : expectedSerial!.hashCode) +
    (expectedSizeBytes == null ? 0 : expectedSizeBytes!.hashCode) +
    (capacityBytes == null ? 0 : capacityBytes!.hashCode) +
    (fileSystem == null ? 0 : fileSystem!.hashCode) +
    (risks.hashCode) +
    (backend == null ? 0 : backend!.hashCode) +
    (layout == null ? 0 : layout!.hashCode) +
    (usableBytes == null ? 0 : usableBytes!.hashCode) +
    (minimumMembers == null ? 0 : minimumMembers!.hashCode) +
    (memberMajorMinors.hashCode) +
    (memberNames.hashCode) +
    (memberDeviceRefs.hashCode) +
    (memberExpectedWwns.hashCode) +
    (memberExpectedSerials.hashCode) +
    (memberExpectedSizeBytes.hashCode);

  @override
  String toString() => 'StorageOptionView[kind=$kind, deviceMajorMinor=$deviceMajorMinor, deviceName=$deviceName, deviceRef=$deviceRef, expectedWwn=$expectedWwn, expectedSerial=$expectedSerial, expectedSizeBytes=$expectedSizeBytes, capacityBytes=$capacityBytes, fileSystem=$fileSystem, risks=$risks, backend=$backend, layout=$layout, usableBytes=$usableBytes, minimumMembers=$minimumMembers, memberMajorMinors=$memberMajorMinors, memberNames=$memberNames, memberDeviceRefs=$memberDeviceRefs, memberExpectedWwns=$memberExpectedWwns, memberExpectedSerials=$memberExpectedSerials, memberExpectedSizeBytes=$memberExpectedSizeBytes]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'kind'] = this.kind;
    if (this.deviceMajorMinor != null) {
      json[r'deviceMajorMinor'] = this.deviceMajorMinor;
    } else {
      json[r'deviceMajorMinor'] = null;
    }
    if (this.deviceName != null) {
      json[r'deviceName'] = this.deviceName;
    } else {
      json[r'deviceName'] = null;
    }
    if (this.deviceRef != null) {
      json[r'deviceRef'] = this.deviceRef;
    } else {
      json[r'deviceRef'] = null;
    }
    if (this.expectedWwn != null) {
      json[r'expectedWwn'] = this.expectedWwn;
    } else {
      json[r'expectedWwn'] = null;
    }
    if (this.expectedSerial != null) {
      json[r'expectedSerial'] = this.expectedSerial;
    } else {
      json[r'expectedSerial'] = null;
    }
    if (this.expectedSizeBytes != null) {
      json[r'expectedSizeBytes'] = this.expectedSizeBytes;
    } else {
      json[r'expectedSizeBytes'] = null;
    }
    if (this.capacityBytes != null) {
      json[r'capacityBytes'] = this.capacityBytes;
    } else {
      json[r'capacityBytes'] = null;
    }
    if (this.fileSystem != null) {
      json[r'fileSystem'] = this.fileSystem;
    } else {
      json[r'fileSystem'] = null;
    }
      json[r'risks'] = this.risks;
    if (this.backend != null) {
      json[r'backend'] = this.backend;
    } else {
      json[r'backend'] = null;
    }
    if (this.layout != null) {
      json[r'layout'] = this.layout;
    } else {
      json[r'layout'] = null;
    }
    if (this.usableBytes != null) {
      json[r'usableBytes'] = this.usableBytes;
    } else {
      json[r'usableBytes'] = null;
    }
    if (this.minimumMembers != null) {
      json[r'minimumMembers'] = this.minimumMembers;
    } else {
      json[r'minimumMembers'] = null;
    }
      json[r'memberMajorMinors'] = this.memberMajorMinors;
      json[r'memberNames'] = this.memberNames;
      json[r'memberDeviceRefs'] = this.memberDeviceRefs;
      json[r'memberExpectedWwns'] = this.memberExpectedWwns;
      json[r'memberExpectedSerials'] = this.memberExpectedSerials;
      json[r'memberExpectedSizeBytes'] = this.memberExpectedSizeBytes;
    return json;
  }

  /// Returns a new [StorageOptionView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageOptionView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'kind'), 'Required key "StorageOptionView[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "StorageOptionView[kind]" has a null value in JSON.');
        return true;
      }());

      return StorageOptionView(
        kind: mapValueOfType<String>(json, r'kind')!,
        deviceMajorMinor: mapValueOfType<String>(json, r'deviceMajorMinor'),
        deviceName: mapValueOfType<String>(json, r'deviceName'),
        deviceRef: mapValueOfType<String>(json, r'deviceRef'),
        expectedWwn: mapValueOfType<String>(json, r'expectedWwn'),
        expectedSerial: mapValueOfType<String>(json, r'expectedSerial'),
        expectedSizeBytes: mapValueOfType<int>(json, r'expectedSizeBytes'),
        capacityBytes: mapValueOfType<int>(json, r'capacityBytes'),
        fileSystem: mapValueOfType<String>(json, r'fileSystem'),
        risks: json[r'risks'] is Iterable
            ? (json[r'risks'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        backend: mapValueOfType<String>(json, r'backend'),
        layout: mapValueOfType<String>(json, r'layout'),
        usableBytes: mapValueOfType<int>(json, r'usableBytes'),
        minimumMembers: mapValueOfType<int>(json, r'minimumMembers'),
        memberMajorMinors: json[r'memberMajorMinors'] is Iterable
            ? (json[r'memberMajorMinors'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        memberNames: json[r'memberNames'] is Iterable
            ? (json[r'memberNames'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        memberDeviceRefs: json[r'memberDeviceRefs'] is Iterable
            ? (json[r'memberDeviceRefs'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        memberExpectedWwns: json[r'memberExpectedWwns'] is Iterable
            ? (json[r'memberExpectedWwns'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        memberExpectedSerials: json[r'memberExpectedSerials'] is Iterable
            ? (json[r'memberExpectedSerials'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        memberExpectedSizeBytes: json[r'memberExpectedSizeBytes'] is Iterable
            ? (json[r'memberExpectedSizeBytes'] as Iterable).cast<int>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<StorageOptionView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageOptionView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageOptionView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageOptionView> mapFromJson(dynamic json) {
    final map = <String, StorageOptionView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageOptionView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageOptionView-objects as value to a dart map
  static Map<String, List<StorageOptionView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageOptionView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageOptionView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'kind',
  };
}
