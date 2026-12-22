//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class OfficeApi {
  OfficeApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// ONLYOFFICE DS 保存回调(status 2/6 = 从回调 url 预算内拉取 DS 缓存文件做条件覆盖写,expect=会话版本;冲突/权限/消失 typed 拒绝一律应答 error:1,DS 编辑器如实显示保存失败,绝不静默覆盖;status 1/3/4 纯知会应答 error:0)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] ot (required):
  ///   会话签发的 ofc1 令牌(绑定 root/path/版本/主体)
  ///
  /// * [Object] body (required):
  Future<Response> officeCallbackWithHttpInfo(String ot, Object body, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/office/callback';

    // ignore: prefer_final_locals
    Object? postBody = body;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'ot', ot));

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

  /// ONLYOFFICE DS 保存回调(status 2/6 = 从回调 url 预算内拉取 DS 缓存文件做条件覆盖写,expect=会话版本;冲突/权限/消失 typed 拒绝一律应答 error:1,DS 编辑器如实显示保存失败,绝不静默覆盖;status 1/3/4 纯知会应答 error:0)
  ///
  /// Parameters:
  ///
  /// * [String] ot (required):
  ///   会话签发的 ofc1 令牌(绑定 root/path/版本/主体)
  ///
  /// * [Object] body (required):
  Future<OfficeCallback200Response?> officeCallback(String ot, Object body, { Future<void>? abortTrigger, }) async {
    final response = await officeCallbackWithHttpInfo(ot, body, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OfficeCallback200Response',) as OfficeCallback200Response;

    }
    return null;
  }

  /// DS 按会话签发的 document.url 拉取文件字节(ot 令牌 = 版本绑定观察;逐请求按令牌主体重走 files.read;流式逐块版本复检,中途改写即截断;nosniff+inline)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] ot (required):
  ///   会话签发的 ofc1 令牌
  Future<Response> officeDocWithHttpInfo(String ot, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/office/doc';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'ot', ot));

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

  /// DS 按会话签发的 document.url 拉取文件字节(ot 令牌 = 版本绑定观察;逐请求按令牌主体重走 files.read;流式逐块版本复检,中途改写即截断;nosniff+inline)
  ///
  /// Parameters:
  ///
  /// * [String] ot (required):
  ///   会话签发的 ofc1 令牌
  Future<MultipartFile?> officeDoc(String ot, { Future<void>? abortTrigger, }) async {
    final response = await officeDocWithHttpInfo(ot, abortTrigger: abortTrigger,);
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

  /// 创建 ONLYOFFICE 编辑会话(逐请求 files.read+files.write 判定;打开句柄钉版本四元组签发 ot 令牌;应答携带 DS api.js 地址、编辑配置对象与配置 JWT,前端逐字透传给 DocEditor)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [OfficeSessionRequest] officeSessionRequest (required):
  Future<Response> officeSessionWithHttpInfo(OfficeSessionRequest officeSessionRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/office/session';

    // ignore: prefer_final_locals
    Object? postBody = officeSessionRequest;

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

  /// 创建 ONLYOFFICE 编辑会话(逐请求 files.read+files.write 判定;打开句柄钉版本四元组签发 ot 令牌;应答携带 DS api.js 地址、编辑配置对象与配置 JWT,前端逐字透传给 DocEditor)
  ///
  /// Parameters:
  ///
  /// * [OfficeSessionRequest] officeSessionRequest (required):
  Future<OfficeSessionResponse?> officeSession(OfficeSessionRequest officeSessionRequest, { Future<void>? abortTrigger, }) async {
    final response = await officeSessionWithHttpInfo(officeSessionRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OfficeSessionResponse',) as OfficeSessionResponse;

    }
    return null;
  }
}
