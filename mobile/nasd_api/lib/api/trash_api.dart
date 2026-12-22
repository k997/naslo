//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class TrashApi {
  TrashApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 批量删除进回收站(35lga 票B;kind files.trash.batch 的 NORMAL Operation,逐项落 file_trash_items 证据行;必带 Idempotency-Key)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [TrashBatchSubmitRequest] trashBatchSubmitRequest (required):
  Future<Response> trashBatchSubmitWithHttpInfo(String idempotencyKey, TrashBatchSubmitRequest trashBatchSubmitRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/trash/batch';

    // ignore: prefer_final_locals
    Object? postBody = trashBatchSubmitRequest;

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

  /// 批量删除进回收站(35lga 票B;kind files.trash.batch 的 NORMAL Operation,逐项落 file_trash_items 证据行;必带 Idempotency-Key)
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [TrashBatchSubmitRequest] trashBatchSubmitRequest (required):
  Future<TrashPurgeView?> trashBatchSubmit(String idempotencyKey, TrashBatchSubmitRequest trashBatchSubmitRequest, { Future<void>? abortTrigger, }) async {
    final response = await trashBatchSubmitWithHttpInfo(idempotencyKey, trashBatchSubmitRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TrashPurgeView',) as TrashPurgeView;

    }
    return null;
  }

  /// 到期候选(ACTIVE 且保留期届满;纯读,永不自动删)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> trashCandidatesWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/trash/candidates';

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

  /// 到期候选(ACTIVE 且保留期届满;纯读,永不自动删)
  Future<TrashCandidates200Response?> trashCandidates({ Future<void>? abortTrigger, }) async {
    final response = await trashCandidatesWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TrashCandidates200Response',) as TrashCandidates200Response;

    }
    return null;
  }

  /// 回收站账本全量列出(ACTIVE 行;按覆盖存储的授权过滤,装配侧逐主体收敛)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> trashEntriesWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/trash/entries';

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

  /// 回收站账本全量列出(ACTIVE 行;按覆盖存储的授权过滤,装配侧逐主体收敛)
  Future<TrashEntries200Response?> trashEntries({ Future<void>? abortTrigger, }) async {
    final response = await trashEntriesWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TrashEntries200Response',) as TrashEntries200Response;

    }
    return null;
  }

  /// 停用 Shared Folder 回收站(既有条目保留)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] folderUid (required):
  Future<Response> trashPolicyDisableWithHttpInfo(String folderUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/trash/policies/{folderUid}'
      .replaceAll('{folderUid}', folderUid);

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

  /// 停用 Shared Folder 回收站(既有条目保留)
  ///
  /// Parameters:
  ///
  /// * [String] folderUid (required):
  Future<TrashPolicyResponse?> trashPolicyDisable(String folderUid, { Future<void>? abortTrigger, }) async {
    final response = await trashPolicyDisableWithHttpInfo(folderUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TrashPolicyResponse',) as TrashPolicyResponse;

    }
    return null;
  }

  /// 启用 Shared Folder 回收站(锚改变需重新启用)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] folderUid (required):
  ///
  /// * [TrashPolicyRequest] trashPolicyRequest (required):
  Future<Response> trashPolicyEnableWithHttpInfo(String folderUid, TrashPolicyRequest trashPolicyRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/trash/policies/{folderUid}'
      .replaceAll('{folderUid}', folderUid);

    // ignore: prefer_final_locals
    Object? postBody = trashPolicyRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>['application/json'];


    return apiClient.invokeAPI(
      path,
      'PUT',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 启用 Shared Folder 回收站(锚改变需重新启用)
  ///
  /// Parameters:
  ///
  /// * [String] folderUid (required):
  ///
  /// * [TrashPolicyRequest] trashPolicyRequest (required):
  Future<TrashPolicyResponse?> trashPolicyEnable(String folderUid, TrashPolicyRequest trashPolicyRequest, { Future<void>? abortTrigger, }) async {
    final response = await trashPolicyEnableWithHttpInfo(folderUid, trashPolicyRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TrashPolicyResponse',) as TrashPolicyResponse;

    }
    return null;
  }

  /// 提交清空 Operation(DANGEROUS;决策集服务端冻结,无请求体;必带 Idempotency-Key)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<Response> trashPurgeWithHttpInfo(String idempotencyKey, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/trash/purge';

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

  /// 提交清空 Operation(DANGEROUS;决策集服务端冻结,无请求体;必带 Idempotency-Key)
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<TrashPurgeView?> trashPurge(String idempotencyKey, { Future<void>? abortTrigger, }) async {
    final response = await trashPurgeWithHttpInfo(idempotencyKey, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TrashPurgeView',) as TrashPurgeView;

    }
    return null;
  }

  /// 确认清空(确认 CAS 与派发同一变更;幂等,重放同答;无请求体无幂等键)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> trashPurgeConfirmWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/trash/purge/{uid}/confirm'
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

  /// 确认清空(确认 CAS 与派发同一变更;幂等,重放同答;无请求体无幂等键)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<TrashPurgeView?> trashPurgeConfirm(String uid, { Future<void>? abortTrigger, }) async {
    final response = await trashPurgeConfirmWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TrashPurgeView',) as TrashPurgeView;

    }
    return null;
  }

  /// 恢复一条 ACTIVE 条目回原位(同步;名称冲突 TARGET_OCCUPIED 409)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> trashRestoreWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/trash/{uid}/restore'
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

  /// 恢复一条 ACTIVE 条目回原位(同步;名称冲突 TARGET_OCCUPIED 409)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<TrashEntry?> trashRestore(String uid, { Future<void>? abortTrigger, }) async {
    final response = await trashRestoreWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TrashEntry',) as TrashEntry;

    }
    return null;
  }

  /// 删除一个对象进回收站(同步单次同 FS rename;无幂等键,账本 adoption 结算重放)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [TrashSubmitRequest] trashSubmitRequest (required):
  Future<Response> trashSubmitWithHttpInfo(TrashSubmitRequest trashSubmitRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/trash/submit';

    // ignore: prefer_final_locals
    Object? postBody = trashSubmitRequest;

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

  /// 删除一个对象进回收站(同步单次同 FS rename;无幂等键,账本 adoption 结算重放)
  ///
  /// Parameters:
  ///
  /// * [TrashSubmitRequest] trashSubmitRequest (required):
  Future<TrashEntry?> trashSubmit(TrashSubmitRequest trashSubmitRequest, { Future<void>? abortTrigger, }) async {
    final response = await trashSubmitWithHttpInfo(trashSubmitRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TrashEntry',) as TrashEntry;

    }
    return null;
  }
}
