//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class BackupApi {
  BackupApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 确认 GC 重提交(admin;确认绑定提交人,他人 403)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] opUid (required):
  Future<Response> backupConfirmGCResubmitWithHttpInfo(String opUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/gc/resubmit/{opUid}/confirm'
      .replaceAll('{opUid}', opUid);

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

  /// 确认 GC 重提交(admin;确认绑定提交人,他人 403)
  ///
  /// Parameters:
  ///
  /// * [String] opUid (required):
  Future<BackupOperationView?> backupConfirmGCResubmit(String opUid, { Future<void>? abortTrigger, }) async {
    final response = await backupConfirmGCResubmitWithHttpInfo(opUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BackupOperationView',) as BackupOperationView;

    }
    return null;
  }

  /// 确认孤儿回收(admin;确认绑定提交人,他人 403;恰好冻结集 forget)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] opUid (required):
  Future<Response> backupConfirmOrphanReclaimWithHttpInfo(String opUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/orphans/reclaim/{opUid}/confirm'
      .replaceAll('{opUid}', opUid);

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

  /// 确认孤儿回收(admin;确认绑定提交人,他人 403;恰好冻结集 forget)
  ///
  /// Parameters:
  ///
  /// * [String] opUid (required):
  Future<BackupOperationView?> backupConfirmOrphanReclaim(String opUid, { Future<void>? abortTrigger, }) async {
    final response = await backupConfirmOrphanReclaimWithHttpInfo(opUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BackupOperationView',) as BackupOperationView;

    }
    return null;
  }

  /// 一个任务的孤儿快照读面(独立投影段——OPEN 数量/发现时间/处置状态;读门与恢复点枚举同链,未授权与未知任务同一诚实空答,不泄露存在性)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] taskUid (required):
  Future<Response> backupOrphansListWithHttpInfo(String taskUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/tasks/{taskUid}/orphans'
      .replaceAll('{taskUid}', taskUid);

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

  /// 一个任务的孤儿快照读面(独立投影段——OPEN 数量/发现时间/处置状态;读门与恢复点枚举同链,未授权与未知任务同一诚实空答,不泄露存在性)
  ///
  /// Parameters:
  ///
  /// * [String] taskUid (required):
  Future<BackupOrphansResponse?> backupOrphansList(String taskUid, { Future<void>? abortTrigger, }) async {
    final response = await backupOrphansListWithHttpInfo(taskUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BackupOrphansResponse',) as BackupOrphansResponse;

    }
    return null;
  }

  /// 一个任务的恢复点(捕获序旧→新;未知任务与零点同一诚实空答)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] taskUid (required):
  Future<Response> backupPointsListWithHttpInfo(String taskUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/tasks/{taskUid}/points'
      .replaceAll('{taskUid}', taskUid);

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

  /// 一个任务的恢复点(捕获序旧→新;未知任务与零点同一诚实空答)
  ///
  /// Parameters:
  ///
  /// * [String] taskUid (required):
  Future<BackupPointsResponse?> backupPointsList(String taskUid, { Future<void>? abortTrigger, }) async {
    final response = await backupPointsListWithHttpInfo(taskUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BackupPointsResponse',) as BackupPointsResponse;

    }
    return null;
  }

  /// 提交显式孤儿回收(admin;必带 Idempotency-Key;冻结当前未锚定孤儿集为 DANGEROUS 计划,零候选 428)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] taskUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<Response> backupReclaimOrphansWithHttpInfo(String taskUid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/tasks/{taskUid}/orphans/reclaim'
      .replaceAll('{taskUid}', taskUid);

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

  /// 提交显式孤儿回收(admin;必带 Idempotency-Key;冻结当前未锚定孤儿集为 DANGEROUS 计划,零候选 428)
  ///
  /// Parameters:
  ///
  /// * [String] taskUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<BackupOperationView?> backupReclaimOrphans(String taskUid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    final response = await backupReclaimOrphansWithHttpInfo(taskUid, idempotencyKey, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BackupOperationView',) as BackupOperationView;

    }
    return null;
  }

  /// 恢复前展示(来源/目标/覆盖/依赖;纯推导,无幂等键)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] pointUid (required):
  ///
  /// * [BackupRestorePlan] backupRestorePlan (required):
  Future<Response> backupRestorePreviewWithHttpInfo(String pointUid, BackupRestorePlan backupRestorePlan, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/points/{pointUid}/restore/preview'
      .replaceAll('{pointUid}', pointUid);

    // ignore: prefer_final_locals
    Object? postBody = backupRestorePlan;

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

  /// 恢复前展示(来源/目标/覆盖/依赖;纯推导,无幂等键)
  ///
  /// Parameters:
  ///
  /// * [String] pointUid (required):
  ///
  /// * [BackupRestorePlan] backupRestorePlan (required):
  Future<RestorePreviewView?> backupRestorePreview(String pointUid, BackupRestorePlan backupRestorePlan, { Future<void>? abortTrigger, }) async {
    final response = await backupRestorePreviewWithHttpInfo(pointUid, backupRestorePlan, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'RestorePreviewView',) as RestorePreviewView;

    }
    return null;
  }

  /// 提交恢复 Operation(NORMAL 直进,冲突 FAIL only;必带 Idempotency-Key)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] pointUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [BackupRestorePlan] backupRestorePlan (required):
  Future<Response> backupRestoreSubmitWithHttpInfo(String pointUid, String idempotencyKey, BackupRestorePlan backupRestorePlan, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/points/{pointUid}/restore'
      .replaceAll('{pointUid}', pointUid);

    // ignore: prefer_final_locals
    Object? postBody = backupRestorePlan;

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

  /// 提交恢复 Operation(NORMAL 直进,冲突 FAIL only;必带 Idempotency-Key)
  ///
  /// Parameters:
  ///
  /// * [String] pointUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [BackupRestorePlan] backupRestorePlan (required):
  Future<RestoreSubmitView?> backupRestoreSubmit(String pointUid, String idempotencyKey, BackupRestorePlan backupRestorePlan, { Future<void>? abortTrigger, }) async {
    final response = await backupRestoreSubmitWithHttpInfo(pointUid, idempotencyKey, backupRestorePlan, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'RestoreSubmitView',) as RestoreSubmitView;

    }
    return null;
  }

  /// 显式重提交一次 FAILED 的 GC(admin;必带 Idempotency-Key;冻结当前决策集,原操作非 FAILED 或 retention 关闭 428)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] taskUid (required):
  ///
  /// * [String] failedOpUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<Response> backupResubmitGCWithHttpInfo(String taskUid, String failedOpUid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/tasks/{taskUid}/gc/resubmit/{failedOpUid}'
      .replaceAll('{taskUid}', taskUid)
      .replaceAll('{failedOpUid}', failedOpUid);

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

  /// 显式重提交一次 FAILED 的 GC(admin;必带 Idempotency-Key;冻结当前决策集,原操作非 FAILED 或 retention 关闭 428)
  ///
  /// Parameters:
  ///
  /// * [String] taskUid (required):
  ///
  /// * [String] failedOpUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<BackupOperationView?> backupResubmitGC(String taskUid, String failedOpUid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    final response = await backupResubmitGCWithHttpInfo(taskUid, failedOpUid, idempotencyKey, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BackupOperationView',) as BackupOperationView;

    }
    return null;
  }

  /// 手动运行一次备份任务(admin;必带 Idempotency-Key;与定时任务同一条 Protection/Restic 运行链)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] taskUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<Response> backupRunTaskWithHttpInfo(String taskUid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/tasks/{taskUid}/run'
      .replaceAll('{taskUid}', taskUid);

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

  /// 手动运行一次备份任务(admin;必带 Idempotency-Key;与定时任务同一条 Protection/Restic 运行链)
  ///
  /// Parameters:
  ///
  /// * [String] taskUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<BackupOperationView?> backupRunTask(String taskUid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    final response = await backupRunTaskWithHttpInfo(taskUid, idempotencyKey, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BackupOperationView',) as BackupOperationView;

    }
    return null;
  }

  /// 备份任务全量(enabled+disabled,创建序;只读寻址面)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> backupTasksListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/tasks';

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

  /// 备份任务全量(enabled+disabled,创建序;只读寻址面)
  Future<BackupTasksList200Response?> backupTasksList({ Future<void>? abortTrigger, }) async {
    final response = await backupTasksListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BackupTasksList200Response',) as BackupTasksList200Response;

    }
    return null;
  }

  /// 点×level 最新已完成验证证据(级/点均不继承;无证据是 200 + evidence 省略)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] pointUid (required):
  ///
  /// * [String] level (required):
  ///   CONTENT_METADATA|RESTORE_DRILL(缺席/越界 422)
  Future<Response> backupVerifyLatestWithHttpInfo(String pointUid, String level, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/points/{pointUid}/verify/latest'
      .replaceAll('{pointUid}', pointUid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'level', level));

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

  /// 点×level 最新已完成验证证据(级/点均不继承;无证据是 200 + evidence 省略)
  ///
  /// Parameters:
  ///
  /// * [String] pointUid (required):
  ///
  /// * [String] level (required):
  ///   CONTENT_METADATA|RESTORE_DRILL(缺席/越界 422)
  Future<BackupVerifyEvidenceResponse?> backupVerifyLatest(String pointUid, String level, { Future<void>? abortTrigger, }) async {
    final response = await backupVerifyLatestWithHttpInfo(pointUid, level, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BackupVerifyEvidenceResponse',) as BackupVerifyEvidenceResponse;

    }
    return null;
  }

  /// 提交验证 Operation(level=CONTENT_METADATA|RESTORE_DRILL;必带 Idempotency-Key)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] pointUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [BackupVerifyPlan] backupVerifyPlan (required):
  Future<Response> backupVerifySubmitWithHttpInfo(String pointUid, String idempotencyKey, BackupVerifyPlan backupVerifyPlan, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/backup/points/{pointUid}/verify'
      .replaceAll('{pointUid}', pointUid);

    // ignore: prefer_final_locals
    Object? postBody = backupVerifyPlan;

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

  /// 提交验证 Operation(level=CONTENT_METADATA|RESTORE_DRILL;必带 Idempotency-Key)
  ///
  /// Parameters:
  ///
  /// * [String] pointUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [BackupVerifyPlan] backupVerifyPlan (required):
  Future<BackupOperationView?> backupVerifySubmit(String pointUid, String idempotencyKey, BackupVerifyPlan backupVerifyPlan, { Future<void>? abortTrigger, }) async {
    final response = await backupVerifySubmitWithHttpInfo(pointUid, idempotencyKey, backupVerifyPlan, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BackupOperationView',) as BackupOperationView;

    }
    return null;
  }
}
