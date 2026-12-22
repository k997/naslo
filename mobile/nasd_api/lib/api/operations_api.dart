//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class OperationsApi {
  OperationsApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 请求取消(必带 Idempotency-Key;无请求体;仅属主或 Admin,非属主与未知 uid 同答 404;running 腿应答可能仍显示 running——诚实呈现)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<Response> operationsCancelWithHttpInfo(String uid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/operations/{uid}/cancel'
      .replaceAll('{uid}', uid);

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

  /// 请求取消(必带 Idempotency-Key;无请求体;仅属主或 Admin,非属主与未知 uid 同答 404;running 腿应答可能仍显示 running——诚实呈现)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  Future<OperationView?> operationsCancel(String uid, String idempotencyKey, { Future<void>? abortTrigger, }) async {
    final response = await operationsCancelWithHttpInfo(uid, idempotencyKey, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OperationView',) as OperationView;

    }
    return null;
  }

  /// 确认 DANGEROUS 操作(files.delete 批的确认门;确认 CAS 与派发同一变更落地;幂等重放同答 200;NORMAL → 422,终态 → 409;仅属主或 Admin;无请求体)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> operationsConfirmWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/operations/{uid}/confirm'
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

  /// 确认 DANGEROUS 操作(files.delete 批的确认门;确认 CAS 与派发同一变更落地;幂等重放同答 200;NORMAL → 422,终态 → 409;仅属主或 Admin;无请求体)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<OperationView?> operationsConfirm(String uid, { Future<void>? abortTrigger, }) async {
    final response = await operationsConfirmWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OperationView',) as OperationView;

    }
    return null;
  }

  /// 单查操作行(errorMessage/result 逐字,缺席省略;非属主与未知 uid 同答 404)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> operationsGetWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/operations/{uid}'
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

  /// 单查操作行(errorMessage/result 逐字,缺席省略;非属主与未知 uid 同答 404)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<OperationView?> operationsGet(String uid, { Future<void>? abortTrigger, }) async {
    final response = await operationsGetWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OperationView',) as OperationView;

    }
    return null;
  }

  /// 操作行列表(keyset on (created_at,id),新→旧;kind/state 词汇校验在域;属主过滤——普通会话仅自身提交行,Admin 全量)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] kind:
  ///
  /// * [String] state:
  ///   六态词汇 queued/running/succeeded/failed/cancelled/interrupted
  ///
  /// * [int] limit:
  ///
  /// * [String] cursor:
  ///   \"<createdAt>|<uid>\" 锚
  Future<Response> operationsListWithHttpInfo({ String? kind, String? state, int? limit, String? cursor, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/operations';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (kind != null) {
      queryParams.addAll(_queryParams('', 'kind', kind));
    }
    if (state != null) {
      queryParams.addAll(_queryParams('', 'state', state));
    }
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

  /// 操作行列表(keyset on (created_at,id),新→旧;kind/state 词汇校验在域;属主过滤——普通会话仅自身提交行,Admin 全量)
  ///
  /// Parameters:
  ///
  /// * [String] kind:
  ///
  /// * [String] state:
  ///   六态词汇 queued/running/succeeded/failed/cancelled/interrupted
  ///
  /// * [int] limit:
  ///
  /// * [String] cursor:
  ///   \"<createdAt>|<uid>\" 锚
  Future<OperationsListResponse?> operationsList({ String? kind, String? state, int? limit, String? cursor, Future<void>? abortTrigger, }) async {
    final response = await operationsListWithHttpInfo(kind: kind, state: state, limit: limit, cursor: cursor, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OperationsListResponse',) as OperationsListResponse;

    }
    return null;
  }
}
