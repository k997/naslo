//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class ProtectionApi {
  ProtectionApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 外部备份发现扫描(全部已接线通道现场重推导,纯读零持久化;发现行不是登记行,不进 externalrepo 账本;通道降级词 AVAILABLE/BINARY_ABSENT/NO_FILES/PARSER_UNPINNED/SCAN_FAILED/TRUNCATED 如实上屏;行内 importable/importVerdict 是 dpt.9 判定表词;发现面未接线 = 409 EXTERNAL_UNSUPPORTED + reason EXTERNAL_DISCOVERY_NOT_WIRED)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> externalDiscoveriesScanWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/external/discoveries';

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

  /// 外部备份发现扫描(全部已接线通道现场重推导,纯读零持久化;发现行不是登记行,不进 externalrepo 账本;通道降级词 AVAILABLE/BINARY_ABSENT/NO_FILES/PARSER_UNPINNED/SCAN_FAILED/TRUNCATED 如实上屏;行内 importable/importVerdict 是 dpt.9 判定表词;发现面未接线 = 409 EXTERNAL_UNSUPPORTED + reason EXTERNAL_DISCOVERY_NOT_WIRED)
  Future<ExternalDiscoveriesView?> externalDiscoveriesScan({ Future<void>? abortTrigger, }) async {
    final response = await externalDiscoveriesScanWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ExternalDiscoveriesView',) as ExternalDiscoveriesView;

    }
    return null;
  }

  /// 导入一条 IMPORTABLE 发现行为一行 Backup Task(域现场重推导+重判定;导入=手动任务零执行——绝不运行发现的脚本、绝不创建 operation,日程恒手动/保留恒关闭;不可导入行 = 409 EXTERNAL_UNSUPPORTED,details.reason=判定词逐字;发现行现场漂移 = 404)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] discoveryUid (required):
  ///
  /// * [ExternalDiscoveryImportRequest] externalDiscoveryImportRequest (required):
  Future<Response> externalDiscoveryImportWithHttpInfo(String discoveryUid, ExternalDiscoveryImportRequest externalDiscoveryImportRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/external/discoveries/{discoveryUid}/import'
      .replaceAll('{discoveryUid}', discoveryUid);

    // ignore: prefer_final_locals
    Object? postBody = externalDiscoveryImportRequest;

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

  /// 导入一条 IMPORTABLE 发现行为一行 Backup Task(域现场重推导+重判定;导入=手动任务零执行——绝不运行发现的脚本、绝不创建 operation,日程恒手动/保留恒关闭;不可导入行 = 409 EXTERNAL_UNSUPPORTED,details.reason=判定词逐字;发现行现场漂移 = 404)
  ///
  /// Parameters:
  ///
  /// * [String] discoveryUid (required):
  ///
  /// * [ExternalDiscoveryImportRequest] externalDiscoveryImportRequest (required):
  Future<BackupTaskView?> externalDiscoveryImport(String discoveryUid, ExternalDiscoveryImportRequest externalDiscoveryImportRequest, { Future<void>? abortTrigger, }) async {
    final response = await externalDiscoveryImportWithHttpInfo(discoveryUid, externalDiscoveryImportRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'BackupTaskView',) as BackupTaskView;

    }
    return null;
  }

  /// 快照内目录清单(path 缺席 = 顶层,快照内绝对寻址;skipped = 未投影节点计数)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  ///
  /// * [String] snapshotId (required):
  ///
  /// * [String] path:
  Future<Response> externalEntriesWithHttpInfo(String repoUid, String snapshotId, { String? path, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/entries'
      .replaceAll('{repoUid}', repoUid)
      .replaceAll('{snapshotId}', snapshotId);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (path != null) {
      queryParams.addAll(_queryParams('', 'path', path));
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

  /// 快照内目录清单(path 缺席 = 顶层,快照内绝对寻址;skipped = 未投影节点计数)
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  ///
  /// * [String] snapshotId (required):
  ///
  /// * [String] path:
  Future<ExternalEntriesView?> externalEntries(String repoUid, String snapshotId, { String? path, Future<void>? abortTrigger, }) async {
    final response = await externalEntriesWithHttpInfo(repoUid, snapshotId, path: path, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ExternalEntriesView',) as ExternalEntriesView;

    }
    return null;
  }

  /// 停止管理(只摘登记行,仓库本体永不触碰;重复删除第二答 404)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  Future<Response> externalRepoDeleteWithHttpInfo(String repoUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/external/repos/{repoUid}'
      .replaceAll('{repoUid}', repoUid);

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

  /// 停止管理(只摘登记行,仓库本体永不触碰;重复删除第二答 404)
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  Future<ExternalDeleteResponse?> externalRepoDelete(String repoUid, { Future<void>? abortTrigger, }) async {
    final response = await externalRepoDeleteWithHttpInfo(repoUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ExternalDeleteResponse',) as ExternalDeleteResponse;

    }
    return null;
  }

  /// 单条登记(写后必观察读面)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  Future<Response> externalRepoGetWithHttpInfo(String repoUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/external/repos/{repoUid}'
      .replaceAll('{repoUid}', repoUid);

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

  /// 单条登记(写后必观察读面)
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  Future<ExternalRepoView?> externalRepoGet(String repoUid, { Future<void>? abortTrigger, }) async {
    final response = await externalRepoGetWithHttpInfo(repoUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ExternalRepoView',) as ExternalRepoView;

    }
    return null;
  }

  /// 登记外部仓库(验证先行;必带 Idempotency-Key;密码只在请求体穿越一次,响应与日志零出现)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [ExternalRegisterRequest] externalRegisterRequest (required):
  Future<Response> externalRepoRegisterWithHttpInfo(String idempotencyKey, ExternalRegisterRequest externalRegisterRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/external/repos';

    // ignore: prefer_final_locals
    Object? postBody = externalRegisterRequest;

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

  /// 登记外部仓库(验证先行;必带 Idempotency-Key;密码只在请求体穿越一次,响应与日志零出现)
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [ExternalRegisterRequest] externalRegisterRequest (required):
  Future<ExternalRepoView?> externalRepoRegister(String idempotencyKey, ExternalRegisterRequest externalRegisterRequest, { Future<void>? abortTrigger, }) async {
    final response = await externalRepoRegisterWithHttpInfo(idempotencyKey, externalRegisterRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ExternalRepoView',) as ExternalRepoView;

    }
    return null;
  }

  /// 重验证(真引擎读回,观察事实刷新;观察动作天然幂等,无键)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  Future<Response> externalRepoVerifyWithHttpInfo(String repoUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/external/repos/{repoUid}/verify'
      .replaceAll('{repoUid}', repoUid);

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

  /// 重验证(真引擎读回,观察事实刷新;观察动作天然幂等,无键)
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  Future<ExternalRepoView?> externalRepoVerify(String repoUid, { Future<void>? abortTrigger, }) async {
    final response = await externalRepoVerifyWithHttpInfo(repoUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ExternalRepoView',) as ExternalRepoView;

    }
    return null;
  }

  /// 外部仓库登记列表(只返回公开仓库元数据)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> externalReposListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/external/repos';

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

  /// 外部仓库登记列表(只返回公开仓库元数据)
  Future<ExternalReposList200Response?> externalReposList({ Future<void>? abortTrigger, }) async {
    final response = await externalReposListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ExternalReposList200Response',) as ExternalReposList200Response;

    }
    return null;
  }

  /// 外部恢复前展示(occupied 恒为拒绝理由——本面没有覆盖确认词;无幂等键)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  ///
  /// * [String] snapshotId (required):
  ///
  /// * [ExternalRestoreRequest] externalRestoreRequest (required):
  Future<Response> externalRestorePreviewWithHttpInfo(String repoUid, String snapshotId, ExternalRestoreRequest externalRestoreRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/restore/preview'
      .replaceAll('{repoUid}', repoUid)
      .replaceAll('{snapshotId}', snapshotId);

    // ignore: prefer_final_locals
    Object? postBody = externalRestoreRequest;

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

  /// 外部恢复前展示(occupied 恒为拒绝理由——本面没有覆盖确认词;无幂等键)
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  ///
  /// * [String] snapshotId (required):
  ///
  /// * [ExternalRestoreRequest] externalRestoreRequest (required):
  Future<ExternalRestorePreviewView?> externalRestorePreview(String repoUid, String snapshotId, ExternalRestoreRequest externalRestoreRequest, { Future<void>? abortTrigger, }) async {
    final response = await externalRestorePreviewWithHttpInfo(repoUid, snapshotId, externalRestoreRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ExternalRestorePreviewView',) as ExternalRestorePreviewView;

    }
    return null;
  }

  /// 提交外部恢复 Operation(恒 NORMAL;必带 Idempotency-Key;无 confirm 端点)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  ///
  /// * [String] snapshotId (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [ExternalRestoreRequest] externalRestoreRequest (required):
  Future<Response> externalRestoreSubmitWithHttpInfo(String repoUid, String snapshotId, String idempotencyKey, ExternalRestoreRequest externalRestoreRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/external/repos/{repoUid}/snapshots/{snapshotId}/restore'
      .replaceAll('{repoUid}', repoUid)
      .replaceAll('{snapshotId}', snapshotId);

    // ignore: prefer_final_locals
    Object? postBody = externalRestoreRequest;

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

  /// 提交外部恢复 Operation(恒 NORMAL;必带 Idempotency-Key;无 confirm 端点)
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  ///
  /// * [String] snapshotId (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [ExternalRestoreRequest] externalRestoreRequest (required):
  Future<ExternalRestoreSubmitView?> externalRestoreSubmit(String repoUid, String snapshotId, String idempotencyKey, ExternalRestoreRequest externalRestoreRequest, { Future<void>? abortTrigger, }) async {
    final response = await externalRestoreSubmitWithHttpInfo(repoUid, snapshotId, idempotencyKey, externalRestoreRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ExternalRestoreSubmitView',) as ExternalRestoreSubmitView;

    }
    return null;
  }

  /// 仓库快照列表(引擎读回;空仓库诚实空集)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  Future<Response> externalSnapshotsListWithHttpInfo(String repoUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/external/repos/{repoUid}/snapshots'
      .replaceAll('{repoUid}', repoUid);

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

  /// 仓库快照列表(引擎读回;空仓库诚实空集)
  ///
  /// Parameters:
  ///
  /// * [String] repoUid (required):
  Future<ExternalSnapshotListResponse?> externalSnapshotsList(String repoUid, { Future<void>? abortTrigger, }) async {
    final response = await externalSnapshotsListWithHttpInfo(repoUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ExternalSnapshotListResponse',) as ExternalSnapshotListResponse;

    }
    return null;
  }

  /// 对象恢复前展示(backup:original 原位置目标由域派生 / explicit 显式目标隔离校验在域;snapshot:整快照覆盖,occupied 随 overwrite;无幂等键)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [ObjectRestorePlan] objectRestorePlan (required):
  Future<Response> objectRestorePreviewWithHttpInfo(ObjectRestorePlan objectRestorePlan, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/versions/restore/preview';

    // ignore: prefer_final_locals
    Object? postBody = objectRestorePlan;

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

  /// 对象恢复前展示(backup:original 原位置目标由域派生 / explicit 显式目标隔离校验在域;snapshot:整快照覆盖,occupied 随 overwrite;无幂等键)
  ///
  /// Parameters:
  ///
  /// * [ObjectRestorePlan] objectRestorePlan (required):
  Future<ObjectRestorePreviewView?> objectRestorePreview(ObjectRestorePlan objectRestorePlan, { Future<void>? abortTrigger, }) async {
    final response = await objectRestorePreviewWithHttpInfo(objectRestorePlan, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ObjectRestorePreviewView',) as ObjectRestorePreviewView;

    }
    return null;
  }

  /// 提交对象恢复(backup 两模式 NORMAL 结构性不可覆盖;snapshot overwrite=true DANGEROUS 停 queued 等既有 confirm 端点;必带 Idempotency-Key;目标位置授权门先于域)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [ObjectRestorePlan] objectRestorePlan (required):
  Future<Response> objectRestoreSubmitWithHttpInfo(String idempotencyKey, ObjectRestorePlan objectRestorePlan, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/versions/restore';

    // ignore: prefer_final_locals
    Object? postBody = objectRestorePlan;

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

  /// 提交对象恢复(backup 两模式 NORMAL 结构性不可覆盖;snapshot overwrite=true DANGEROUS 停 queued 等既有 confirm 端点;必带 Idempotency-Key;目标位置授权门先于域)
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [ObjectRestorePlan] objectRestorePlan (required):
  Future<ObjectRestoreSubmitView?> objectRestoreSubmit(String idempotencyKey, ObjectRestorePlan objectRestorePlan, { Future<void>? abortTrigger, }) async {
    final response = await objectRestoreSubmitWithHttpInfo(idempotencyKey, objectRestorePlan, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ObjectRestoreSubmitView',) as ObjectRestoreSubmitView;

    }
    return null;
  }

  /// 一个对象的版本聚合(来源词/时间/类型/字节数/可访问性逐条标注;notes 披露不可考点;truncated 披露预算截断)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] rootId (required):
  ///   files 读面同一套注册根 id
  ///
  /// * [String] rel (required):
  ///   根内相对路径(files 读面同一词汇)
  Future<Response> objectVersionsWithHttpInfo(String rootId, String rel, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/versions/object';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'rootId', rootId));
      queryParams.addAll(_queryParams('', 'rel', rel));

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

  /// 一个对象的版本聚合(来源词/时间/类型/字节数/可访问性逐条标注;notes 披露不可考点;truncated 披露预算截断)
  ///
  /// Parameters:
  ///
  /// * [String] rootId (required):
  ///   files 读面同一套注册根 id
  ///
  /// * [String] rel (required):
  ///   根内相对路径(files 读面同一词汇)
  Future<ObjectVersionsView?> objectVersions(String rootId, String rel, { Future<void>? abortTrigger, }) async {
    final response = await objectVersionsWithHttpInfo(rootId, rel, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ObjectVersionsView',) as ObjectVersionsView;

    }
    return null;
  }

  /// 数据保护四分区聚合(§8.1 Snapshot/Backup/Sync/Version History;各分区缺席如实带 typed 词,聚合面从不合成「一切正常」)。spaceUid+path 同非空 = folder 问法(Shared Folder 保护状态块:backup/sync 只携带关联任务);单边寻址 422
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid:
  ///   folder 问法的所属空间(与 path 必须同在或同缺)
  ///
  /// * [String] path:
  ///   空间视图根内的 canonical 相对路径(sharing 词汇)
  Future<Response> protectionOverviewWithHttpInfo({ String? spaceUid, String? path, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/overview';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (spaceUid != null) {
      queryParams.addAll(_queryParams('', 'spaceUid', spaceUid));
    }
    if (path != null) {
      queryParams.addAll(_queryParams('', 'path', path));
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

  /// 数据保护四分区聚合(§8.1 Snapshot/Backup/Sync/Version History;各分区缺席如实带 typed 词,聚合面从不合成「一切正常」)。spaceUid+path 同非空 = folder 问法(Shared Folder 保护状态块:backup/sync 只携带关联任务);单边寻址 422
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid:
  ///   folder 问法的所属空间(与 path 必须同在或同缺)
  ///
  /// * [String] path:
  ///   空间视图根内的 canonical 相对路径(sharing 词汇)
  Future<ProtectionOverviewView?> protectionOverview({ String? spaceUid, String? path, Future<void>? abortTrigger, }) async {
    final response = await protectionOverviewWithHttpInfo(spaceUid: spaceUid, path: path, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ProtectionOverviewView',) as ProtectionOverviewView;

    }
    return null;
  }

  /// 全空间快照能力裁决(禁用是 200 + reason 逐字,不是错误)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> snapshotCapabilitiesWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/snapshots/capabilities';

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

  /// 全空间快照能力裁决(禁用是 200 + reason 逐字,不是错误)
  Future<SnapshotCapabilities200Response?> snapshotCapabilities({ Future<void>? abortTrigger, }) async {
    final response = await snapshotCapabilitiesWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SnapshotCapabilities200Response',) as SnapshotCapabilities200Response;

    }
    return null;
  }

  /// 创建快照(同步原子动词;必带 Idempotency-Key,重放已录条目绝不二次创建)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<Response> snapshotCreateWithHttpInfo(String spaceUid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/spaces/{spaceUid}/snapshots'
      .replaceAll('{spaceUid}', spaceUid);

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

  /// 创建快照(同步原子动词;必带 Idempotency-Key,重放已录条目绝不二次创建)
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<SnapshotCreateView?> snapshotCreate(String spaceUid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    final response = await snapshotCreateWithHttpInfo(spaceUid, idempotencyKey, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SnapshotCreateView',) as SnapshotCreateView;

    }
    return null;
  }

  /// 快照内目录清单/单节点(path 缺席 = 快照根;语法校验单点在域)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  ///
  /// * [String] snapshotName (required):
  ///
  /// * [String] path:
  Future<Response> snapshotEntriesWithHttpInfo(String spaceUid, String snapshotName, { String? path, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/entries'
      .replaceAll('{spaceUid}', spaceUid)
      .replaceAll('{snapshotName}', snapshotName);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (path != null) {
      queryParams.addAll(_queryParams('', 'path', path));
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

  /// 快照内目录清单/单节点(path 缺席 = 快照根;语法校验单点在域)
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  ///
  /// * [String] snapshotName (required):
  ///
  /// * [String] path:
  Future<SnapshotEntriesResponse?> snapshotEntries(String spaceUid, String snapshotName, { String? path, Future<void>? abortTrigger, }) async {
    final response = await snapshotEntriesWithHttpInfo(spaceUid, snapshotName, path: path, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SnapshotEntriesResponse',) as SnapshotEntriesResponse;

    }
    return null;
  }

  /// 快照内文件内容(octet-stream;>8 MiB 413 + 指向复制恢复)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  ///
  /// * [String] snapshotName (required):
  ///
  /// * [String] path:
  Future<Response> snapshotFileWithHttpInfo(String spaceUid, String snapshotName, { String? path, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/file'
      .replaceAll('{spaceUid}', spaceUid)
      .replaceAll('{snapshotName}', snapshotName);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (path != null) {
      queryParams.addAll(_queryParams('', 'path', path));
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

  /// 快照内文件内容(octet-stream;>8 MiB 413 + 指向复制恢复)
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  ///
  /// * [String] snapshotName (required):
  ///
  /// * [String] path:
  Future<MultipartFile?> snapshotFile(String spaceUid, String snapshotName, { String? path, Future<void>? abortTrigger, }) async {
    final response = await snapshotFileWithHttpInfo(spaceUid, snapshotName, path: path, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MultipartFile',) as MultipartFile;

    }
    return null;
  }

  /// 一个空间的原生快照历史(引擎读回;无能力 typed 409)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  Future<Response> snapshotListWithHttpInfo(String spaceUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/spaces/{spaceUid}/snapshots'
      .replaceAll('{spaceUid}', spaceUid);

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

  /// 一个空间的原生快照历史(引擎读回;无能力 typed 409)
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  Future<SnapshotListResponse?> snapshotList(String spaceUid, { Future<void>? abortTrigger, }) async {
    final response = await snapshotListWithHttpInfo(spaceUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SnapshotListResponse',) as SnapshotListResponse;

    }
    return null;
  }

  /// 覆盖恢复确认(CAS 确认与派发同一变更;重放同答;执行前域重扫 digest 漂移 409)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] opUid (required):
  Future<Response> snapshotRestoreConfirmWithHttpInfo(String opUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/snapshots/restores/{opUid}/confirm'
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

  /// 覆盖恢复确认(CAS 确认与派发同一变更;重放同答;执行前域重扫 digest 漂移 409)
  ///
  /// Parameters:
  ///
  /// * [String] opUid (required):
  Future<SnapshotOperationView?> snapshotRestoreConfirm(String opUid, { Future<void>? abortTrigger, }) async {
    final response = await snapshotRestoreConfirmWithHttpInfo(opUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SnapshotOperationView',) as SnapshotOperationView;

    }
    return null;
  }

  /// 快照恢复前展示(occupied:普通恢复 = 冲突集,覆盖恢复 = 确认范围;无幂等键)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  ///
  /// * [String] snapshotName (required):
  ///
  /// * [SnapshotRestorePlan] snapshotRestorePlan (required):
  Future<Response> snapshotRestorePreviewWithHttpInfo(String spaceUid, String snapshotName, SnapshotRestorePlan snapshotRestorePlan, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/restore/preview'
      .replaceAll('{spaceUid}', spaceUid)
      .replaceAll('{snapshotName}', snapshotName);

    // ignore: prefer_final_locals
    Object? postBody = snapshotRestorePlan;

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

  /// 快照恢复前展示(occupied:普通恢复 = 冲突集,覆盖恢复 = 确认范围;无幂等键)
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  ///
  /// * [String] snapshotName (required):
  ///
  /// * [SnapshotRestorePlan] snapshotRestorePlan (required):
  Future<SnapshotRestorePreviewView?> snapshotRestorePreview(String spaceUid, String snapshotName, SnapshotRestorePlan snapshotRestorePlan, { Future<void>? abortTrigger, }) async {
    final response = await snapshotRestorePreviewWithHttpInfo(spaceUid, snapshotName, snapshotRestorePlan, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SnapshotRestorePreviewView',) as SnapshotRestorePreviewView;

    }
    return null;
  }

  /// 提交快照恢复(overwrite=false NORMAL 直进;true DANGEROUS 停 queued 等确认;必带 Idempotency-Key)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  ///
  /// * [String] snapshotName (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [SnapshotRestorePlan] snapshotRestorePlan (required):
  Future<Response> snapshotRestoreSubmitWithHttpInfo(String spaceUid, String snapshotName, String idempotencyKey, SnapshotRestorePlan snapshotRestorePlan, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/spaces/{spaceUid}/snapshots/{snapshotName}/restore'
      .replaceAll('{spaceUid}', spaceUid)
      .replaceAll('{snapshotName}', snapshotName);

    // ignore: prefer_final_locals
    Object? postBody = snapshotRestorePlan;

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

  /// 提交快照恢复(overwrite=false NORMAL 直进;true DANGEROUS 停 queued 等确认;必带 Idempotency-Key)
  ///
  /// Parameters:
  ///
  /// * [String] spaceUid (required):
  ///
  /// * [String] snapshotName (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [SnapshotRestorePlan] snapshotRestorePlan (required):
  Future<SnapshotRestoreSubmitView?> snapshotRestoreSubmit(String spaceUid, String snapshotName, String idempotencyKey, SnapshotRestorePlan snapshotRestorePlan, { Future<void>? abortTrigger, }) async {
    final response = await snapshotRestoreSubmitWithHttpInfo(spaceUid, snapshotName, idempotencyKey, snapshotRestorePlan, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SnapshotRestoreSubmitView',) as SnapshotRestoreSubmitView;

    }
    return null;
  }

  /// 产品级来源门(§6.3 无历史提供者时客户端据此隐藏入口;缺席 reason 逐字,200 寻常答案)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> versionSourcesWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/protection/versions/sources';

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

  /// 产品级来源门(§6.3 无历史提供者时客户端据此隐藏入口;缺席 reason 逐字,200 寻常答案)
  Future<VersionSources200Response?> versionSources({ Future<void>? abortTrigger, }) async {
    final response = await versionSourcesWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'VersionSources200Response',) as VersionSources200Response;

    }
    return null;
  }
}
