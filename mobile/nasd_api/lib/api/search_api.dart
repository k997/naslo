//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class SearchApi {
  SearchApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 停用 folder 全文索引(目录级管理,仅 NAS Admin)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] folderUid (required):
  Future<Response> searchPolicyDisableWithHttpInfo(String folderUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/search/policies/{folderUid}'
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

  /// 停用 folder 全文索引(目录级管理,仅 NAS Admin)
  ///
  /// Parameters:
  ///
  /// * [String] folderUid (required):
  Future<SearchPolicyResponse?> searchPolicyDisable(String folderUid, { Future<void>? abortTrigger, }) async {
    final response = await searchPolicyDisableWithHttpInfo(folderUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SearchPolicyResponse',) as SearchPolicyResponse;

    }
    return null;
  }

  /// 启用 folder 全文索引(目录级管理,仅 NAS Admin;锚改变需重新启用)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] folderUid (required):
  ///
  /// * [SearchPolicyRequest] searchPolicyRequest (required):
  Future<Response> searchPolicyEnableWithHttpInfo(String folderUid, SearchPolicyRequest searchPolicyRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/search/policies/{folderUid}'
      .replaceAll('{folderUid}', folderUid);

    // ignore: prefer_final_locals
    Object? postBody = searchPolicyRequest;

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

  /// 启用 folder 全文索引(目录级管理,仅 NAS Admin;锚改变需重新启用)
  ///
  /// Parameters:
  ///
  /// * [String] folderUid (required):
  ///
  /// * [SearchPolicyRequest] searchPolicyRequest (required):
  Future<SearchPolicyResponse?> searchPolicyEnable(String folderUid, SearchPolicyRequest searchPolicyRequest, { Future<void>? abortTrigger, }) async {
    final response = await searchPolicyEnableWithHttpInfo(folderUid, searchPolicyRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SearchPolicyResponse',) as SearchPolicyResponse;

    }
    return null;
  }

  /// 全文搜索(查询侧授权判定链与 files.read 同构;deniedCount 呈现无权命中)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SearchQueryRequest] searchQueryRequest (required):
  Future<Response> searchQueryWithHttpInfo(SearchQueryRequest searchQueryRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/search/query';

    // ignore: prefer_final_locals
    Object? postBody = searchQueryRequest;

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

  /// 全文搜索(查询侧授权判定链与 files.read 同构;deniedCount 呈现无权命中)
  ///
  /// Parameters:
  ///
  /// * [SearchQueryRequest] searchQueryRequest (required):
  Future<SearchResultView?> searchQuery(SearchQueryRequest searchQueryRequest, { Future<void>? abortTrigger, }) async {
    final response = await searchQueryWithHttpInfo(searchQueryRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SearchResultView',) as SearchResultView;

    }
    return null;
  }

  /// 触发重建索引(仅 NAS Admin;folderUid 缺省 = 全部启用策略的 folder)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SearchReindexRequest] searchReindexRequest (required):
  Future<Response> searchReindexWithHttpInfo(SearchReindexRequest searchReindexRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/search/reindex';

    // ignore: prefer_final_locals
    Object? postBody = searchReindexRequest;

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

  /// 触发重建索引(仅 NAS Admin;folderUid 缺省 = 全部启用策略的 folder)
  ///
  /// Parameters:
  ///
  /// * [SearchReindexRequest] searchReindexRequest (required):
  Future<SearchReindexView?> searchReindex(SearchReindexRequest searchReindexRequest, { Future<void>? abortTrigger, }) async {
    final response = await searchReindexWithHttpInfo(searchReindexRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SearchReindexView',) as SearchReindexView;

    }
    return null;
  }
}
