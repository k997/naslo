//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalBackupDiscoveryView {
  /// Returns a new [ExternalBackupDiscoveryView] instance.
  ExternalBackupDiscoveryView({
    required this.uid,
    required this.channel,
    required this.origin,
    required this.line,
    this.engine,
    this.subCommand,
    required this.state,
    this.sources = const [],
    this.target,
    this.scheduleWord,
    required this.importable,
    required this.importVerdict,
    required this.observedAt,
  });

  /// xbk- 稳定寻址(现场不变重扫同 UID;现场漂移 = 旧 UID 404)
  String uid;

  /// 通道词 systemd-timer/crontab/script-paths/rclone-config
  String channel;

  /// 行出处的文件路径或 unit 名
  String origin;

  /// 逐字原文;行内引用的凭据文件/变量 NAS 不读取不解释
  String line;

  /// 识别出的备份工具词(仅在 engine 词可识别时)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? engine;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? subCommand;

  /// PARSED(可理解)/OPAQUE(不可理解,只登记外部信息)
  String state;

  /// 仅 PARSED 行有值且不改写词形
  List<String> sources;

  /// 仅 PARSED 行有值且不改写词形
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? target;

  /// crontab 行的调度词原样(宿主本地时间,导入不换算——时区谎禁止)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? scheduleWord;

  /// dpt.9 判定表的可导入事实
  bool importable;

  /// 判定 reason 词逐字(DISCOVERY_IMPORTABLE/DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT/DISCOVERY_NOT_A_BACKUP_TASK/DISCOVERY_REPO_FORM_ABSENT/DISCOVERY_SOURCE_SHAPE_UNSUPPORTED/DISCOVERY_SOURCE_OUTSIDE_TASK_VOCABULARY/DISCOVERY_TARGET_OUTSIDE_TASK_VOCABULARY/DISCOVERY_RCLONE_CHANNEL_UNPINNED/DISCOVERY_NOT_UNDERSTOOD)
  String importVerdict;

  String observedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalBackupDiscoveryView &&
    other.uid == uid &&
    other.channel == channel &&
    other.origin == origin &&
    other.line == line &&
    other.engine == engine &&
    other.subCommand == subCommand &&
    other.state == state &&
    _deepEquality.equals(other.sources, sources) &&
    other.target == target &&
    other.scheduleWord == scheduleWord &&
    other.importable == importable &&
    other.importVerdict == importVerdict &&
    other.observedAt == observedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (channel.hashCode) +
    (origin.hashCode) +
    (line.hashCode) +
    (engine == null ? 0 : engine!.hashCode) +
    (subCommand == null ? 0 : subCommand!.hashCode) +
    (state.hashCode) +
    (sources.hashCode) +
    (target == null ? 0 : target!.hashCode) +
    (scheduleWord == null ? 0 : scheduleWord!.hashCode) +
    (importable.hashCode) +
    (importVerdict.hashCode) +
    (observedAt.hashCode);

  @override
  String toString() => 'ExternalBackupDiscoveryView[uid=$uid, channel=$channel, origin=$origin, line=$line, engine=$engine, subCommand=$subCommand, state=$state, sources=$sources, target=$target, scheduleWord=$scheduleWord, importable=$importable, importVerdict=$importVerdict, observedAt=$observedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'channel'] = this.channel;
      json[r'origin'] = this.origin;
      json[r'line'] = this.line;
    if (this.engine != null) {
      json[r'engine'] = this.engine;
    } else {
      json[r'engine'] = null;
    }
    if (this.subCommand != null) {
      json[r'subCommand'] = this.subCommand;
    } else {
      json[r'subCommand'] = null;
    }
      json[r'state'] = this.state;
      json[r'sources'] = this.sources;
    if (this.target != null) {
      json[r'target'] = this.target;
    } else {
      json[r'target'] = null;
    }
    if (this.scheduleWord != null) {
      json[r'scheduleWord'] = this.scheduleWord;
    } else {
      json[r'scheduleWord'] = null;
    }
      json[r'importable'] = this.importable;
      json[r'importVerdict'] = this.importVerdict;
      json[r'observedAt'] = this.observedAt;
    return json;
  }

  /// Returns a new [ExternalBackupDiscoveryView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalBackupDiscoveryView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "ExternalBackupDiscoveryView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "ExternalBackupDiscoveryView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'channel'), 'Required key "ExternalBackupDiscoveryView[channel]" is missing from JSON.');
        assert(json[r'channel'] != null, 'Required key "ExternalBackupDiscoveryView[channel]" has a null value in JSON.');
        assert(json.containsKey(r'origin'), 'Required key "ExternalBackupDiscoveryView[origin]" is missing from JSON.');
        assert(json[r'origin'] != null, 'Required key "ExternalBackupDiscoveryView[origin]" has a null value in JSON.');
        assert(json.containsKey(r'line'), 'Required key "ExternalBackupDiscoveryView[line]" is missing from JSON.');
        assert(json[r'line'] != null, 'Required key "ExternalBackupDiscoveryView[line]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "ExternalBackupDiscoveryView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "ExternalBackupDiscoveryView[state]" has a null value in JSON.');
        assert(json.containsKey(r'importable'), 'Required key "ExternalBackupDiscoveryView[importable]" is missing from JSON.');
        assert(json[r'importable'] != null, 'Required key "ExternalBackupDiscoveryView[importable]" has a null value in JSON.');
        assert(json.containsKey(r'importVerdict'), 'Required key "ExternalBackupDiscoveryView[importVerdict]" is missing from JSON.');
        assert(json[r'importVerdict'] != null, 'Required key "ExternalBackupDiscoveryView[importVerdict]" has a null value in JSON.');
        assert(json.containsKey(r'observedAt'), 'Required key "ExternalBackupDiscoveryView[observedAt]" is missing from JSON.');
        assert(json[r'observedAt'] != null, 'Required key "ExternalBackupDiscoveryView[observedAt]" has a null value in JSON.');
        return true;
      }());

      return ExternalBackupDiscoveryView(
        uid: mapValueOfType<String>(json, r'uid')!,
        channel: mapValueOfType<String>(json, r'channel')!,
        origin: mapValueOfType<String>(json, r'origin')!,
        line: mapValueOfType<String>(json, r'line')!,
        engine: mapValueOfType<String>(json, r'engine'),
        subCommand: mapValueOfType<String>(json, r'subCommand'),
        state: mapValueOfType<String>(json, r'state')!,
        sources: json[r'sources'] is Iterable
            ? (json[r'sources'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        target: mapValueOfType<String>(json, r'target'),
        scheduleWord: mapValueOfType<String>(json, r'scheduleWord'),
        importable: mapValueOfType<bool>(json, r'importable')!,
        importVerdict: mapValueOfType<String>(json, r'importVerdict')!,
        observedAt: mapValueOfType<String>(json, r'observedAt')!,
      );
    }
    return null;
  }

  static List<ExternalBackupDiscoveryView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalBackupDiscoveryView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalBackupDiscoveryView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalBackupDiscoveryView> mapFromJson(dynamic json) {
    final map = <String, ExternalBackupDiscoveryView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalBackupDiscoveryView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalBackupDiscoveryView-objects as value to a dart map
  static Map<String, List<ExternalBackupDiscoveryView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalBackupDiscoveryView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalBackupDiscoveryView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'channel',
    'origin',
    'line',
    'state',
    'importable',
    'importVerdict',
    'observedAt',
  };
}
