//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class SetupApi {
  SetupApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 一次性 token 建立管理员并签发会话(每安装一次)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SetupBootstrapRequest] setupBootstrapRequest (required):
  Future<Response> setupBootstrapWithHttpInfo(SetupBootstrapRequest setupBootstrapRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/setup/bootstrap';

    // ignore: prefer_final_locals
    Object? postBody = setupBootstrapRequest;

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

  /// 一次性 token 建立管理员并签发会话(每安装一次)
  ///
  /// Parameters:
  ///
  /// * [SetupBootstrapRequest] setupBootstrapRequest (required):
  Future<SetupBootstrapResponse?> setupBootstrap(SetupBootstrapRequest setupBootstrapRequest, { Future<void>? abortTrigger, }) async {
    final response = await setupBootstrapWithHttpInfo(setupBootstrapRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SetupBootstrapResponse',) as SetupBootstrapResponse;

    }
    return null;
  }

  /// 完成向导(SKIPPED 步骤落 DEFAULT;请求体是 `{}` 文档,空 body 422)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SetupCompleteRequest] setupCompleteRequest (required):
  Future<Response> setupCompleteWithHttpInfo(SetupCompleteRequest setupCompleteRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/setup/complete';

    // ignore: prefer_final_locals
    Object? postBody = setupCompleteRequest;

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

  /// 完成向导(SKIPPED 步骤落 DEFAULT;请求体是 `{}` 文档,空 body 422)
  ///
  /// Parameters:
  ///
  /// * [SetupCompleteRequest] setupCompleteRequest (required):
  Future<SetupComplete200Response?> setupComplete(SetupCompleteRequest setupCompleteRequest, { Future<void>? abortTrigger, }) async {
    final response = await setupCompleteWithHttpInfo(setupCompleteRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SetupComplete200Response',) as SetupComplete200Response;

    }
    return null;
  }

  /// 读向导状态(要求 bootstrap 后的向导会话)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> setupGetWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/setup';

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

  /// 读向导状态(要求 bootstrap 后的向导会话)
  Future<SetupState?> setupGet({ Future<void>? abortTrigger, }) async {
    final response = await setupGetWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SetupState',) as SetupState;

    }
    return null;
  }

  /// 记录 NAS 名称(或 skip)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SetupNasRequest] setupNasRequest (required):
  Future<Response> setupNasWithHttpInfo(SetupNasRequest setupNasRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/setup/nas';

    // ignore: prefer_final_locals
    Object? postBody = setupNasRequest;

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

  /// 记录 NAS 名称(或 skip)
  ///
  /// Parameters:
  ///
  /// * [SetupNasRequest] setupNasRequest (required):
  Future<SetupState?> setupNas(SetupNasRequest setupNasRequest, { Future<void>? abortTrigger, }) async {
    final response = await setupNasWithHttpInfo(setupNasRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SetupState',) as SetupState;

    }
    return null;
  }

  /// 记录网络确认(mode=dhcp|static,或 skip);仅 manager 部署(naslo-w7pju)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SetupNetworkRequest] setupNetworkRequest (required):
  Future<Response> setupNetworkWithHttpInfo(SetupNetworkRequest setupNetworkRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/setup/network';

    // ignore: prefer_final_locals
    Object? postBody = setupNetworkRequest;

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

  /// 记录网络确认(mode=dhcp|static,或 skip);仅 manager 部署(naslo-w7pju)
  ///
  /// Parameters:
  ///
  /// * [SetupNetworkRequest] setupNetworkRequest (required):
  Future<SetupState?> setupNetwork(SetupNetworkRequest setupNetworkRequest, { Future<void>? abortTrigger, }) async {
    final response = await setupNetworkWithHttpInfo(setupNetworkRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SetupState',) as SetupState;

    }
    return null;
  }

  /// 未认证初始化探测——只答 initialized 布尔(向导优先路由,naslo-fwob)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> setupPublicStateWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/setup/public-state';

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

  /// 未认证初始化探测——只答 initialized 布尔(向导优先路由,naslo-fwob)
  Future<SetupPublicState?> setupPublicState({ Future<void>? abortTrigger, }) async {
    final response = await setupPublicStateWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SetupPublicState',) as SetupPublicState;

    }
    return null;
  }

  /// 选择存储设备(须在当前硬件观察中存在,或 skip)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SetupStorageChooseRequest] setupStorageChooseRequest (required):
  Future<Response> setupStorageChooseWithHttpInfo(SetupStorageChooseRequest setupStorageChooseRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/setup/storage';

    // ignore: prefer_final_locals
    Object? postBody = setupStorageChooseRequest;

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

  /// 选择存储设备(须在当前硬件观察中存在,或 skip)
  ///
  /// Parameters:
  ///
  /// * [SetupStorageChooseRequest] setupStorageChooseRequest (required):
  Future<SetupState?> setupStorageChoose(SetupStorageChooseRequest setupStorageChooseRequest, { Future<void>? abortTrigger, }) async {
    final response = await setupStorageChooseWithHttpInfo(setupStorageChooseRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SetupState',) as SetupState;

    }
    return null;
  }

  /// 存储发现(未接线 501,步骤可跳过)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> setupStorageListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/setup/storage';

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

  /// 存储发现(未接线 501,步骤可跳过)
  Future<SetupStorageList200Response?> setupStorageList({ Future<void>? abortTrigger, }) async {
    final response = await setupStorageListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SetupStorageList200Response',) as SetupStorageList200Response;

    }
    return null;
  }

  /// 记录快速创建 Storage Space 步骤(台账核实 spaceUid,或 skip)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SetupStorageSpaceRequest] setupStorageSpaceRequest (required):
  Future<Response> setupStorageSpaceWithHttpInfo(SetupStorageSpaceRequest setupStorageSpaceRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/setup/storage-space';

    // ignore: prefer_final_locals
    Object? postBody = setupStorageSpaceRequest;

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

  /// 记录快速创建 Storage Space 步骤(台账核实 spaceUid,或 skip)
  ///
  /// Parameters:
  ///
  /// * [SetupStorageSpaceRequest] setupStorageSpaceRequest (required):
  Future<SetupState?> setupStorageSpace(SetupStorageSpaceRequest setupStorageSpaceRequest, { Future<void>? abortTrigger, }) async {
    final response = await setupStorageSpaceWithHttpInfo(setupStorageSpaceRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SetupState',) as SetupState;

    }
    return null;
  }

  /// 记录时区(IANA 标识,或 skip);仅 manager 部署(naslo-w7pju)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SetupTimezoneRequest] setupTimezoneRequest (required):
  Future<Response> setupTimezoneWithHttpInfo(SetupTimezoneRequest setupTimezoneRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/setup/timezone';

    // ignore: prefer_final_locals
    Object? postBody = setupTimezoneRequest;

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

  /// 记录时区(IANA 标识,或 skip);仅 manager 部署(naslo-w7pju)
  ///
  /// Parameters:
  ///
  /// * [SetupTimezoneRequest] setupTimezoneRequest (required):
  Future<SetupState?> setupTimezone(SetupTimezoneRequest setupTimezoneRequest, { Future<void>? abortTrigger, }) async {
    final response = await setupTimezoneWithHttpInfo(setupTimezoneRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SetupState',) as SetupState;

    }
    return null;
  }
}
