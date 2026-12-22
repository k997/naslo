//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class IdentityApi {
  IdentityApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 导入宿主用户为外部身份主体(显式动词;写前重观察,名字缺席 404、系统账户 422、重复导入 409;导入不建凭据——不能密码登录)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [HostUserImportRequest] hostUserImportRequest (required):
  Future<Response> hostUserImportWithHttpInfo(String xNasloReauth, HostUserImportRequest hostUserImportRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/host-users/import';

    // ignore: prefer_final_locals
    Object? postBody = hostUserImportRequest;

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

  /// 导入宿主用户为外部身份主体(显式动词;写前重观察,名字缺席 404、系统账户 422、重复导入 409;导入不建凭据——不能密码登录)
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [HostUserImportRequest] hostUserImportRequest (required):
  Future<ImportedPrincipalView?> hostUserImport(String xNasloReauth, HostUserImportRequest hostUserImportRequest, { Future<void>? abortTrigger, }) async {
    final response = await hostUserImportWithHttpInfo(xNasloReauth, hostUserImportRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'ImportedPrincipalView',) as ImportedPrincipalView;

    }
    return null;
  }

  /// 导入建议(普通用户候选 + 已导入标注;系统账户永不出现——它们不可导入)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> hostUsersImportSuggestionsWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/host-users/import-suggestions';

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

  /// 导入建议(普通用户候选 + 已导入标注;系统账户永不出现——它们不可导入)
  Future<HostUsersImportSuggestions200Response?> hostUsersImportSuggestions({ Future<void>? abortTrigger, }) async {
    final response = await hostUsersImportSuggestionsWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'HostUsersImportSuggestions200Response',) as HostUsersImportSuggestions200Response;

    }
    return null;
  }

  /// 观察宿主 OS 账户(passwd(5) 只读权威事实;系统账户默认不出现,includeSystem=true 是高级观察的显式选择)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [bool] includeSystem:
  ///   系统账户(uid≤999)默认不出现在普通列表;true 才包含
  Future<Response> hostUsersObserveWithHttpInfo({ bool? includeSystem, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/host-users';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (includeSystem != null) {
      queryParams.addAll(_queryParams('', 'includeSystem', includeSystem));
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

  /// 观察宿主 OS 账户(passwd(5) 只读权威事实;系统账户默认不出现,includeSystem=true 是高级观察的显式选择)
  ///
  /// Parameters:
  ///
  /// * [bool] includeSystem:
  ///   系统账户(uid≤999)默认不出现在普通列表;true 才包含
  Future<HostUsersObserve200Response?> hostUsersObserve({ bool? includeSystem, Future<void>? abortTrigger, }) async {
    final response = await hostUsersObserveWithHttpInfo(includeSystem: includeSystem, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'HostUsersObserve200Response',) as HostUsersObserve200Response;

    }
    return null;
  }

  /// 创建 USER 或 PROTOCOL 主体(LOCAL;USER 角色可选,PROTOCOL 另经 SMB 凭据动词供给)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityAccountCreateRequest] identityAccountCreateRequest (required):
  Future<Response> identityAccountCreateWithHttpInfo(String xNasloReauth, IdentityAccountCreateRequest identityAccountCreateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/accounts';

    // ignore: prefer_final_locals
    Object? postBody = identityAccountCreateRequest;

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

  /// 创建 USER 或 PROTOCOL 主体(LOCAL;USER 角色可选,PROTOCOL 另经 SMB 凭据动词供给)
  ///
  /// Parameters:
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityAccountCreateRequest] identityAccountCreateRequest (required):
  Future<CreatedPrincipalView?> identityAccountCreate(String xNasloReauth, IdentityAccountCreateRequest identityAccountCreateRequest, { Future<void>? abortTrigger, }) async {
    final response = await identityAccountCreateWithHttpInfo(xNasloReauth, identityAccountCreateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'CreatedPrincipalView',) as CreatedPrincipalView;

    }
    return null;
  }

  /// 显式供给或重置 PROTOCOL SMB 凭据;Naslo 不持久化明文或 NT hash
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityAccountSMBCredentialSupplyRequest] identityAccountSMBCredentialSupplyRequest (required):
  Future<Response> identityAccountSMBCredentialSupplyWithHttpInfo(String uid, String xNasloReauth, IdentityAccountSMBCredentialSupplyRequest identityAccountSMBCredentialSupplyRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/accounts/{uid}/smb/credential'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = identityAccountSMBCredentialSupplyRequest;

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

  /// 显式供给或重置 PROTOCOL SMB 凭据;Naslo 不持久化明文或 NT hash
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityAccountSMBCredentialSupplyRequest] identityAccountSMBCredentialSupplyRequest (required):
  Future<SMBAccountEffectView?> identityAccountSMBCredentialSupply(String uid, String xNasloReauth, IdentityAccountSMBCredentialSupplyRequest identityAccountSMBCredentialSupplyRequest, { Future<void>? abortTrigger, }) async {
    final response = await identityAccountSMBCredentialSupplyWithHttpInfo(uid, xNasloReauth, identityAccountSMBCredentialSupplyRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SMBAccountEffectView',) as SMBAccountEffectView;

    }
    return null;
  }

  /// 撤回 PROTOCOL SMB 凭据,保留 Unix 身份数字绑定
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  Future<Response> identityAccountSMBCredentialWithdrawWithHttpInfo(String uid, String xNasloReauth, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/accounts/{uid}/smb/withdrawal'
      .replaceAll('{uid}', uid);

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

  /// 撤回 PROTOCOL SMB 凭据,保留 Unix 身份数字绑定
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  Future<SMBAccountEffectView?> identityAccountSMBCredentialWithdraw(String uid, String xNasloReauth, { Future<void>? abortTrigger, }) async {
    final response = await identityAccountSMBCredentialWithdrawWithHttpInfo(uid, xNasloReauth, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SMBAccountEffectView',) as SMBAccountEffectView;

    }
    return null;
  }

  /// 统一账户列表(USER 与 PROTOCOL;includeApp=true 才含 App Identity)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [bool] includeApp:
  ///   高级视图的显式选择;true 才含 APP 型主体(只读呈现)
  Future<Response> identityAccountsListWithHttpInfo({ bool? includeApp, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/accounts';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (includeApp != null) {
      queryParams.addAll(_queryParams('', 'includeApp', includeApp));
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

  /// 统一账户列表(USER 与 PROTOCOL;includeApp=true 才含 App Identity)
  ///
  /// Parameters:
  ///
  /// * [bool] includeApp:
  ///   高级视图的显式选择;true 才含 APP 型主体(只读呈现)
  Future<IdentityAccountsList200Response?> identityAccountsList({ bool? includeApp, Future<void>? abortTrigger, }) async {
    final response = await identityAccountsListWithHttpInfo(includeApp: includeApp, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'IdentityAccountsList200Response',) as IdentityAccountsList200Response;

    }
    return null;
  }

  /// 创建 NAS-managed 组(LOCAL/GROUP;组没有产品角色)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [IdentityGroupCreateRequest] identityGroupCreateRequest (required):
  Future<Response> identityGroupCreateWithHttpInfo(IdentityGroupCreateRequest identityGroupCreateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/groups';

    // ignore: prefer_final_locals
    Object? postBody = identityGroupCreateRequest;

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

  /// 创建 NAS-managed 组(LOCAL/GROUP;组没有产品角色)
  ///
  /// Parameters:
  ///
  /// * [IdentityGroupCreateRequest] identityGroupCreateRequest (required):
  Future<GroupView?> identityGroupCreate(IdentityGroupCreateRequest identityGroupCreateRequest, { Future<void>? abortTrigger, }) async {
    final response = await identityGroupCreateWithHttpInfo(identityGroupCreateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'GroupView',) as GroupView;

    }
    return null;
  }

  /// 加成员(组不嵌套;重复添加 409;每主体直接组上限 128)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityGroupMemberAddRequest] identityGroupMemberAddRequest (required):
  Future<Response> identityGroupMemberAddWithHttpInfo(String uid, String xNasloReauth, IdentityGroupMemberAddRequest identityGroupMemberAddRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/groups/{uid}/members'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = identityGroupMemberAddRequest;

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

  /// 加成员(组不嵌套;重复添加 409;每主体直接组上限 128)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityGroupMemberAddRequest] identityGroupMemberAddRequest (required):
  Future<void> identityGroupMemberAdd(String uid, String xNasloReauth, IdentityGroupMemberAddRequest identityGroupMemberAddRequest, { Future<void>? abortTrigger, }) async {
    final response = await identityGroupMemberAddWithHttpInfo(uid, xNasloReauth, identityGroupMemberAddRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 移除成员(不存在的成员对 404——0 行不是成功)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] memberUid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  Future<Response> identityGroupMemberRemoveWithHttpInfo(String uid, String memberUid, String xNasloReauth, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/groups/{uid}/members/{memberUid}'
      .replaceAll('{uid}', uid)
      .replaceAll('{memberUid}', memberUid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'X-Naslo-Reauth'] = parameterToString(xNasloReauth);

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

  /// 移除成员(不存在的成员对 404——0 行不是成功)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] memberUid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  Future<void> identityGroupMemberRemove(String uid, String memberUid, String xNasloReauth, { Future<void>? abortTrigger, }) async {
    final response = await identityGroupMemberRemoveWithHttpInfo(uid, memberUid, xNasloReauth, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 组成员列表(成员都是 USER 型主体)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> identityGroupMembersListWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/groups/{uid}/members'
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

  /// 组成员列表(成员都是 USER 型主体)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<IdentityGroupMembersList200Response?> identityGroupMembersList(String uid, { Future<void>? abortTrigger, }) async {
    final response = await identityGroupMembersListWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'IdentityGroupMembersList200Response',) as IdentityGroupMembersList200Response;

    }
    return null;
  }

  /// 组列表(GROUP 型主体,确定性序)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> identityGroupsListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/groups';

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

  /// 组列表(GROUP 型主体,确定性序)
  Future<IdentityGroupsList200Response?> identityGroupsList({ Future<void>? abortTrigger, }) async {
    final response = await identityGroupsListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'IdentityGroupsList200Response',) as IdentityGroupsList200Response;

    }
    return null;
  }

  /// 清空纯 IP 登录限流键(仅 NAS Admin;一次性步升 identity.login_limit.clear;反代共享键的管理恢复路径,(name,peer) 键不受影响;返回删除条数)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> identityLoginLimitClearWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/login-limit/clear';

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

  /// 清空纯 IP 登录限流键(仅 NAS Admin;一次性步升 identity.login_limit.clear;反代共享键的管理恢复路径,(name,peer) 键不受影响;返回删除条数)
  Future<IdentityLoginLimitClear200Response?> identityLoginLimitClear({ Future<void>? abortTrigger, }) async {
    final response = await identityLoginLimitClearWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'IdentityLoginLimitClear200Response',) as IdentityLoginLimitClear200Response;

    }
    return null;
  }

  /// 建立/重置用户本地口令(Argon2id 派生在写事务外;首次 credential.set,重置 credential.reset;改密吊销旧会话)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityUserCredentialEstablishRequest] identityUserCredentialEstablishRequest (required):
  Future<Response> identityUserCredentialEstablishWithHttpInfo(String uid, String xNasloReauth, IdentityUserCredentialEstablishRequest identityUserCredentialEstablishRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/accounts/{uid}/credential'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = identityUserCredentialEstablishRequest;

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

  /// 建立/重置用户本地口令(Argon2id 派生在写事务外;首次 credential.set,重置 credential.reset;改密吊销旧会话)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityUserCredentialEstablishRequest] identityUserCredentialEstablishRequest (required):
  Future<CredentialView?> identityUserCredentialEstablish(String uid, String xNasloReauth, IdentityUserCredentialEstablishRequest identityUserCredentialEstablishRequest, { Future<void>? abortTrigger, }) async {
    final response = await identityUserCredentialEstablishWithHttpInfo(uid, xNasloReauth, identityUserCredentialEstablishRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'CredentialView',) as CredentialView;

    }
    return null;
  }

  /// 删除用户(§C13 采纳 B:携带显式决议——TRANSFER 迁移给指定用户 / RETAIN 显式保留 / CONFIRM 确认清除;LINUX_LOCAL 恒拒,走 invalidation)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityUserDeleteRequest] identityUserDeleteRequest (required):
  Future<Response> identityUserDeleteWithHttpInfo(String uid, String xNasloReauth, IdentityUserDeleteRequest identityUserDeleteRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/accounts/{uid}/deletion'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = identityUserDeleteRequest;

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

  /// 删除用户(§C13 采纳 B:携带显式决议——TRANSFER 迁移给指定用户 / RETAIN 显式保留 / CONFIRM 确认清除;LINUX_LOCAL 恒拒,走 invalidation)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityUserDeleteRequest] identityUserDeleteRequest (required):
  Future<void> identityUserDelete(String uid, String xNasloReauth, IdentityUserDeleteRequest identityUserDeleteRequest, { Future<void>? abortTrigger, }) async {
    final response = await identityUserDeleteWithHttpInfo(uid, xNasloReauth, identityUserDeleteRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 删除预检(§6.1/§C13:数据归属「表.列: 证据」清单 + 是否需要转移/保留/确认决议;零写入)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> identityUserDeletionPrecheckWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/accounts/{uid}/deletion'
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

  /// 删除预检(§6.1/§C13:数据归属「表.列: 证据」清单 + 是否需要转移/保留/确认决议;零写入)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<UserDeletionHoldingsView?> identityUserDeletionPrecheck(String uid, { Future<void>? abortTrigger, }) async {
    final response = await identityUserDeletionPrecheckWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'UserDeletionHoldingsView',) as UserDeletionHoldingsView;

    }
    return null;
  }

  /// 外部身份标失效(§C14,LINUX_LOCAL 专属:写前重观察宿主账户,不在场才置 TOMBSTONED;引用一行不清除,不重建账号)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  Future<Response> identityUserInvalidateWithHttpInfo(String uid, String xNasloReauth, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/accounts/{uid}/invalidation'
      .replaceAll('{uid}', uid);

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

  /// 外部身份标失效(§C14,LINUX_LOCAL 专属:写前重观察宿主账户,不在场才置 TOMBSTONED;引用一行不清除,不重建账号)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  Future<CreatedPrincipalView?> identityUserInvalidate(String uid, String xNasloReauth, { Future<void>? abortTrigger, }) async {
    final response = await identityUserInvalidateWithHttpInfo(uid, xNasloReauth, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'CreatedPrincipalView',) as CreatedPrincipalView;

    }
    return null;
  }

  /// 授予/变更用户产品角色(ADMIN/USER;仅 USER 型主体——组与应用身份没有产品角色)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityUserRoleSetRequest] identityUserRoleSetRequest (required):
  Future<Response> identityUserRoleSetWithHttpInfo(String uid, String xNasloReauth, IdentityUserRoleSetRequest identityUserRoleSetRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/accounts/{uid}/role'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = identityUserRoleSetRequest;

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

  /// 授予/变更用户产品角色(ADMIN/USER;仅 USER 型主体——组与应用身份没有产品角色)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityUserRoleSetRequest] identityUserRoleSetRequest (required):
  Future<void> identityUserRoleSet(String uid, String xNasloReauth, IdentityUserRoleSetRequest identityUserRoleSetRequest, { Future<void>? abortTrigger, }) async {
    final response = await identityUserRoleSetWithHttpInfo(uid, xNasloReauth, identityUserRoleSetRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 停用/启用账户(ACTIVE|DISABLED;USER 保持本地会话语义,PROTOCOL 按 SMB 状态机执行并返回分阶段效果)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityUserStateSetRequest] identityUserStateSetRequest (required):
  Future<Response> identityUserStateSetWithHttpInfo(String uid, String xNasloReauth, IdentityUserStateSetRequest identityUserStateSetRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/identity/accounts/{uid}/state'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = identityUserStateSetRequest;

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

  /// 停用/启用账户(ACTIVE|DISABLED;USER 保持本地会话语义,PROTOCOL 按 SMB 状态机执行并返回分阶段效果)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] xNasloReauth (required):
  ///   一次性重新认证票据;绑定当前会话、操作者、操作、目标与完整请求意图;结果不明时保持占用并要求先观察
  ///
  /// * [IdentityUserStateSetRequest] identityUserStateSetRequest (required):
  Future<SMBAccountEffectView?> identityUserStateSet(String uid, String xNasloReauth, IdentityUserStateSetRequest identityUserStateSetRequest, { Future<void>? abortTrigger, }) async {
    final response = await identityUserStateSetWithHttpInfo(uid, xNasloReauth, identityUserStateSetRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SMBAccountEffectView',) as SMBAccountEffectView;

    }
    return null;
  }
}
