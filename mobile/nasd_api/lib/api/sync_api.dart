//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class SyncApi {
  SyncApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 任务的 OPEN 冲突(决议视图;未知 job 与零冲突同一诚实空答)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  Future<Response> syncConflictsListWithHttpInfo(String jobUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs/{jobUid}/conflicts'
      .replaceAll('{jobUid}', jobUid);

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

  /// 任务的 OPEN 冲突(决议视图;未知 job 与零冲突同一诚实空答)
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  Future<SyncConflictsResponse?> syncConflictsList(String jobUid, { Future<void>? abortTrigger, }) async {
    final response = await syncConflictsListWithHttpInfo(jobUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncConflictsResponse',) as SyncConflictsResponse;

    }
    return null;
  }

  /// 执行选集 Plan(必带 Idempotency-Key;钉扎逐字来自冲突视图)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [SyncResolveInput] syncResolveInput (required):
  Future<Response> syncConflictsResolveWithHttpInfo(String jobUid, String idempotencyKey, SyncResolveInput syncResolveInput, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs/{jobUid}/conflicts/resolve'
      .replaceAll('{jobUid}', jobUid);

    // ignore: prefer_final_locals
    Object? postBody = syncResolveInput;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'Idempotency-Key'] = parameterToString(idempotencyKey);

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

  /// 执行选集 Plan(必带 Idempotency-Key;钉扎逐字来自冲突视图)
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [SyncResolveInput] syncResolveInput (required):
  Future<SyncResolveResult?> syncConflictsResolve(String jobUid, String idempotencyKey, SyncResolveInput syncResolveInput, { Future<void>? abortTrigger, }) async {
    final response = await syncConflictsResolveWithHttpInfo(jobUid, idempotencyKey, syncResolveInput, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncResolveResult',) as SyncResolveResult;

    }
    return null;
  }

  /// 能力三态查询(真实探针,非破坏性;判定单一权威在域 CapabilityModeMatrix,本面只投影)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> syncEndpointCapabilitiesWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/endpoints/{uid}/capabilities'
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

  /// 能力三态查询(真实探针,非破坏性;判定单一权威在域 CapabilityModeMatrix,本面只投影)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<SyncEndpointCapabilitiesView?> syncEndpointCapabilities(String uid, { Future<void>? abortTrigger, }) async {
    final response = await syncEndpointCapabilitiesWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncEndpointCapabilitiesView',) as SyncEndpointCapabilitiesView;

    }
    return null;
  }

  /// 移除端点登记(未知 uid typed NOT_FOUND;密封 blob 不回删——孤儿信封不可寻址)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> syncEndpointDeleteWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/endpoints/{uid}'
      .replaceAll('{uid}', uid);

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

  /// 移除端点登记(未知 uid typed NOT_FOUND;密封 blob 不回删——孤儿信封不可寻址)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<void> syncEndpointDelete(String uid, { Future<void>? abortTrigger, }) async {
    final response = await syncEndpointDeleteWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 登记远端同步端点(TOFU:操作员首连观察的 SHA256: 宿主钥指纹必携;凭据密封入库,uid/ref 服务端铸造)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SyncEndpointCreate] syncEndpointCreate (required):
  Future<Response> syncEndpointRegisterWithHttpInfo(SyncEndpointCreate syncEndpointCreate, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/endpoints';

    // ignore: prefer_final_locals
    Object? postBody = syncEndpointCreate;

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

  /// 登记远端同步端点(TOFU:操作员首连观察的 SHA256: 宿主钥指纹必携;凭据密封入库,uid/ref 服务端铸造)
  ///
  /// Parameters:
  ///
  /// * [SyncEndpointCreate] syncEndpointCreate (required):
  Future<SyncEndpointView?> syncEndpointRegister(SyncEndpointCreate syncEndpointCreate, { Future<void>? abortTrigger, }) async {
    final response = await syncEndpointRegisterWithHttpInfo(syncEndpointCreate, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncEndpointView',) as SyncEndpointView;

    }
    return null;
  }

  /// 同步端点登记簿全列表(凭据只有密封引用,视图永不携带材料或引用值)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> syncEndpointsListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/endpoints';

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

  /// 同步端点登记簿全列表(凭据只有密封引用,视图永不携带材料或引用值)
  Future<SyncEndpointsListResponse?> syncEndpointsList({ Future<void>? abortTrigger, }) async {
    final response = await syncEndpointsListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncEndpointsListResponse',) as SyncEndpointsListResponse;

    }
    return null;
  }

  /// 单查一行 run(会话门;未知 uid 同一 typed NOT_FOUND)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [String] runUid (required):
  Future<Response> syncGetRunWithHttpInfo(String jobUid, String runUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs/{jobUid}/runs/{runUid}'
      .replaceAll('{jobUid}', jobUid)
      .replaceAll('{runUid}', runUid);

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

  /// 单查一行 run(会话门;未知 uid 同一 typed NOT_FOUND)
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [String] runUid (required):
  Future<SyncRunView?> syncGetRun(String jobUid, String runUid, { Future<void>? abortTrigger, }) async {
    final response = await syncGetRunWithHttpInfo(jobUid, runUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncRunView',) as SyncRunView;

    }
    return null;
  }

  /// 删除传播的显式授权(幂等重放原授权戳;非 MIRROR_MIRROR/无删除能力 typed 拒绝)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [SyncJobAuthorizeDeletionRequest] syncJobAuthorizeDeletionRequest (required):
  Future<Response> syncJobAuthorizeDeletionWithHttpInfo(String jobUid, SyncJobAuthorizeDeletionRequest syncJobAuthorizeDeletionRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs/{jobUid}/authorize-deletion'
      .replaceAll('{jobUid}', jobUid);

    // ignore: prefer_final_locals
    Object? postBody = syncJobAuthorizeDeletionRequest;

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

  /// 删除传播的显式授权(幂等重放原授权戳;非 MIRROR_MIRROR/无删除能力 typed 拒绝)
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [SyncJobAuthorizeDeletionRequest] syncJobAuthorizeDeletionRequest (required):
  Future<SyncAuthorizeDeletionResult?> syncJobAuthorizeDeletion(String jobUid, SyncJobAuthorizeDeletionRequest syncJobAuthorizeDeletionRequest, { Future<void>? abortTrigger, }) async {
    final response = await syncJobAuthorizeDeletionWithHttpInfo(jobUid, syncJobAuthorizeDeletionRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncAuthorizeDeletionResult',) as SyncAuthorizeDeletionResult;

    }
    return null;
  }

  /// 创建同步任务(MVP 准入 ONE_WAY/FAIL/KEEP_REMOTE 在域;uid 服务端铸造)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SyncJobSpec] syncJobSpec (required):
  Future<Response> syncJobCreateWithHttpInfo(SyncJobSpec syncJobSpec, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs';

    // ignore: prefer_final_locals
    Object? postBody = syncJobSpec;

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

  /// 创建同步任务(MVP 准入 ONE_WAY/FAIL/KEEP_REMOTE 在域;uid 服务端铸造)
  ///
  /// Parameters:
  ///
  /// * [SyncJobSpec] syncJobSpec (required):
  Future<SyncJobView?> syncJobCreate(SyncJobSpec syncJobSpec, { Future<void>? abortTrigger, }) async {
    final response = await syncJobCreateWithHttpInfo(syncJobSpec, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncJobView',) as SyncJobView;

    }
    return null;
  }

  /// 镜像差异预览(只读;授权状态由逐项 requiresAuthorization 标注,预览不改变差异事实)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  Future<Response> syncJobPreviewWithHttpInfo(String jobUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs/{jobUid}/preview'
      .replaceAll('{jobUid}', jobUid);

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

  /// 镜像差异预览(只读;授权状态由逐项 requiresAuthorization 标注,预览不改变差异事实)
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  Future<SyncPreview?> syncJobPreview(String jobUid, { Future<void>? abortTrigger, }) async {
    final response = await syncJobPreviewWithHttpInfo(jobUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncPreview',) as SyncPreview;

    }
    return null;
  }

  /// 显式重接纳基线(无字段命令体 `{}`;无幂等键——观察性命令零累积副作用)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [Map<String, Object?>] requestBody (required):
  Future<Response> syncJobRebaselineWithHttpInfo(String jobUid, Map<String, Object?> requestBody, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs/{jobUid}/rebaseline'
      .replaceAll('{jobUid}', jobUid);

    // ignore: prefer_final_locals
    Object? postBody = requestBody;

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

  /// 显式重接纳基线(无字段命令体 `{}`;无幂等键——观察性命令零累积副作用)
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [Map<String, Object?>] requestBody (required):
  Future<SyncRebaselineResult?> syncJobRebaseline(String jobUid, Map<String, Object?> requestBody, { Future<void>? abortTrigger, }) async {
    final response = await syncJobRebaselineWithHttpInfo(jobUid, requestBody, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncRebaselineResult',) as SyncRebaselineResult;

    }
    return null;
  }

  /// 同步任务列表(keyset on (created_at,uid),新→旧;mobile-scope.md §2.2 B3 已落地)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [int] limit:
  ///
  /// * [String] cursor:
  ///   \"<createdAt>|<uid>\" 锚
  Future<Response> syncJobsListWithHttpInfo({ int? limit, String? cursor, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (limit != null) {
      queryParams.addAll(_queryParams('', 'limit', limit));
    }
    if (cursor != null) {
      queryParams.addAll(_queryParams('', 'cursor', cursor));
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

  /// 同步任务列表(keyset on (created_at,uid),新→旧;mobile-scope.md §2.2 B3 已落地)
  ///
  /// Parameters:
  ///
  /// * [int] limit:
  ///
  /// * [String] cursor:
  ///   \"<createdAt>|<uid>\" 锚
  Future<SyncJobsListResponse?> syncJobsList({ int? limit, String? cursor, Future<void>? abortTrigger, }) async {
    final response = await syncJobsListWithHttpInfo(limit: limit, cursor: cursor, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncJobsListResponse',) as SyncJobsListResponse;

    }
    return null;
  }

  /// 一个任务的最近 run 历史(会话门;新→旧)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [int] limit:
  Future<Response> syncListRunsWithHttpInfo(String jobUid, { int? limit, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs/{jobUid}/runs'
      .replaceAll('{jobUid}', jobUid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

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

  /// 一个任务的最近 run 历史(会话门;新→旧)
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [int] limit:
  Future<SyncListRuns200Response?> syncListRuns(String jobUid, { int? limit, Future<void>? abortTrigger, }) async {
    final response = await syncListRunsWithHttpInfo(jobUid, limit: limit, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncListRuns200Response',) as SyncListRuns200Response;

    }
    return null;
  }

  /// 暂停任务调度(admin;停未来自动触发,在途 run 不中断,手动运行仍可用)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  Future<Response> syncPauseJobWithHttpInfo(String jobUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs/{jobUid}/pause'
      .replaceAll('{jobUid}', jobUid);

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

  /// 暂停任务调度(admin;停未来自动触发,在途 run 不中断,手动运行仍可用)
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  Future<SyncJobSummary?> syncPauseJob(String jobUid, { Future<void>? abortTrigger, }) async {
    final response = await syncPauseJobWithHttpInfo(jobUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncJobSummary',) as SyncJobSummary;

    }
    return null;
  }

  /// 恢复任务调度(admin;只重开调度门,不重新授权删除传播,不绕过风险状态)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  Future<Response> syncResumeJobWithHttpInfo(String jobUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs/{jobUid}/resume'
      .replaceAll('{jobUid}', jobUid);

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

  /// 恢复任务调度(admin;只重开调度门,不重新授权删除传播,不绕过风险状态)
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  Future<SyncJobSummary?> syncResumeJob(String jobUid, { Future<void>? abortTrigger, }) async {
    final response = await syncResumeJobWithHttpInfo(jobUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncJobSummary',) as SyncJobSummary;

    }
    return null;
  }

  /// 手动运行一次同步任务(admin;必带 Idempotency-Key;与定时触发共用引擎,在途第二个 409 OPERATION_IN_PROGRESS)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<Response> syncRunJobWithHttpInfo(String jobUid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sync/jobs/{jobUid}/run'
      .replaceAll('{jobUid}', jobUid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'Idempotency-Key'] = parameterToString(idempotencyKey);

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

  /// 手动运行一次同步任务(admin;必带 Idempotency-Key;与定时触发共用引擎,在途第二个 409 OPERATION_IN_PROGRESS)
  ///
  /// Parameters:
  ///
  /// * [String] jobUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<SyncRunAccepted?> syncRunJob(String jobUid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    final response = await syncRunJobWithHttpInfo(jobUid, idempotencyKey, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SyncRunAccepted',) as SyncRunAccepted;

    }
    return null;
  }
}
