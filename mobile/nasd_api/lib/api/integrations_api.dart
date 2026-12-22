//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class IntegrationsApi {
  IntegrationsApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 连接用户已运行的外部 Immich 实例(同 jellyfin 腿;wire 的 username 承载 email——Immich 按 email+password 认证,上游词汇差异在装配投影层翻译)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [IntegrationsImmichConnectRequest] integrationsImmichConnectRequest (required):
  Future<Response> integrationsImmichConnectWithHttpInfo(IntegrationsImmichConnectRequest integrationsImmichConnectRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/integrations/immich/connect';

    // ignore: prefer_final_locals
    Object? postBody = integrationsImmichConnectRequest;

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

  /// 连接用户已运行的外部 Immich 实例(同 jellyfin 腿;wire 的 username 承载 email——Immich 按 email+password 认证,上游词汇差异在装配投影层翻译)
  ///
  /// Parameters:
  ///
  /// * [IntegrationsImmichConnectRequest] integrationsImmichConnectRequest (required):
  Future<IntegrationsJellyfinConnect201Response?> integrationsImmichConnect(IntegrationsImmichConnectRequest integrationsImmichConnectRequest, { Future<void>? abortTrigger, }) async {
    final response = await integrationsImmichConnectWithHttpInfo(integrationsImmichConnectRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'IntegrationsJellyfinConnect201Response',) as IntegrationsJellyfinConnect201Response;

    }
    return null;
  }

  /// 连接用户已运行的外部 Jellyfin 实例(naslo-l52m,§4.1 路径 a:不要求 Docker/Manager/重建数据;验证实例身份/版本/契约后用调用方管理员凭据换长期管理 key,零初始化写入——已初始化或外部导入实例不得执行初始化写入)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [IntegrationsJellyfinConnectRequest] integrationsJellyfinConnectRequest (required):
  Future<Response> integrationsJellyfinConnectWithHttpInfo(IntegrationsJellyfinConnectRequest integrationsJellyfinConnectRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/integrations/jellyfin/connect';

    // ignore: prefer_final_locals
    Object? postBody = integrationsJellyfinConnectRequest;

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

  /// 连接用户已运行的外部 Jellyfin 实例(naslo-l52m,§4.1 路径 a:不要求 Docker/Manager/重建数据;验证实例身份/版本/契约后用调用方管理员凭据换长期管理 key,零初始化写入——已初始化或外部导入实例不得执行初始化写入)
  ///
  /// Parameters:
  ///
  /// * [IntegrationsJellyfinConnectRequest] integrationsJellyfinConnectRequest (required):
  Future<IntegrationsJellyfinConnect201Response?> integrationsJellyfinConnect(IntegrationsJellyfinConnectRequest integrationsJellyfinConnectRequest, { Future<void>? abortTrigger, }) async {
    final response = await integrationsJellyfinConnectWithHttpInfo(integrationsJellyfinConnectRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'IntegrationsJellyfinConnect201Response',) as IntegrationsJellyfinConnect201Response;

    }
    return null;
  }

  /// 连接独立部署的 ONLYOFFICE Document Server(admin 门;一次探测同时证明可达性、共享密钥一致性与版本契约;密钥只进密封面,不出现在任何应答/日志)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [IntegrationsOnlyOfficeConnectRequest] integrationsOnlyOfficeConnectRequest (required):
  Future<Response> integrationsOnlyOfficeConnectWithHttpInfo(IntegrationsOnlyOfficeConnectRequest integrationsOnlyOfficeConnectRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/integrations/onlyoffice/connect';

    // ignore: prefer_final_locals
    Object? postBody = integrationsOnlyOfficeConnectRequest;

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

  /// 连接独立部署的 ONLYOFFICE Document Server(admin 门;一次探测同时证明可达性、共享密钥一致性与版本契约;密钥只进密封面,不出现在任何应答/日志)
  ///
  /// Parameters:
  ///
  /// * [IntegrationsOnlyOfficeConnectRequest] integrationsOnlyOfficeConnectRequest (required):
  Future<IntegrationsOnlyOfficeConnect201Response?> integrationsOnlyOfficeConnect(IntegrationsOnlyOfficeConnectRequest integrationsOnlyOfficeConnectRequest, { Future<void>? abortTrigger, }) async {
    final response = await integrationsOnlyOfficeConnectWithHttpInfo(integrationsOnlyOfficeConnectRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'IntegrationsOnlyOfficeConnect201Response',) as IntegrationsOnlyOfficeConnect201Response;

    }
    return null;
  }

  /// 摘除 DS 登记(撤销=删行;DS 本体不动;缺席 typed NOT_FOUND)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> integrationsOnlyOfficeDisconnectWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/integrations/onlyoffice/disconnect';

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

  /// 摘除 DS 登记(撤销=删行;DS 本体不动;缺席 typed NOT_FOUND)
  Future<IntegrationsOnlyOfficeDisconnect200Response?> integrationsOnlyOfficeDisconnect({ Future<void>? abortTrigger, }) async {
    final response = await integrationsOnlyOfficeDisconnectWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'IntegrationsOnlyOfficeDisconnect200Response',) as IntegrationsOnlyOfficeDisconnect200Response;

    }
    return null;
  }

  /// DS 连接状态(设置面连接态;未连接 = connected:false,不是错误)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> integrationsOnlyOfficeStatusWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/integrations/onlyoffice/status';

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

  /// DS 连接状态(设置面连接态;未连接 = connected:false,不是错误)
  Future<IntegrationsOnlyOfficeStatus200Response?> integrationsOnlyOfficeStatus({ Future<void>? abortTrigger, }) async {
    final response = await integrationsOnlyOfficeStatusWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'IntegrationsOnlyOfficeStatus200Response',) as IntegrationsOnlyOfficeStatus200Response;

    }
    return null;
  }
}
