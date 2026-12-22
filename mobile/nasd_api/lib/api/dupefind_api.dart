//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class DupefindApi {
  DupefindApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 当前主体 RW 授权空间列表(入口解析面;逐主体过滤在装配)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> dupefindRootsWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/dupefind/roots';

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

  /// 当前主体 RW 授权空间列表(入口解析面;逐主体过滤在装配)
  Future<DupefindRootsView?> dupefindRoots({ Future<void>? abortTrigger, }) async {
    final response = await dupefindRootsWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'DupefindRootsView',) as DupefindRootsView;

    }
    return null;
  }

  /// 分组结果页(keyset on (scan_uid,seq),seq 升序=完成序;非属主/未知=同一 NOT_FOUND)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] cursor:
  ///   上一页最后一组的 seq(十进制)
  ///
  /// * [int] limit:
  ///   页大小(缺省 100,上限 500)
  Future<Response> dupefindScanGroupsWithHttpInfo(String uid, { String? cursor, int? limit, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/dupefind/scans/{uid}/groups'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (cursor != null) {
      queryParams.addAll(_queryParams('', 'cursor', cursor));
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

  /// 分组结果页(keyset on (scan_uid,seq),seq 升序=完成序;非属主/未知=同一 NOT_FOUND)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] cursor:
  ///   上一页最后一组的 seq(十进制)
  ///
  /// * [int] limit:
  ///   页大小(缺省 100,上限 500)
  Future<DupefindGroupsPage?> dupefindScanGroups(String uid, { String? cursor, int? limit, Future<void>? abortTrigger, }) async {
    final response = await dupefindScanGroupsWithHttpInfo(uid, cursor: cursor, limit: limit, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'DupefindGroupsPage',) as DupefindGroupsPage;

    }
    return null;
  }

  /// 组成员页(keyset on (scan_uid,group_seq,seq);seq 是组内 (rootId,relPath) 稳定序)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [int] seq (required):
  ///   组 seq
  ///
  /// * [String] cursor:
  ///   上一页最后一个成员的 seq(十进制)
  ///
  /// * [int] limit:
  ///   页大小(缺省 100,上限 500)
  Future<Response> dupefindScanMembersWithHttpInfo(String uid, int seq, { String? cursor, int? limit, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/dupefind/scans/{uid}/groups/{seq}/members'
      .replaceAll('{uid}', uid)
      .replaceAll('{seq}', seq.toString());

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (cursor != null) {
      queryParams.addAll(_queryParams('', 'cursor', cursor));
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

  /// 组成员页(keyset on (scan_uid,group_seq,seq);seq 是组内 (rootId,relPath) 稳定序)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [int] seq (required):
  ///   组 seq
  ///
  /// * [String] cursor:
  ///   上一页最后一个成员的 seq(十进制)
  ///
  /// * [int] limit:
  ///   页大小(缺省 100,上限 500)
  Future<DupefindMembersPage?> dupefindScanMembers(String uid, int seq, { String? cursor, int? limit, Future<void>? abortTrigger, }) async {
    final response = await dupefindScanMembersWithHttpInfo(uid, seq, cursor: cursor, limit: limit, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'DupefindMembersPage',) as DupefindMembersPage;

    }
    return null;
  }

  /// 提交一次重复文件分级扫描(kind files.dupefind.scan,NORMAL Operation,纯读报告;必带 Idempotency-Key)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [DupefindScanRequest] dupefindScanRequest (required):
  Future<Response> dupefindScanSubmitWithHttpInfo(String idempotencyKey, DupefindScanRequest dupefindScanRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/dupefind/scans';

    // ignore: prefer_final_locals
    Object? postBody = dupefindScanRequest;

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

  /// 提交一次重复文件分级扫描(kind files.dupefind.scan,NORMAL Operation,纯读报告;必带 Idempotency-Key)
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [DupefindScanRequest] dupefindScanRequest (required):
  Future<OperationView?> dupefindScanSubmit(String idempotencyKey, DupefindScanRequest dupefindScanRequest, { Future<void>? abortTrigger, }) async {
    final response = await dupefindScanSubmitWithHttpInfo(idempotencyKey, dupefindScanRequest, abortTrigger: abortTrigger,);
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
}
