//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class AuthApi {
  AuthApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 当前主体的口令自助修改(先验当前口令;成功即该主体全部会话含本次被吊销,以新口令重新登录)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [AccountPasswordChangeRequest] accountPasswordChangeRequest (required):
  Future<Response> accountPasswordChangeWithHttpInfo(AccountPasswordChangeRequest accountPasswordChangeRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/password';

    // ignore: prefer_final_locals
    Object? postBody = accountPasswordChangeRequest;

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

  /// 当前主体的口令自助修改(先验当前口令;成功即该主体全部会话含本次被吊销,以新口令重新登录)
  ///
  /// Parameters:
  ///
  /// * [AccountPasswordChangeRequest] accountPasswordChangeRequest (required):
  Future<AccountPasswordChange200Response?> accountPasswordChange(AccountPasswordChangeRequest accountPasswordChangeRequest, { Future<void>? abortTrigger, }) async {
    final response = await accountPasswordChangeWithHttpInfo(accountPasswordChangeRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AccountPasswordChange200Response',) as AccountPasswordChange200Response;

    }
    return null;
  }

  /// 当前主体的外观偏好(语言/主题/快捷键开关;无落库记录答产品默认值)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> accountPreferencesGetWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/preferences';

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

  /// 当前主体的外观偏好(语言/主题/快捷键开关;无落库记录答产品默认值)
  Future<AccountPreferences?> accountPreferencesGet({ Future<void>? abortTrigger, }) async {
    final response = await accountPreferencesGetWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AccountPreferences',) as AccountPreferences;

    }
    return null;
  }

  /// 部分更新外观偏好(upsert;缺席字段保持现值,无记录以产品默认为基;响应为落库后完整投影)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [AccountPreferencesUpdate] accountPreferencesUpdate (required):
  Future<Response> accountPreferencesPutWithHttpInfo(AccountPreferencesUpdate accountPreferencesUpdate, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/preferences';

    // ignore: prefer_final_locals
    Object? postBody = accountPreferencesUpdate;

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

  /// 部分更新外观偏好(upsert;缺席字段保持现值,无记录以产品默认为基;响应为落库后完整投影)
  ///
  /// Parameters:
  ///
  /// * [AccountPreferencesUpdate] accountPreferencesUpdate (required):
  Future<AccountPreferences?> accountPreferencesPut(AccountPreferencesUpdate accountPreferencesUpdate, { Future<void>? abortTrigger, }) async {
    final response = await accountPreferencesPutWithHttpInfo(accountPreferencesUpdate, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AccountPreferences',) as AccountPreferences;

    }
    return null;
  }

  /// 当前口令与现行第二因素签发五分钟、单次、绑定意图的敏感操作授权
  ///
  /// 管理词表(identity.*_/smb.*_/group.*)要求管理员角色;自助凭据词表 (account.passkey.setup/remove、account.totp.enable/disable,naslo-zhop) 对普通登录会话开放,但目标必须等于会话主体自己的 uid。
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [AccountSensitiveReauthRequest] accountSensitiveReauthRequest (required):
  Future<Response> accountSensitiveReauthWithHttpInfo(AccountSensitiveReauthRequest accountSensitiveReauthRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/reauth';

    // ignore: prefer_final_locals
    Object? postBody = accountSensitiveReauthRequest;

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

  /// 当前口令与现行第二因素签发五分钟、单次、绑定意图的敏感操作授权
  ///
  /// 管理词表(identity.*_/smb.*_/group.*)要求管理员角色;自助凭据词表 (account.passkey.setup/remove、account.totp.enable/disable,naslo-zhop) 对普通登录会话开放,但目标必须等于会话主体自己的 uid。
  ///
  /// Parameters:
  ///
  /// * [AccountSensitiveReauthRequest] accountSensitiveReauthRequest (required):
  Future<AccountSensitiveReauth200Response?> accountSensitiveReauth(AccountSensitiveReauthRequest accountSensitiveReauthRequest, { Future<void>? abortTrigger, }) async {
    final response = await accountSensitiveReauthWithHttpInfo(accountSensitiveReauthRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AccountSensitiveReauth200Response',) as AccountSensitiveReauth200Response;

    }
    return null;
  }

  /// 开始独立的管理操作 Passkey 挑战
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [AccountSensitiveReauthPasskeyOptionsRequest] accountSensitiveReauthPasskeyOptionsRequest (required):
  Future<Response> accountSensitiveReauthPasskeyOptionsWithHttpInfo(AccountSensitiveReauthPasskeyOptionsRequest accountSensitiveReauthPasskeyOptionsRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/reauth/passkey/options';

    // ignore: prefer_final_locals
    Object? postBody = accountSensitiveReauthPasskeyOptionsRequest;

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

  /// 开始独立的管理操作 Passkey 挑战
  ///
  /// Parameters:
  ///
  /// * [AccountSensitiveReauthPasskeyOptionsRequest] accountSensitiveReauthPasskeyOptionsRequest (required):
  Future<AccountSensitiveReauthPasskeyOptions200Response?> accountSensitiveReauthPasskeyOptions(AccountSensitiveReauthPasskeyOptionsRequest accountSensitiveReauthPasskeyOptionsRequest, { Future<void>? abortTrigger, }) async {
    final response = await accountSensitiveReauthPasskeyOptionsWithHttpInfo(accountSensitiveReauthPasskeyOptionsRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AccountSensitiveReauthPasskeyOptions200Response',) as AccountSensitiveReauthPasskeyOptions200Response;

    }
    return null;
  }

  /// 验证管理操作 Passkey 挑战并签发同样受绑定的授权
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [AccountSensitiveReauthPasskeyVerifyRequest] accountSensitiveReauthPasskeyVerifyRequest (required):
  Future<Response> accountSensitiveReauthPasskeyVerifyWithHttpInfo(AccountSensitiveReauthPasskeyVerifyRequest accountSensitiveReauthPasskeyVerifyRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/reauth/passkey/verify';

    // ignore: prefer_final_locals
    Object? postBody = accountSensitiveReauthPasskeyVerifyRequest;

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

  /// 验证管理操作 Passkey 挑战并签发同样受绑定的授权
  ///
  /// Parameters:
  ///
  /// * [AccountSensitiveReauthPasskeyVerifyRequest] accountSensitiveReauthPasskeyVerifyRequest (required):
  Future<AccountSensitiveReauth200Response?> accountSensitiveReauthPasskeyVerify(AccountSensitiveReauthPasskeyVerifyRequest accountSensitiveReauthPasskeyVerifyRequest, { Future<void>? abortTrigger, }) async {
    final response = await accountSensitiveReauthPasskeyVerifyWithHttpInfo(accountSensitiveReauthPasskeyVerifyRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AccountSensitiveReauth200Response',) as AccountSensitiveReauth200Response;

    }
    return null;
  }

  /// 撤销本主体一条会话(前缀匹配;未知/已失效同一 404)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> accountSessionRevokeWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/sessions/{id}'
      .replaceAll('{id}', id);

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

  /// 撤销本主体一条会话(前缀匹配;未知/已失效同一 404)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<void> accountSessionRevoke(String id, { Future<void>? abortTrigger, }) async {
    final response = await accountSessionRevokeWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 当前主体的 ACTIVE 会话(oldest-first;id 是 token 哈希 12 hex 前缀)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> accountSessionsListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/sessions';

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

  /// 当前主体的 ACTIVE 会话(oldest-first;id 是 token 哈希 12 hex 前缀)
  Future<AccountSessionsList200Response?> accountSessionsList({ Future<void>? abortTrigger, }) async {
    final response = await accountSessionsListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'AccountSessionsList200Response',) as AccountSessionsList200Response;

    }
    return null;
  }

  /// 密码登录(可选 TOTP 第二因子;限流退避 503)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [LoginRequest] loginRequest (required):
  Future<Response> loginWithHttpInfo(LoginRequest loginRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/login';

    // ignore: prefer_final_locals
    Object? postBody = loginRequest;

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

  /// 密码登录(可选 TOTP 第二因子;限流退避 503)
  ///
  /// Parameters:
  ///
  /// * [LoginRequest] loginRequest (required):
  Future<LoginResponse?> login(LoginRequest loginRequest, { Future<void>? abortTrigger, }) async {
    final response = await loginWithHttpInfo(loginRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'LoginResponse',) as LoginResponse;

    }
    return null;
  }

  /// 自助登出(幂等;无会话也答 204 并清双 cookie)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> logoutWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/logout';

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

  /// 自助登出(幂等;无会话也答 204 并清双 cookie)
  Future<void> logout({ Future<void>? abortTrigger, }) async {
    final response = await logoutWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 确认 passkey 绑定(库验证 attestation;凭据落库+代次 +1 全灭会话,含本请求会话)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [PasskeyEnableRequest] passkeyEnableRequest (required):
  Future<Response> passkeyEnableWithHttpInfo(PasskeyEnableRequest passkeyEnableRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/passkey/enable';

    // ignore: prefer_final_locals
    Object? postBody = passkeyEnableRequest;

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

  /// 确认 passkey 绑定(库验证 attestation;凭据落库+代次 +1 全灭会话,含本请求会话)
  ///
  /// Parameters:
  ///
  /// * [PasskeyEnableRequest] passkeyEnableRequest (required):
  Future<PasskeyEnable200Response?> passkeyEnable(PasskeyEnableRequest passkeyEnableRequest, { Future<void>? abortTrigger, }) async {
    final response = await passkeyEnableWithHttpInfo(passkeyEnableRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PasskeyEnable200Response',) as PasskeyEnable200Response;

    }
    return null;
  }

  /// 在册 passkey 设备列表(只读投影)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> passkeyListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/passkeys';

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

  /// 在册 passkey 设备列表(只读投影)
  Future<PasskeyList200Response?> passkeyList({ Future<void>? abortTrigger, }) async {
    final response = await passkeyListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PasskeyList200Response',) as PasskeyList200Response;

    }
    return null;
  }

  /// 开始 passkey 断言(discoverable 登录,无用户名;返回 assertion options)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> passkeyLoginOptionsWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/login/passkey/options';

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

  /// 开始 passkey 断言(discoverable 登录,无用户名;返回 assertion options)
  Future<Object?> passkeyLoginOptions({ Future<void>? abortTrigger, }) async {
    final response = await passkeyLoginOptionsWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'Object',) as Object;

    }
    return null;
  }

  /// 验证断言并签发会话(失败公开答案与口令错误逐字同形;成功双 Set-Cookie 照密码登录)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [PasskeyLoginVerifyRequest] passkeyLoginVerifyRequest (required):
  Future<Response> passkeyLoginVerifyWithHttpInfo(PasskeyLoginVerifyRequest passkeyLoginVerifyRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/login/passkey/verify';

    // ignore: prefer_final_locals
    Object? postBody = passkeyLoginVerifyRequest;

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

  /// 验证断言并签发会话(失败公开答案与口令错误逐字同形;成功双 Set-Cookie 照密码登录)
  ///
  /// Parameters:
  ///
  /// * [PasskeyLoginVerifyRequest] passkeyLoginVerifyRequest (required):
  Future<void> passkeyLoginVerify(PasskeyLoginVerifyRequest passkeyLoginVerifyRequest, { Future<void>? abortTrigger, }) async {
    final response = await passkeyLoginVerifyWithHttpInfo(passkeyLoginVerifyRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 移除在册 passkey(设备丢失恢复面:不需要丢失设备在场或证明,但需新鲜凭据证明;代次 +1 全灭会话;naslo-zhop:需 account.passkey.remove 一次性重新认证票,目标=会话主体 uid、意图 {\"id\":...})
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [PasskeyRemoveRequest] passkeyRemoveRequest (required):
  Future<Response> passkeyRemoveWithHttpInfo(String xNasloReauth, PasskeyRemoveRequest passkeyRemoveRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/passkey/remove';

    // ignore: prefer_final_locals
    Object? postBody = passkeyRemoveRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'X-Naslo-Reauth'] = parameterToString(xNasloReauth);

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

  /// 移除在册 passkey(设备丢失恢复面:不需要丢失设备在场或证明,但需新鲜凭据证明;代次 +1 全灭会话;naslo-zhop:需 account.passkey.remove 一次性重新认证票,目标=会话主体 uid、意图 {\"id\":...})
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [PasskeyRemoveRequest] passkeyRemoveRequest (required):
  Future<PasskeyRemove200Response?> passkeyRemove(String xNasloReauth, PasskeyRemoveRequest passkeyRemoveRequest, { Future<void>? abortTrigger, }) async {
    final response = await passkeyRemoveWithHttpInfo(xNasloReauth, passkeyRemoveRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PasskeyRemove200Response',) as PasskeyRemove200Response;

    }
    return null;
  }

  /// 开始 passkey 绑定(返回浏览器的 publicKey creation options,库 wire 逐字透传;naslo-zhop:需 account.passkey.setup 一次性重新认证票,目标=会话主体 uid、意图 {}——绑定的新鲜凭据证明经仪式认领传递到 enable)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  Future<Response> passkeySetupWithHttpInfo(String xNasloReauth, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/passkey/setup';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'X-Naslo-Reauth'] = parameterToString(xNasloReauth);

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

  /// 开始 passkey 绑定(返回浏览器的 publicKey creation options,库 wire 逐字透传;naslo-zhop:需 account.passkey.setup 一次性重新认证票,目标=会话主体 uid、意图 {}——绑定的新鲜凭据证明经仪式认领传递到 enable)
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  Future<Object?> passkeySetup(String xNasloReauth, { Future<void>? abortTrigger, }) async {
    final response = await passkeySetupWithHttpInfo(xNasloReauth, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'Object',) as Object;

    }
    return null;
  }

  /// 解除 TOTP(同样代次 +1 全灭会话;naslo-zhop:需 account.totp.disable 一次性重新认证票,目标=会话主体 uid、意图 {})
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [TotpCodeRequest] totpCodeRequest (required):
  Future<Response> totpDisableWithHttpInfo(String xNasloReauth, TotpCodeRequest totpCodeRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/totp/disable';

    // ignore: prefer_final_locals
    Object? postBody = totpCodeRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'X-Naslo-Reauth'] = parameterToString(xNasloReauth);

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

  /// 解除 TOTP(同样代次 +1 全灭会话;naslo-zhop:需 account.totp.disable 一次性重新认证票,目标=会话主体 uid、意图 {})
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [TotpCodeRequest] totpCodeRequest (required):
  Future<TotpEnableResponse?> totpDisable(String xNasloReauth, TotpCodeRequest totpCodeRequest, { Future<void>? abortTrigger, }) async {
    final response = await totpDisableWithHttpInfo(xNasloReauth, totpCodeRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TotpEnableResponse',) as TotpEnableResponse;

    }
    return null;
  }

  /// 确认 TOTP 绑定(PENDING→ACTIVE;凭据代次 +1,全部会话含本请求会话被吊销;naslo-zhop:需 account.totp.enable 一次性重新认证票,目标=会话主体 uid、意图 {})
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [TotpCodeRequest] totpCodeRequest (required):
  Future<Response> totpEnableWithHttpInfo(String xNasloReauth, TotpCodeRequest totpCodeRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/totp/enable';

    // ignore: prefer_final_locals
    Object? postBody = totpCodeRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'X-Naslo-Reauth'] = parameterToString(xNasloReauth);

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

  /// 确认 TOTP 绑定(PENDING→ACTIVE;凭据代次 +1,全部会话含本请求会话被吊销;naslo-zhop:需 account.totp.enable 一次性重新认证票,目标=会话主体 uid、意图 {})
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [TotpCodeRequest] totpCodeRequest (required):
  Future<TotpEnableResponse?> totpEnable(String xNasloReauth, TotpCodeRequest totpCodeRequest, { Future<void>? abortTrigger, }) async {
    final response = await totpEnableWithHttpInfo(xNasloReauth, totpCodeRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TotpEnableResponse',) as TotpEnableResponse;

    }
    return null;
  }

  /// 开始 TOTP 绑定(返回 base32 密钥与 otpauth:// URI;重复调用以最后 PENDING 为准)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> totpSetupWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/totp/setup';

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

  /// 开始 TOTP 绑定(返回 base32 密钥与 otpauth:// URI;重复调用以最后 PENDING 为准)
  Future<TotpSetupResponse?> totpSetup({ Future<void>? abortTrigger, }) async {
    final response = await totpSetupWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TotpSetupResponse',) as TotpSetupResponse;

    }
    return null;
  }

  /// 读当前主体 TOTP 绑定状态(active 只投影 ACTIVE 因子;PENDING 种子不是在册登录法,naslo-zhop——客户端拿 active=false 开始新绑定是安全的)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> totpStatusWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/account/totp/status';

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

  /// 读当前主体 TOTP 绑定状态(active 只投影 ACTIVE 因子;PENDING 种子不是在册登录法,naslo-zhop——客户端拿 active=false 开始新绑定是安全的)
  Future<TotpStatusResponse?> totpStatus({ Future<void>? abortTrigger, }) async {
    final response = await totpStatusWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'TotpStatusResponse',) as TotpStatusResponse;

    }
    return null;
  }
}
