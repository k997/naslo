//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class SystemApi {
  SystemApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 构建信息(naslo-jaq;version 子命令同一事实,诚实边界「版本=构建信息」)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> buildGetWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/build';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'GET',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 构建信息(naslo-jaq;version 子命令同一事实,诚实边界「版本=构建信息」)
  Future<BuildView?> buildGet({ Future<void>? abortTrigger, }) async {
    final response = await buildGetWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BuildView',) as BuildView;

    }
    return null;
  }

  /// 模块能力清单(naslo-ujzr 构造器/naslo-rpjx 接线);每模块四轴 {id,installed,enabled,available,permitted}——installed=装配在场,enabled=部署配置,available=运行时可用,permitted=主体有权;呈现面不是安全边界(admin 门在各 owning 面)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> capabilitiesGetWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/capabilities';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'GET',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 模块能力清单(naslo-ujzr 构造器/naslo-rpjx 接线);每模块四轴 {id,installed,enabled,available,permitted}——installed=装配在场,enabled=部署配置,available=运行时可用,permitted=主体有权;呈现面不是安全边界(admin 门在各 owning 面)
  Future<CapabilityView?> capabilitiesGet({ Future<void>? abortTrigger, }) async {
    final response = await capabilitiesGetWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'CapabilityView',) as CapabilityView;

    }
    return null;
  }

  /// 前台 SSE(会话门;投递 files 与 sharing 两个产品通道;不承诺回放)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> eventsSseWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/events';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'GET',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 前台 SSE(会话门;投递 files 与 sharing 两个产品通道;不承诺回放)
  Future<String?> eventsSse({ Future<void>? abortTrigger, }) async {
    final response = await eventsSseWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'String',) as String;

    }
    return null;
  }

  /// 宿主主机名(naslo-jaq,§12 hostname;两态:读到 200 / typed 失败——无 Unknown 形态,产品名走 setup 面)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> hostGetWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/host';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'GET',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 宿主主机名(naslo-jaq,§12 hostname;两态:读到 200 / typed 失败——无 Unknown 形态,产品名走 setup 面)
  Future<HostView?> hostGet({ Future<void>? abortTrigger, }) async {
    final response = await hostGetWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'HostView',) as HostView;

    }
    return null;
  }

  /// smartctl --scan 设备清单(只读观察)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> selftestDevicesWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/system/selftest/devices';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'GET',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// smartctl --scan 设备清单(只读观察)
  Future<SelftestDevicesResponse?> selftestDevices({ Future<void>? abortTrigger, }) async {
    final response = await selftestDevicesWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SelftestDevicesResponse',) as SelftestDevicesResponse;

    }
    return null;
  }

  /// 自检日志读回(Output 为 smartctl 原文,v1 呈现文本)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] device (required):
  Future<Response> selftestLogWithHttpInfo(String device, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/system/selftest/log';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'device', device));

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'GET',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 自检日志读回(Output 为 smartctl 原文,v1 呈现文本)
  ///
  /// Parameters:
  ///
  /// * [String] device (required):
  Future<SelftestLogView?> selftestLog(String device, { Future<void>? abortTrigger, }) async {
    final response = await selftestLogWithHttpInfo(device, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SelftestLogView',) as SelftestLogView;

    }
    return null;
  }

  /// 登记一条周期自检日程(写腿=admin 门;dailyAtUtc 拒绝手动任务)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SelftestScheduleRequest] selftestScheduleRequest (required):
  Future<Response> selftestSchedulesAddWithHttpInfo(SelftestScheduleRequest selftestScheduleRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/system/selftest/schedules';

    // ignore: prefer_final_locals
    Object? postBody = selftestScheduleRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>['application/json'];


    return apiClient.invokeAPI(
      path,
      'POST',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 登记一条周期自检日程(写腿=admin 门;dailyAtUtc 拒绝手动任务)
  ///
  /// Parameters:
  ///
  /// * [SelftestScheduleRequest] selftestScheduleRequest (required):
  Future<SelftestScheduleView?> selftestSchedulesAdd(SelftestScheduleRequest selftestScheduleRequest, { Future<void>? abortTrigger, }) async {
    final response = await selftestSchedulesAddWithHttpInfo(selftestScheduleRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SelftestScheduleView',) as SelftestScheduleView;

    }
    return null;
  }

  /// 删除一条周期自检日程(写腿=admin 门)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> selftestSchedulesDeleteWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/system/selftest/schedules/{id}'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'DELETE',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 删除一条周期自检日程(写腿=admin 门)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<SelftestScheduleDeleteResponse?> selftestSchedulesDelete(String id, { Future<void>? abortTrigger, }) async {
    final response = await selftestSchedulesDeleteWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SelftestScheduleDeleteResponse',) as SelftestScheduleDeleteResponse;

    }
    return null;
  }

  /// 周期自检日程列表(maintenance_tasks 的 SELFTEST 投影)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> selftestSchedulesListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/system/selftest/schedules';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'GET',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 周期自检日程列表(maintenance_tasks 的 SELFTEST 投影)
  Future<SelftestSchedulesResponse?> selftestSchedulesList({ Future<void>? abortTrigger, }) async {
    final response = await selftestSchedulesListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SelftestSchedulesResponse',) as SelftestSchedulesResponse;

    }
    return null;
  }

  /// 触发一次硬盘自检(写腿=admin 门;读回附触发后重读,nil=重读不可用)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SelftestTriggerRequest] selftestTriggerRequest (required):
  Future<Response> selftestTriggerWithHttpInfo(SelftestTriggerRequest selftestTriggerRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/system/selftest/trigger';

    // ignore: prefer_final_locals
    Object? postBody = selftestTriggerRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>['application/json'];


    return apiClient.invokeAPI(
      path,
      'POST',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 触发一次硬盘自检(写腿=admin 门;读回附触发后重读,nil=重读不可用)
  ///
  /// Parameters:
  ///
  /// * [SelftestTriggerRequest] selftestTriggerRequest (required):
  Future<SelftestRunView?> selftestTrigger(SelftestTriggerRequest selftestTriggerRequest, { Future<void>? abortTrigger, }) async {
    final response = await selftestTriggerWithHttpInfo(selftestTriggerRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SelftestRunView',) as SelftestRunView;

    }
    return null;
  }

  /// 健康快照(三态:200 新鲜 / 409 OBSERVATION_STALE / typed 失败;disks 轴见 DiskView)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> statusGetWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/status';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'GET',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 健康快照(三态:200 新鲜 / 409 OBSERVATION_STALE / typed 失败;disks 轴见 DiskView)
  Future<StatusView?> statusGet({ Future<void>? abortTrigger, }) async {
    final response = await statusGetWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StatusView',) as StatusView;

    }
    return null;
  }

  /// 轻量短期资源历史(naslo-jaq,02-req §12;进程内样本环,重启即空,空环 = [])
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> statusHistoryGetWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/status/history';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'GET',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 轻量短期资源历史(naslo-jaq,02-req §12;进程内样本环,重启即空,空环 = [])
  Future<StatusHistoryView?> statusHistoryGet({ Future<void>? abortTrigger, }) async {
    final response = await statusHistoryGetWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StatusHistoryView',) as StatusHistoryView;

    }
    return null;
  }

  /// NAS 运行日志读面(naslo-uty.11;admin 门;scope/level/unit 会员校验在域)
  ///
  /// journal 尾部读取,条目最新在前。scope=nas 为 NAS 自身 unit 合并流 (unit 过滤可选);scope=managed 为已纳管服务,unit 必填且必须在册。 宿主全量日志归「高级查看」,不在本面词表。until 游标 = 上一页末行 的 at,下一页取更旧记录(独占边界);partial=true 声明本页在捕获 预算处截断(此时 hasMore 可能低估)。缺省只覆盖当前 boot。
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] scope (required):
  ///
  /// * [String] unit:
  ///
  /// * [String] level:
  ///
  /// * [String] from:
  ///
  /// * [String] until:
  ///
  /// * [int] limit:
  Future<Response> systemLogsListWithHttpInfo(String scope, { String? unit, String? level, String? from, String? until, int? limit, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/system-logs';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'scope', scope));
    if (unit != null) {
      queryParams.addAll(_queryParams('', 'unit', unit));
    }
    if (level != null) {
      queryParams.addAll(_queryParams('', 'level', level));
    }
    if (from != null) {
      queryParams.addAll(_queryParams('', 'from', from));
    }
    if (until != null) {
      queryParams.addAll(_queryParams('', 'until', until));
    }
    if (limit != null) {
      queryParams.addAll(_queryParams('', 'limit', limit));
    }

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'GET',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// NAS 运行日志读面(naslo-uty.11;admin 门;scope/level/unit 会员校验在域)
  ///
  /// journal 尾部读取,条目最新在前。scope=nas 为 NAS 自身 unit 合并流 (unit 过滤可选);scope=managed 为已纳管服务,unit 必填且必须在册。 宿主全量日志归「高级查看」,不在本面词表。until 游标 = 上一页末行 的 at,下一页取更旧记录(独占边界);partial=true 声明本页在捕获 预算处截断(此时 hasMore 可能低估)。缺省只覆盖当前 boot。
  ///
  /// Parameters:
  ///
  /// * [String] scope (required):
  ///
  /// * [String] unit:
  ///
  /// * [String] level:
  ///
  /// * [String] from:
  ///
  /// * [String] until:
  ///
  /// * [int] limit:
  Future<SystemLogPage?> systemLogsList(String scope, { String? unit, String? level, String? from, String? until, int? limit, Future<void>? abortTrigger, }) async {
    final response = await systemLogsListWithHttpInfo(scope, unit: unit, level: level, from: from, until: until, limit: limit, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SystemLogPage',) as SystemLogPage;

    }
    return null;
  }
}
