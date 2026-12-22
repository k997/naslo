//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class AppsApi {
  AppsApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 添加一条数据映射(naslo-0g55d)——target+被引用产品行(稳定 UID);域门逐字透传:Active 应用才可配置(卸载后 DEPENDENCY_BLOCKED)、引用缺席/墓碑共享 NOT_FOUND、同 target 撞 ALREADY_EXISTS。admin 门
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [AppVolumeMappingRequest] appVolumeMappingRequest (required):
  Future<Response> appsAddVolumeWithHttpInfo(String uid, AppVolumeMappingRequest appVolumeMappingRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/volumes'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = appVolumeMappingRequest;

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

  /// 添加一条数据映射(naslo-0g55d)——target+被引用产品行(稳定 UID);域门逐字透传:Active 应用才可配置(卸载后 DEPENDENCY_BLOCKED)、引用缺席/墓碑共享 NOT_FOUND、同 target 撞 ALREADY_EXISTS。admin 门
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [AppVolumeMappingRequest] appVolumeMappingRequest (required):
  Future<AppDataMappingView?> appsAddVolume(String uid, AppVolumeMappingRequest appVolumeMappingRequest, { Future<void>? abortTrigger, }) async {
    final response = await appsAddVolumeWithHttpInfo(uid, appVolumeMappingRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppDataMappingView',) as AppDataMappingView;

    }
    return null;
  }

  /// 接受 compose 文件当前内容为新基线(naslo-qwbcp;§7「保留外部修改」的收口)——外部修改→观察→人工接受新基线的产品闭环;expectedVersion 是 If-Match 语义的 CAS 锚(域判零行冲突 RESOURCE_VERSION_CONFLICT),acceptSecurityDeviations 是安全姿态豁免开关(naslo-41uf1 同形状;0v295 网络边界门不豁免)。域拒绝逐字透传。admin 门
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [AppsAcknowledgeComposeRequest] appsAcknowledgeComposeRequest (required):
  Future<Response> appsComposeAcknowledgeWithHttpInfo(String uid, AppsAcknowledgeComposeRequest appsAcknowledgeComposeRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/compose/acknowledge'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = appsAcknowledgeComposeRequest;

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

  /// 接受 compose 文件当前内容为新基线(naslo-qwbcp;§7「保留外部修改」的收口)——外部修改→观察→人工接受新基线的产品闭环;expectedVersion 是 If-Match 语义的 CAS 锚(域判零行冲突 RESOURCE_VERSION_CONFLICT),acceptSecurityDeviations 是安全姿态豁免开关(naslo-41uf1 同形状;0v295 网络边界门不豁免)。域拒绝逐字透传。admin 门
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [AppsAcknowledgeComposeRequest] appsAcknowledgeComposeRequest (required):
  Future<AppView?> appsComposeAcknowledge(String uid, AppsAcknowledgeComposeRequest appsAcknowledgeComposeRequest, { Future<void>? abortTrigger, }) async {
    final response = await appsComposeAcknowledgeWithHttpInfo(uid, appsAcknowledgeComposeRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppView',) as AppView;

    }
    return null;
  }

  /// compose 漂移观察(naslo-qwbcp;§7「保留外部修改」)——现算盘面指纹与记录基线比对,state 三词 Clean|Changed|Missing 逐字(Missing 是文件被外部删除的诚实事实,不折算);观测不落库不改文件。登录会话读面(『应用详情、Compose 声明』),不套 admin 写门
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> appsComposeDriftWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/compose/drift'
      .replaceAll('{uid}', uid);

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

  /// compose 漂移观察(naslo-qwbcp;§7「保留外部修改」)——现算盘面指纹与记录基线比对,state 三词 Clean|Changed|Missing 逐字(Missing 是文件被外部删除的诚实事实,不折算);观测不落库不改文件。登录会话读面(『应用详情、Compose 声明』),不套 admin 写门
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<AppDriftView?> appsComposeDrift(String uid, { Future<void>? abortTrigger, }) async {
    final response = await appsComposeDriftWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppDriftView',) as AppDriftView;

    }
    return null;
  }

  /// compose 声明只读投影(naslo-bvc;端口/数据映射展示面,现读盘面文件现解析、不落库;解析失败 typed 透传,引擎读回仍是运行授权的唯一裁决者)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> appsComposeProjectionWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/compose'
      .replaceAll('{uid}', uid);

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

  /// compose 声明只读投影(naslo-bvc;端口/数据映射展示面,现读盘面文件现解析、不落库;解析失败 typed 透传,引擎读回仍是运行授权的唯一裁决者)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<AppComposeView?> appsComposeProjection(String uid, { Future<void>? abortTrigger, }) async {
    final response = await appsComposeProjectionWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppComposeView',) as AppComposeView;

    }
    return null;
  }

  /// 删除数据(§7 单独确认:confirmDataLoss 必真 + If-Match;只删记录在案的应用自有数据目录,volume 映射引用的外部数据不在范围)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  ///
  /// * [AppDataDeleteRequest] appDataDeleteRequest (required):
  Future<Response> appsDataDeleteWithHttpInfo(String uid, String ifMatch, AppDataDeleteRequest appDataDeleteRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/data/delete'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = appDataDeleteRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'If-Match'] = parameterToString(ifMatch);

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

  /// 删除数据(§7 单独确认:confirmDataLoss 必真 + If-Match;只删记录在案的应用自有数据目录,volume 映射引用的外部数据不在范围)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  ///
  /// * [AppDataDeleteRequest] appDataDeleteRequest (required):
  Future<AppView?> appsDataDelete(String uid, String ifMatch, AppDataDeleteRequest appDataDeleteRequest, { Future<void>? abortTrigger, }) async {
    final response = await appsDataDeleteWithHttpInfo(uid, ifMatch, appDataDeleteRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppView',) as AppView;

    }
    return null;
  }

  /// 已运行容器发现(§4.1「发现是只读建议,不自动改配置」):引擎运行容器与管理册的差集 = External 候选,不自动接管;importable=false 的候选携带 notImportableReason(独立容器/多文件声明/证据不一致)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> appsExternalDiscoveryWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/external';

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

  /// 已运行容器发现(§4.1「发现是只读建议,不自动改配置」):引擎运行容器与管理册的差集 = External 候选,不自动接管;importable=false 的候选携带 notImportableReason(独立容器/多文件声明/证据不一致)
  Future<ExternalCandidatesView?> appsExternalDiscovery({ Future<void>? abortTrigger, }) async {
    final response = await appsExternalDiscoveryWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ExternalCandidatesView',) as ExternalCandidatesView;

    }
    return null;
  }

  /// 用户显式导入(§4.1「选择候选 → 确认真实身份和范围 → 登记产品引用」):containerIds 是用户确认的身份锚,域层对运行容器现场精确重验(§3.2 防同名继承)后按 6xx.2 语义登记 ExternalCompose(不转换不改写);零引擎写路径,未选择的候选零触碰
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [ExternalImportRequest] externalImportRequest (required):
  Future<Response> appsExternalImportWithHttpInfo(ExternalImportRequest externalImportRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/external/import';

    // ignore: prefer_final_locals
    Object? postBody = externalImportRequest;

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

  /// 用户显式导入(§4.1「选择候选 → 确认真实身份和范围 → 登记产品引用」):containerIds 是用户确认的身份锚,域层对运行容器现场精确重验(§3.2 防同名继承)后按 6xx.2 语义登记 ExternalCompose(不转换不改写);零引擎写路径,未选择的候选零触碰
  ///
  /// Parameters:
  ///
  /// * [ExternalImportRequest] externalImportRequest (required):
  Future<AppView?> appsExternalImport(ExternalImportRequest externalImportRequest, { Future<void>? abortTrigger, }) async {
    final response = await appsExternalImportWithHttpInfo(externalImportRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppView',) as AppView;

    }
    return null;
  }

  /// 单应用记录(entityVersion 是卸载/删除数据的 If-Match 基线)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> appsGetWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}'
      .replaceAll('{uid}', uid);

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

  /// 单应用记录(entityVersion 是卸载/删除数据的 If-Match 基线)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<AppView?> appsGet(String uid, { Future<void>? abortTrigger, }) async {
    final response = await appsGetWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppView',) as AppView;

    }
    return null;
  }

  /// 应用列表
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> appsListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps';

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

  /// 应用列表
  Future<AppsList200Response?> appsList({ Future<void>? abortTrigger, }) async {
    final response = await appsListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppsList200Response',) as AppsList200Response;

    }
    return null;
  }

  /// 数据映射清单(naslo-0g55d;§7「数据映射」)——映射表当前行逐条如实,缺席应用 typed NOT_FOUND。会话读面(应用详情可读,compose/drift 同门)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> appsListVolumesWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/volumes'
      .replaceAll('{uid}', uid);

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

  /// 数据映射清单(naslo-0g55d;§7「数据映射」)——映射表当前行逐条如实,缺席应用 typed NOT_FOUND。会话读面(应用详情可读,compose/drift 同门)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<AppDataMappingList?> appsListVolumes(String uid, { Future<void>? abortTrigger, }) async {
    final response = await appsListVolumesWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppDataMappingList',) as AppDataMappingList;

    }
    return null;
  }

  /// 有界日志回看(§7「管理含日志」;tail 1..10000 行,全部服务或单个具名服务;有界回看不是长连流,流式如裁决需要另行开票)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [int] tail (required):
  ///   回看行数(有界预算;区间外由 provider 的 pinned 语法 typed 拒绝)
  ///
  /// * [String] service:
  ///   可选单服务选择器;缺 = 全部服务
  Future<Response> appsLogsWithHttpInfo(String uid, int tail, { String? service, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/logs'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'tail', tail));
    if (service != null) {
      queryParams.addAll(_queryParams('', 'service', service));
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

  /// 有界日志回看(§7「管理含日志」;tail 1..10000 行,全部服务或单个具名服务;有界回看不是长连流,流式如裁决需要另行开票)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [int] tail (required):
  ///   回看行数(有界预算;区间外由 provider 的 pinned 语法 typed 拒绝)
  ///
  /// * [String] service:
  ///   可选单服务选择器;缺 = 全部服务
  Future<AppLogsView?> appsLogs(String uid, int tail, { String? service, Future<void>? abortTrigger, }) async {
    final response = await appsLogsWithHttpInfo(uid, tail, service: service, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppLogsView',) as AppLogsView;

    }
    return null;
  }

  /// 删除一条数据映射(naslo-0g55d)——零行是 typed NOT_FOUND(删除不是可重复授予)。admin 门
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] volumeUid (required):
  Future<Response> appsRemoveVolumeWithHttpInfo(String uid, String volumeUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/volumes/{volumeUid}'
      .replaceAll('{uid}', uid)
      .replaceAll('{volumeUid}', volumeUid);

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

  /// 删除一条数据映射(naslo-0g55d)——零行是 typed NOT_FOUND(删除不是可重复授予)。admin 门
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] volumeUid (required):
  Future<void> appsRemoveVolume(String uid, String volumeUid, { Future<void>? abortTrigger, }) async {
    final response = await appsRemoveVolumeWithHttpInfo(uid, volumeUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 基本状态观察(§7 靠观察呈现,无 desired-state;Health \"none\" = 无 HEALTHCHECK 声明,不折算 healthy)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> appsRuntimeObserveWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/runtime'
      .replaceAll('{uid}', uid);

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

  /// 基本状态观察(§7 靠观察呈现,无 desired-state;Health \"none\" = 无 HEALTHCHECK 声明,不折算 healthy)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<AppRuntimeView?> appsRuntimeObserve(String uid, { Future<void>? abortTrigger, }) async {
    final response = await appsRuntimeObserveWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppRuntimeView',) as AppRuntimeView;

    }
    return null;
  }

  /// 启动(compose Up;成功以引擎 ps 读回复核;跨应用隔离不能确认时 typed DEPENDENCY_BLOCKED 拒启,容器事实与拒启事实同回执如实呈报)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> appsStartWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/start'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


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

  /// 启动(compose Up;成功以引擎 ps 读回复核;跨应用隔离不能确认时 typed DEPENDENCY_BLOCKED 拒启,容器事实与拒启事实同回执如实呈报)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<AppRuntimeView?> appsStart(String uid, { Future<void>? abortTrigger, }) async {
    final response = await appsStartWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppRuntimeView',) as AppRuntimeView;

    }
    return null;
  }

  /// 停止(compose down;幂等,已缺席项目是干净的 Known=true)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> appsStopWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/stop'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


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

  /// 停止(compose down;幂等,已缺席项目是干净的 Known=true)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<AppRuntimeView?> appsStop(String uid, { Future<void>? abortTrigger, }) async {
    final response = await appsStopWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppRuntimeView',) as AppRuntimeView;

    }
    return null;
  }

  /// 显式接管导入的 ExternalCompose 实例(naslo-q8s4p,裁决 2026-11-16)——接管后升级/停止/拆除按原 compose 项目名驱动;接管时现场重验运行事实并复核网络边界与安全姿态门;接管事实落审计。升级按 Generic 档(无跨版本恢复保证)。admin 门
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   预览读到的 entityVersion 作确认锚(漂移 409,重读重确认)
  ///
  /// * [AppsTakeOverRequest] appsTakeOverRequest (required):
  Future<Response> appsTakeOverWithHttpInfo(String uid, String ifMatch, AppsTakeOverRequest appsTakeOverRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/takeover'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = appsTakeOverRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'If-Match'] = parameterToString(ifMatch);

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

  /// 显式接管导入的 ExternalCompose 实例(naslo-q8s4p,裁决 2026-11-16)——接管后升级/停止/拆除按原 compose 项目名驱动;接管时现场重验运行事实并复核网络边界与安全姿态门;接管事实落审计。升级按 Generic 档(无跨版本恢复保证)。admin 门
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   预览读到的 entityVersion 作确认锚(漂移 409,重读重确认)
  ///
  /// * [AppsTakeOverRequest] appsTakeOverRequest (required):
  Future<AppView?> appsTakeOver(String uid, String ifMatch, AppsTakeOverRequest appsTakeOverRequest, { Future<void>? abortTrigger, }) async {
    final response = await appsTakeOverWithHttpInfo(uid, ifMatch, appsTakeOverRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppView',) as AppView;

    }
    return null;
  }

  /// 卸载(停止管理;默认保留数据,§7;compose 类先经 Runtime Down 拿到可证拆除结局,不可证拒绝且记录保持 Active)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  Future<Response> appsUninstallWithHttpInfo(String uid, String ifMatch, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'If-Match'] = parameterToString(ifMatch);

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

  /// 卸载(停止管理;默认保留数据,§7;compose 类先经 Runtime Down 拿到可证拆除结局,不可证拒绝且记录保持 Active)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  Future<AppView?> appsUninstall(String uid, String ifMatch, { Future<void>? abortTrigger, }) async {
    final response = await appsUninstallWithHttpInfo(uid, ifMatch, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppView',) as AppView;

    }
    return null;
  }

  /// 用户触发的升级(§7「Generic App 更新由用户触发」;compose pull 新镜像后收敛,结局以 ps 读回证明;确认门 = If-Match 锚 + confirmUpgrade 显式确认;确定性失败零重试,记录零写入)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   预览读到的 entityVersion 作确认锚(漂移 409,重读重确认)
  ///
  /// * [AppUpgradeRequest] appUpgradeRequest (required):
  Future<Response> appsUpgradeWithHttpInfo(String uid, String ifMatch, AppUpgradeRequest appUpgradeRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/upgrade'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = appUpgradeRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'If-Match'] = parameterToString(ifMatch);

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

  /// 用户触发的升级(§7「Generic App 更新由用户触发」;compose pull 新镜像后收敛,结局以 ps 读回证明;确认门 = If-Match 锚 + confirmUpgrade 显式确认;确定性失败零重试,记录零写入)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   预览读到的 entityVersion 作确认锚(漂移 409,重读重确认)
  ///
  /// * [AppUpgradeRequest] appUpgradeRequest (required):
  Future<AppRuntimeView?> appsUpgrade(String uid, String ifMatch, AppUpgradeRequest appUpgradeRequest, { Future<void>? abortTrigger, }) async {
    final response = await appsUpgradeWithHttpInfo(uid, ifMatch, appUpgradeRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppRuntimeView',) as AppRuntimeView;

    }
    return null;
  }

  /// 数据映射的运行时确认(naslo-0g55d)——引擎 inspect 读回的逐容器真实挂载与映射表对照的双源收据;观察腿不可证 typed 降级逐字透传(不折算成「无挂载」)。会话读面
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> appsVolumeMountsWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/{uid}/mounts'
      .replaceAll('{uid}', uid);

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

  /// 数据映射的运行时确认(naslo-0g55d)——引擎 inspect 读回的逐容器真实挂载与映射表对照的双源收据;观察腿不可证 typed 降级逐字透传(不折算成「无挂载」)。会话读面
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<AppVolumeMountsView?> appsVolumeMounts(String uid, { Future<void>? abortTrigger, }) async {
    final response = await appsVolumeMountsWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppVolumeMountsView',) as AppVolumeMountsView;

    }
    return null;
  }

  /// 源的目录条目(thin metadata + compose 原文)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [String] acceptLanguage:
  ///   v2 源按精确 locale 标签选择翻译；未命中时回退到 default_locale。
  Future<Response> catalogEntriesListWithHttpInfo(String id, { String? acceptLanguage, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/catalog/sources/{id}/entries'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (acceptLanguage != null) {
      headerParams[r'Accept-Language'] = parameterToString(acceptLanguage);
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

  /// 源的目录条目(thin metadata + compose 原文)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [String] acceptLanguage:
  ///   v2 源按精确 locale 标签选择翻译；未命中时回退到 default_locale。
  Future<CatalogEntriesResponse?> catalogEntriesList(String id, { String? acceptLanguage, Future<void>? abortTrigger, }) async {
    final response = await catalogEntriesListWithHttpInfo(id, acceptLanguage: acceptLanguage, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'CatalogEntriesResponse',) as CatalogEntriesResponse;

    }
    return null;
  }

  /// 安装向导(普通模式 Params / 高级模式 compose 原文透传;必带 Idempotency-Key,账本在域)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [CatalogInstallRequest] catalogInstallRequest (required):
  ///
  /// * [String] acceptLanguage:
  ///   v2 源按精确 locale 标签选择应用名称；未命中时回退到 default_locale。
  Future<Response> catalogInstallWithHttpInfo(String idempotencyKey, CatalogInstallRequest catalogInstallRequest, { String? acceptLanguage, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/catalog/install';

    // ignore: prefer_final_locals
    Object? postBody = catalogInstallRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'Idempotency-Key'] = parameterToString(idempotencyKey);
    if (acceptLanguage != null) {
      headerParams[r'Accept-Language'] = parameterToString(acceptLanguage);
    }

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

  /// 安装向导(普通模式 Params / 高级模式 compose 原文透传;必带 Idempotency-Key,账本在域)
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [CatalogInstallRequest] catalogInstallRequest (required):
  ///
  /// * [String] acceptLanguage:
  ///   v2 源按精确 locale 标签选择应用名称；未命中时回退到 default_locale。
  Future<CatalogInstallResponse?> catalogInstall(String idempotencyKey, CatalogInstallRequest catalogInstallRequest, { String? acceptLanguage, Future<void>? abortTrigger, }) async {
    final response = await catalogInstallWithHttpInfo(idempotencyKey, catalogInstallRequest, acceptLanguage: acceptLanguage, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'CatalogInstallResponse',) as CatalogInstallResponse;

    }
    return null;
  }

  /// 添加源(请求体没有 kind 字段——带 kind 的请求体 422;用户添加的源在域落 ThirdParty)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [CatalogSourceAddRequest] catalogSourceAddRequest (required):
  Future<Response> catalogSourceAddWithHttpInfo(CatalogSourceAddRequest catalogSourceAddRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/catalog/sources';

    // ignore: prefer_final_locals
    Object? postBody = catalogSourceAddRequest;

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

  /// 添加源(请求体没有 kind 字段——带 kind 的请求体 422;用户添加的源在域落 ThirdParty)
  ///
  /// Parameters:
  ///
  /// * [CatalogSourceAddRequest] catalogSourceAddRequest (required):
  Future<CatalogSourceView?> catalogSourceAdd(CatalogSourceAddRequest catalogSourceAddRequest, { Future<void>? abortTrigger, }) async {
    final response = await catalogSourceAddWithHttpInfo(catalogSourceAddRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'CatalogSourceView',) as CatalogSourceView;

    }
    return null;
  }

  /// 移除源
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> catalogSourceRemoveWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/catalog/sources/{id}'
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

  /// 移除源
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<CatalogSourceRemove200Response?> catalogSourceRemove(String id, { Future<void>? abortTrigger, }) async {
    final response = await catalogSourceRemoveWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'CatalogSourceRemove200Response',) as CatalogSourceRemove200Response;

    }
    return null;
  }

  /// 目录源列表(kind 是来源标注,非认证等级)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> catalogSourcesListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/catalog/sources';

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

  /// 目录源列表(kind 是来源标注,非认证等级)
  Future<CatalogSourcesList200Response?> catalogSourcesList({ Future<void>? abortTrigger, }) async {
    final response = await catalogSourcesListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'CatalogSourcesList200Response',) as CatalogSourcesList200Response;

    }
    return null;
  }

  /// 销毁官方集成已卸载应用的自有数据(§7 删除数据单独确认:If-Match + 显式 confirmDataLoss 两段都必给;只删应用记录在案的自有数据目录,Shared Folder/External Library 的宿主原目录从来不在范围内)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  ///
  /// * [OfficialDeleteDataRequest] officialDeleteDataRequest (required):
  Future<Response> officialDeleteDataWithHttpInfo(String uid, String ifMatch, OfficialDeleteDataRequest officialDeleteDataRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/official/{uid}/data/delete'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = officialDeleteDataRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'If-Match'] = parameterToString(ifMatch);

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

  /// 销毁官方集成已卸载应用的自有数据(§7 删除数据单独确认:If-Match + 显式 confirmDataLoss 两段都必给;只删应用记录在案的自有数据目录,Shared Folder/External Library 的宿主原目录从来不在范围内)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  ///
  /// * [OfficialDeleteDataRequest] officialDeleteDataRequest (required):
  Future<AppView?> officialDeleteData(String uid, String ifMatch, OfficialDeleteDataRequest officialDeleteDataRequest, { Future<void>? abortTrigger, }) async {
    final response = await officialDeleteDataWithHttpInfo(uid, ifMatch, officialDeleteDataRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppView',) as AppView;

    }
    return null;
  }

  /// 官方 Immich 集成安装(同 jellyfin 腿;DBPassword 由传输层 crypto/rand 铸造,不过 wire)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [OfficialImmichInstallRequest] officialImmichInstallRequest (required):
  Future<Response> officialImmichInstallWithHttpInfo(OfficialImmichInstallRequest officialImmichInstallRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/official/immich/install';

    // ignore: prefer_final_locals
    Object? postBody = officialImmichInstallRequest;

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

  /// 官方 Immich 集成安装(同 jellyfin 腿;DBPassword 由传输层 crypto/rand 铸造,不过 wire)
  ///
  /// Parameters:
  ///
  /// * [OfficialImmichInstallRequest] officialImmichInstallRequest (required):
  Future<OfficialJellyfinInstall201Response?> officialImmichInstall(OfficialImmichInstallRequest officialImmichInstallRequest, { Future<void>? abortTrigger, }) async {
    final response = await officialImmichInstallWithHttpInfo(officialImmichInstallRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OfficialJellyfinInstall201Response',) as OfficialJellyfinInstall201Response;

    }
    return null;
  }

  /// 官方 Jellyfin 集成安装(naslo-27se:专用 admin 路由——catalog 产物恒 Generic,Official 不经该路径;Manager 编排 Install*→Start*→Core 窄面登记实例行;按名续作:同名 Active Official 在场则跳过安装直走启动+登记)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [OfficialJellyfinInstallRequest] officialJellyfinInstallRequest (required):
  Future<Response> officialJellyfinInstallWithHttpInfo(OfficialJellyfinInstallRequest officialJellyfinInstallRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/official/jellyfin/install';

    // ignore: prefer_final_locals
    Object? postBody = officialJellyfinInstallRequest;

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

  /// 官方 Jellyfin 集成安装(naslo-27se:专用 admin 路由——catalog 产物恒 Generic,Official 不经该路径;Manager 编排 Install*→Start*→Core 窄面登记实例行;按名续作:同名 Active Official 在场则跳过安装直走启动+登记)
  ///
  /// Parameters:
  ///
  /// * [OfficialJellyfinInstallRequest] officialJellyfinInstallRequest (required):
  Future<OfficialJellyfinInstall201Response?> officialJellyfinInstall(OfficialJellyfinInstallRequest officialJellyfinInstallRequest, { Future<void>? abortTrigger, }) async {
    final response = await officialJellyfinInstallWithHttpInfo(officialJellyfinInstallRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OfficialJellyfinInstall201Response',) as OfficialJellyfinInstall201Response;

    }
    return null;
  }

  /// 官方集成运行时观察(naslo-sqfed:被托管容器/服务的实际运行状态——compose ps 引擎读回,无 If-Match、无副作用、零审计零落库;三值如实——空 services 是项目缺席的可证事实,不可证降级 typed 503 逐字透传,绝不折算;观察是登录会话读面,不是管理写动作)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> officialObserveRuntimeWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/official/{uid}/runtime'
      .replaceAll('{uid}', uid);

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

  /// 官方集成运行时观察(naslo-sqfed:被托管容器/服务的实际运行状态——compose ps 引擎读回,无 If-Match、无副作用、零审计零落库;三值如实——空 services 是项目缺席的可证事实,不可证降级 typed 503 逐字透传,绝不折算;观察是登录会话读面,不是管理写动作)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<AppRuntimeView?> officialObserveRuntime(String uid, { Future<void>? abortTrigger, }) async {
    final response = await officialObserveRuntimeWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppRuntimeView',) as AppRuntimeView;

    }
    return null;
  }

  /// 操作员显式回退(naslo-1m6iy:parked 升级 journal 的显式结算入口——只服务 recovery_eligibility=pre-start-rollback 的形态,新容器未起、数据未动、声明从已证备份逐文件 sha256 复核还原;资格不符 typed 409 逐字携带当前资格词,manual-recovery-required 永不开放自动回退(不 downgrade 数据);先只读观察裁决再还原,无 If-Match——回退零 apps 行 CAS 移动,journal 并发由域的结算两段式守卫)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [OfficialRecoveryRollbackRequest] officialRecoveryRollbackRequest (required):
  Future<Response> officialRecoveryRollbackWithHttpInfo(String uid, OfficialRecoveryRollbackRequest officialRecoveryRollbackRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/official/{uid}/recovery/rollback'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = officialRecoveryRollbackRequest;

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

  /// 操作员显式回退(naslo-1m6iy:parked 升级 journal 的显式结算入口——只服务 recovery_eligibility=pre-start-rollback 的形态,新容器未起、数据未动、声明从已证备份逐文件 sha256 复核还原;资格不符 typed 409 逐字携带当前资格词,manual-recovery-required 永不开放自动回退(不 downgrade 数据);先只读观察裁决再还原,无 If-Match——回退零 apps 行 CAS 移动,journal 并发由域的结算两段式守卫)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [OfficialRecoveryRollbackRequest] officialRecoveryRollbackRequest (required):
  Future<OfficialRecoveryView?> officialRecoveryRollback(String uid, OfficialRecoveryRollbackRequest officialRecoveryRollbackRequest, { Future<void>? abortTrigger, }) async {
    final response = await officialRecoveryRollbackWithHttpInfo(uid, officialRecoveryRollbackRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OfficialRecoveryView',) as OfficialRecoveryView;

    }
    return null;
  }

  /// 官方集成启动(naslo-z7qd:专用 admin 路由——通用 /api/v1/apps/{uid}/_* 族对 Official 恒 typed NOT_IMPLEMENTED;集成由 Manager 按 compose env 端口键鉴别,路径不带 kind;三值回执如实,UNCERTAIN 逐字透传不重驱)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> officialStartWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/official/{uid}/start'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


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

  /// 官方集成启动(naslo-z7qd:专用 admin 路由——通用 /api/v1/apps/{uid}/_* 族对 Official 恒 typed NOT_IMPLEMENTED;集成由 Manager 按 compose env 端口键鉴别,路径不带 kind;三值回执如实,UNCERTAIN 逐字透传不重驱)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<AppRuntimeView?> officialStart(String uid, { Future<void>? abortTrigger, }) async {
    final response = await officialStartWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppRuntimeView',) as AppRuntimeView;

    }
    return null;
  }

  /// 官方集成停止(同 start 腿;compose down,幂等,已缺席项目是干净的 Known=true)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> officialStopWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/official/{uid}/stop'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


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

  /// 官方集成停止(同 start 腿;compose down,幂等,已缺席项目是干净的 Known=true)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<AppRuntimeView?> officialStop(String uid, { Future<void>? abortTrigger, }) async {
    final response = await officialStopWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppRuntimeView',) as AppRuntimeView;

    }
    return null;
  }

  /// 官方集成卸载(停止管理,§7 默认保留数据;编排次序:先经 Core 服务令牌窄面注销实例行停止对外声明,再卸载 apps 行——反序会让已拆除的容器继续被能力探针声明;数据销毁走 data/delete 单独确认)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  Future<Response> officialUninstallWithHttpInfo(String uid, String ifMatch, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/official/{uid}'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'If-Match'] = parameterToString(ifMatch);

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

  /// 官方集成卸载(停止管理,§7 默认保留数据;编排次序:先经 Core 服务令牌窄面注销实例行停止对外声明,再卸载 apps 行——反序会让已拆除的容器继续被能力探针声明;数据销毁走 data/delete 单独确认)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  Future<AppView?> officialUninstall(String uid, String ifMatch, { Future<void>? abortTrigger, }) async {
    final response = await officialUninstallWithHttpInfo(uid, ifMatch, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AppView',) as AppView;

    }
    return null;
  }

  /// 官方集成升级(naslo-z7qd:用户事实的重新声明——宿主端口 + 可选挂载集 + 跨版本升级的独立确认 acceptNoRollbackGuarantee;容器身份与数据库口令不在 wire 上,由 Manager 侧持有;place → CAS → converge,不自动回滚官方配置)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  ///
  /// * [OfficialUpgradeRequest] officialUpgradeRequest (required):
  Future<Response> officialUpgradeWithHttpInfo(String uid, String ifMatch, OfficialUpgradeRequest officialUpgradeRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/apps/official/{uid}/upgrade'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = officialUpgradeRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'If-Match'] = parameterToString(ifMatch);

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

  /// 官方集成升级(naslo-z7qd:用户事实的重新声明——宿主端口 + 可选挂载集 + 跨版本升级的独立确认 acceptNoRollbackGuarantee;容器身份与数据库口令不在 wire 上,由 Manager 侧持有;place → CAS → converge,不自动回滚官方配置)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  ///
  /// * [OfficialUpgradeRequest] officialUpgradeRequest (required):
  Future<OfficialUpgrade200Response?> officialUpgrade(String uid, String ifMatch, OfficialUpgradeRequest officialUpgradeRequest, { Future<void>? abortTrigger, }) async {
    final response = await officialUpgradeWithHttpInfo(uid, ifMatch, officialUpgradeRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OfficialUpgrade200Response',) as OfficialUpgrade200Response;

    }
    return null;
  }
}
