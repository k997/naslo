//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class AuditApi {
  AuditApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 审计事件读面(admin 门;词汇校验在域)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] from:
  ///
  /// * [String] to:
  ///
  /// * [String] action:
  ///
  /// * [String] source_:
  ///
  /// * [String] result:
  ///
  /// * [String] afterAt:
  ///
  /// * [String] afterId:
  ///
  /// * [int] limit:
  Future<Response> auditEventsListWithHttpInfo({ String? from, String? to, String? action, String? source_, String? result, String? afterAt, String? afterId, int? limit, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/audit-events';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (from != null) {
      queryParams.addAll(_queryParams('', 'from', from));
    }
    if (to != null) {
      queryParams.addAll(_queryParams('', 'to', to));
    }
    if (action != null) {
      queryParams.addAll(_queryParams('', 'action', action));
    }
    if (source_ != null) {
      queryParams.addAll(_queryParams('', 'source', source_));
    }
    if (result != null) {
      queryParams.addAll(_queryParams('', 'result', result));
    }
    if (afterAt != null) {
      queryParams.addAll(_queryParams('', 'afterAt', afterAt));
    }
    if (afterId != null) {
      queryParams.addAll(_queryParams('', 'afterId', afterId));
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

  /// 审计事件读面(admin 门;词汇校验在域)
  ///
  /// Parameters:
  ///
  /// * [String] from:
  ///
  /// * [String] to:
  ///
  /// * [String] action:
  ///
  /// * [String] source_:
  ///
  /// * [String] result:
  ///
  /// * [String] afterAt:
  ///
  /// * [String] afterId:
  ///
  /// * [int] limit:
  Future<AuditEventPage?> auditEventsList({ String? from, String? to, String? action, String? source_, String? result, String? afterAt, String? afterId, int? limit, Future<void>? abortTrigger, }) async {
    final response = await auditEventsListWithHttpInfo(from: from, to: to, action: action, source_: source_, result: result, afterAt: afterAt, afterId: afterId, limit: limit, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AuditEventPage',) as AuditEventPage;

    }
    return null;
  }
}
