//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class StorageApi {
  StorageApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 解除登记(fail-closed:残留授权/活跃引用 409 DEPENDENCY_BLOCKED;不删数据、不删磁盘目录)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> rootsDeregisterWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots/{uid}'
      .replaceAll('{uid}', uid);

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

  /// 解除登记(fail-closed:残留授权/活跃引用 409 DEPENDENCY_BLOCKED;不删数据、不删磁盘目录)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<void> rootsDeregister(String uid, { Future<void>? abortTrigger, }) async {
    final response = await rootsDeregisterWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 在目录资源下登记一个目录(uid/name/path 必填;产品位三元组随行,缺省 false)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [RootsFolderCreateRequest] rootsFolderCreateRequest (required):
  Future<Response> rootsFolderCreateWithHttpInfo(String uid, RootsFolderCreateRequest rootsFolderCreateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots/{uid}/folders'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = rootsFolderCreateRequest;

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

  /// 在目录资源下登记一个目录(uid/name/path 必填;产品位三元组随行,缺省 false)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [RootsFolderCreateRequest] rootsFolderCreateRequest (required):
  Future<FolderView?> rootsFolderCreate(String uid, RootsFolderCreateRequest rootsFolderCreateRequest, { Future<void>? abortTrigger, }) async {
    final response = await rootsFolderCreateWithHttpInfo(uid, rootsFolderCreateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FolderView',) as FolderView;

    }
    return null;
  }

  /// 删除登记目录(If-Match 实体版本必填;缺 header 答 428 PRECONDITION_REQUIRED)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] folderUID (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  Future<Response> rootsFolderDeleteWithHttpInfo(String uid, String folderUID, String ifMatch, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots/{uid}/folders/{folderUID}'
      .replaceAll('{uid}', uid)
      .replaceAll('{folderUID}', folderUID);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'If-Match'] = parameterToString(ifMatch);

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

  /// 删除登记目录(If-Match 实体版本必填;缺 header 答 428 PRECONDITION_REQUIRED)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] folderUID (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  Future<void> rootsFolderDelete(String uid, String folderUID, String ifMatch, { Future<void>? abortTrigger, }) async {
    final response = await rootsFolderDeleteWithHttpInfo(uid, folderUID, ifMatch, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 设(或覆盖)某主体对该登记目录的 RW/RO 覆盖(upsert;重复 POST 是覆盖)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] folderUID (required):
  ///
  /// * [RootsFolderGrantRequest] rootsFolderGrantRequest (required):
  Future<Response> rootsFolderGrantWithHttpInfo(String uid, String folderUID, RootsFolderGrantRequest rootsFolderGrantRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots/{uid}/folders/{folderUID}/grants'
      .replaceAll('{uid}', uid)
      .replaceAll('{folderUID}', folderUID);

    // ignore: prefer_final_locals
    Object? postBody = rootsFolderGrantRequest;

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

  /// 设(或覆盖)某主体对该登记目录的 RW/RO 覆盖(upsert;重复 POST 是覆盖)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] folderUID (required):
  ///
  /// * [RootsFolderGrantRequest] rootsFolderGrantRequest (required):
  Future<FolderGrantView?> rootsFolderGrant(String uid, String folderUID, RootsFolderGrantRequest rootsFolderGrantRequest, { Future<void>? abortTrigger, }) async {
    final response = await rootsFolderGrantWithHttpInfo(uid, folderUID, rootsFolderGrantRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FolderGrantView',) as FolderGrantView;

    }
    return null;
  }

  /// 登记目录的文件夹级授权覆盖行列表(主体字典序)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] folderUID (required):
  Future<Response> rootsFolderGrantsListWithHttpInfo(String uid, String folderUID, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots/{uid}/folders/{folderUID}/grants'
      .replaceAll('{uid}', uid)
      .replaceAll('{folderUID}', folderUID);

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

  /// 登记目录的文件夹级授权覆盖行列表(主体字典序)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] folderUID (required):
  Future<RootsFolderGrantsList200Response?> rootsFolderGrantsList(String uid, String folderUID, { Future<void>? abortTrigger, }) async {
    final response = await rootsFolderGrantsListWithHttpInfo(uid, folderUID, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'RootsFolderGrantsList200Response',) as RootsFolderGrantsList200Response;

    }
    return null;
  }

  /// 撤回某主体对该登记目录的授权覆盖(回到空间授权底座)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] folderUID (required):
  ///
  /// * [String] subject (required):
  Future<Response> rootsFolderRevokeWithHttpInfo(String uid, String folderUID, String subject, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots/{uid}/folders/{folderUID}/grants/{subject}'
      .replaceAll('{uid}', uid)
      .replaceAll('{folderUID}', folderUID)
      .replaceAll('{subject}', subject);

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

  /// 撤回某主体对该登记目录的授权覆盖(回到空间授权底座)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] folderUID (required):
  ///
  /// * [String] subject (required):
  Future<void> rootsFolderRevoke(String uid, String folderUID, String subject, { Future<void>? abortTrigger, }) async {
    final response = await rootsFolderRevokeWithHttpInfo(uid, folderUID, subject, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 全量更新登记目录的产品元数据(If-Match 实体版本必填;改名/改路径/改产品位三元组)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] folderUID (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  ///
  /// * [RootsFolderUpdateRequest] rootsFolderUpdateRequest (required):
  Future<Response> rootsFolderUpdateWithHttpInfo(String uid, String folderUID, String ifMatch, RootsFolderUpdateRequest rootsFolderUpdateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots/{uid}/folders/{folderUID}'
      .replaceAll('{uid}', uid)
      .replaceAll('{folderUID}', folderUID);

    // ignore: prefer_final_locals
    Object? postBody = rootsFolderUpdateRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'If-Match'] = parameterToString(ifMatch);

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

  /// 全量更新登记目录的产品元数据(If-Match 实体版本必填;改名/改路径/改产品位三元组)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] folderUID (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  ///
  /// * [RootsFolderUpdateRequest] rootsFolderUpdateRequest (required):
  Future<FolderView?> rootsFolderUpdate(String uid, String folderUID, String ifMatch, RootsFolderUpdateRequest rootsFolderUpdateRequest, { Future<void>? abortTrigger, }) async {
    final response = await rootsFolderUpdateWithHttpInfo(uid, folderUID, ifMatch, rootsFolderUpdateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FolderView',) as FolderView;

    }
    return null;
  }

  /// 目录资源下的登记目录列表
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> rootsFoldersListWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots/{uid}/folders'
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

  /// 目录资源下的登记目录列表
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<RootsFoldersList200Response?> rootsFoldersList(String uid, { Future<void>? abortTrigger, }) async {
    final response = await rootsFoldersListWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'RootsFoldersList200Response',) as RootsFoldersList200Response;

    }
    return null;
  }

  /// 授予某主体对该目录资源的 RW
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [RootsGrantRequest] rootsGrantRequest (required):
  Future<Response> rootsGrantWithHttpInfo(String uid, RootsGrantRequest rootsGrantRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots/{uid}/grants'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = rootsGrantRequest;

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

  /// 授予某主体对该目录资源的 RW
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [RootsGrantRequest] rootsGrantRequest (required):
  Future<RootGrantView?> rootsGrant(String uid, RootsGrantRequest rootsGrantRequest, { Future<void>? abortTrigger, }) async {
    final response = await rootsGrantWithHttpInfo(uid, rootsGrantRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'RootGrantView',) as RootGrantView;

    }
    return null;
  }

  /// 目录资源授权行列表 + 继承来源标注
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> rootsGrantsListWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots/{uid}/grants'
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

  /// 目录资源授权行列表 + 继承来源标注
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<RootsGrantsList200Response?> rootsGrantsList(String uid, { Future<void>? abortTrigger, }) async {
    final response = await rootsGrantsListWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'RootsGrantsList200Response',) as RootsGrantsList200Response;

    }
    return null;
  }

  /// 已登记目录资源列表(admin 门;确定性序)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> rootsListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots';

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

  /// 已登记目录资源列表(admin 门;确定性序)
  Future<RootsList200Response?> rootsList({ Future<void>? abortTrigger, }) async {
    final response = await rootsListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'RootsList200Response',) as RootsList200Response;

    }
    return null;
  }

  /// 登记一个已存在的宿主目录(写前观察目录真实存在且是目录;同路径/同目录身份重复登记 409)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [RootsRegisterRequest] rootsRegisterRequest (required):
  Future<Response> rootsRegisterWithHttpInfo(RootsRegisterRequest rootsRegisterRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots';

    // ignore: prefer_final_locals
    Object? postBody = rootsRegisterRequest;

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

  /// 登记一个已存在的宿主目录(写前观察目录真实存在且是目录;同路径/同目录身份重复登记 409)
  ///
  /// Parameters:
  ///
  /// * [RootsRegisterRequest] rootsRegisterRequest (required):
  Future<RootView?> rootsRegister(RootsRegisterRequest rootsRegisterRequest, { Future<void>? abortTrigger, }) async {
    final response = await rootsRegisterWithHttpInfo(rootsRegisterRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'RootView',) as RootView;

    }
    return null;
  }

  /// 撤回某主体对该目录资源的 RW
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] subject (required):
  Future<Response> rootsRevokeWithHttpInfo(String uid, String subject, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/roots/{uid}/grants/{subject}'
      .replaceAll('{uid}', uid)
      .replaceAll('{subject}', subject);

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

  /// 撤回某主体对该目录资源的 RW
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] subject (required):
  Future<void> rootsRevoke(String uid, String subject, { Future<void>? abortTrigger, }) async {
    final response = await rootsRevokeWithHttpInfo(uid, subject, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 确认空间基线(仅 NAS Admin;If-Match 携 entityVersion;成功只回 UID,当前事实由客户端重读)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  Future<Response> storageBaselineConfirmWithHttpInfo(String uid, String ifMatch, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/baseline'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'If-Match'] = parameterToString(ifMatch);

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

  /// 确认空间基线(仅 NAS Admin;If-Match 携 entityVersion;成功只回 UID,当前事实由客户端重读)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  Future<CatalogSourceRemove200Response?> storageBaselineConfirm(String uid, String ifMatch, { Future<void>? abortTrigger, }) async {
    final response = await storageBaselineConfirmWithHttpInfo(uid, ifMatch, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'CatalogSourceRemove200Response',) as CatalogSourceRemove200Response;

    }
    return null;
  }

  /// 单盘空间创建(同步;拒绝即零写;四拒腿逐字透传)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [StorageCreateDiskRequest] storageCreateDiskRequest (required):
  Future<Response> storageCreateDiskWithHttpInfo(StorageCreateDiskRequest storageCreateDiskRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/create-disk';

    // ignore: prefer_final_locals
    Object? postBody = storageCreateDiskRequest;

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

  /// 单盘空间创建(同步;拒绝即零写;四拒腿逐字透传)
  ///
  /// Parameters:
  ///
  /// * [StorageCreateDiskRequest] storageCreateDiskRequest (required):
  Future<StorageSpaceOutcomeView?> storageCreateDisk(StorageCreateDiskRequest storageCreateDiskRequest, { Future<void>? abortTrigger, }) async {
    final response = await storageCreateDiskWithHttpInfo(storageCreateDiskRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageSpaceOutcomeView',) as StorageSpaceOutcomeView;

    }
    return null;
  }

  /// 冗余空间创建(naslo-hsw;同步;逐成员四拒腿闸/mergerfs 分支观察腿→聚合效应恰好一次→收据核算→效应后重观察,拒绝即零写;mergerfs 聚合腿携带 branches 走既有目录分支,naslo-bene)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [StorageCreateRedundantSpaceRequest] storageCreateRedundantSpaceRequest (required):
  Future<Response> storageCreateRedundantSpaceWithHttpInfo(StorageCreateRedundantSpaceRequest storageCreateRedundantSpaceRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/create-redundant';

    // ignore: prefer_final_locals
    Object? postBody = storageCreateRedundantSpaceRequest;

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

  /// 冗余空间创建(naslo-hsw;同步;逐成员四拒腿闸/mergerfs 分支观察腿→聚合效应恰好一次→收据核算→效应后重观察,拒绝即零写;mergerfs 聚合腿携带 branches 走既有目录分支,naslo-bene)
  ///
  /// Parameters:
  ///
  /// * [StorageCreateRedundantSpaceRequest] storageCreateRedundantSpaceRequest (required):
  Future<StorageRedundantSpaceOutcomeView?> storageCreateRedundantSpace(StorageCreateRedundantSpaceRequest storageCreateRedundantSpaceRequest, { Future<void>? abortTrigger, }) async {
    final response = await storageCreateRedundantSpaceWithHttpInfo(storageCreateRedundantSpaceRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageRedundantSpaceOutcomeView',) as StorageRedundantSpaceOutcomeView;

    }
    return null;
  }

  /// 销毁执行(链序=卸载腿→擦除→写后必观察→台账;confirm=false 拒 428 零效应,预览后世界变过拒 409;卸载 busy 如实拒绝,绝不强制卸载)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [StorageDestroyRequest] storageDestroyRequest (required):
  Future<Response> storageDestroyWithHttpInfo(String uid, StorageDestroyRequest storageDestroyRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/destroy'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = storageDestroyRequest;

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

  /// 销毁执行(链序=卸载腿→擦除→写后必观察→台账;confirm=false 拒 428 零效应,预览后世界变过拒 409;卸载 busy 如实拒绝,绝不强制卸载)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [StorageDestroyRequest] storageDestroyRequest (required):
  Future<StorageDestroyOutcomeView?> storageDestroy(String uid, StorageDestroyRequest storageDestroyRequest, { Future<void>? abortTrigger, }) async {
    final response = await storageDestroyWithHttpInfo(uid, storageDestroyRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageDestroyOutcomeView',) as StorageDestroyOutcomeView;

    }
    return null;
  }

  /// 销毁预览(零写入;预检事实+决策锚——确认对话的事实基座,destroy 必须原样携带 anchor)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> storageDestroyPlanWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/destroy-plan'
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

  /// 销毁预览(零写入;预检事实+决策锚——确认对话的事实基座,destroy 必须原样携带 anchor)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<StorageDestroyPlanView?> storageDestroyPlan(String uid, { Future<void>? abortTrigger, }) async {
    final response = await storageDestroyPlanWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageDestroyPlanView',) as StorageDestroyPlanView;

    }
    return null;
  }

  /// 销毁预检(只核对不销毁;确认后的物理擦除效应经 helper disk.wipe 动作族,拒绝逐字 typed)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> storageDestroyPrecheckWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/destroy-precheck'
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

  /// 销毁预检(只核对不销毁;确认后的物理擦除效应经 helper disk.wipe 动作族,拒绝逐字 typed)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<StorageDestroyPrecheckView?> storageDestroyPrecheck(String uid, { Future<void>? abortTrigger, }) async {
    final response = await storageDestroyPrecheckWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageDestroyPrecheckView',) as StorageDestroyPrecheckView;

    }
    return null;
  }

  /// 单盘投影(major:minor 寻址)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] device (required):
  Future<Response> storageDiskGetWithHttpInfo(String device, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/disks/{device}'
      .replaceAll('{device}', device);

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

  /// 单盘投影(major:minor 寻址)
  ///
  /// Parameters:
  ///
  /// * [String] device (required):
  Future<StorageDiskView?> storageDiskGet(String device, { Future<void>? abortTrigger, }) async {
    final response = await storageDiskGetWithHttpInfo(device, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageDiskView',) as StorageDiskView;

    }
    return null;
  }

  /// 磁盘初始化(GPT/MBR 分区表+分区文件系统;admin 门+Confirm 428 确认门+四拒腿逐字透传,拒绝即零效应)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [StorageDiskInitRequest] storageDiskInitRequest (required):
  Future<Response> storageDiskInitWithHttpInfo(StorageDiskInitRequest storageDiskInitRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/disks/init';

    // ignore: prefer_final_locals
    Object? postBody = storageDiskInitRequest;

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

  /// 磁盘初始化(GPT/MBR 分区表+分区文件系统;admin 门+Confirm 428 确认门+四拒腿逐字透传,拒绝即零效应)
  ///
  /// Parameters:
  ///
  /// * [StorageDiskInitRequest] storageDiskInitRequest (required):
  Future<StorageDiskInitOutcomeView?> storageDiskInit(StorageDiskInitRequest storageDiskInitRequest, { Future<void>? abortTrigger, }) async {
    final response = await storageDiskInitWithHttpInfo(storageDiskInitRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageDiskInitOutcomeView',) as StorageDiskInitOutcomeView;

    }
    return null;
  }

  /// 本 boot 世代设备扫描(scan 该世代无扫描时如实 null)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> storageDisksListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/disks';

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

  /// 本 boot 世代设备扫描(scan 该世代无扫描时如实 null)
  Future<StorageDisksResponse?> storageDisksList({ Future<void>? abortTrigger, }) async {
    final response = await storageDisksListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageDisksResponse',) as StorageDisksResponse;

    }
    return null;
  }

  /// 移除一条直接授权行(回到「未授权」;admin-only)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] subject (required):
  Future<Response> storageGrantDeleteWithHttpInfo(String uid, String subject, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/grants/{subject}'
      .replaceAll('{uid}', uid)
      .replaceAll('{subject}', subject);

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

  /// 移除一条直接授权行(回到「未授权」;admin-only)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] subject (required):
  Future<StorageGrantDelete200Response?> storageGrantDelete(String uid, String subject, { Future<void>? abortTrigger, }) async {
    final response = await storageGrantDeleteWithHttpInfo(uid, subject, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageGrantDelete200Response',) as StorageGrantDelete200Response;

    }
    return null;
  }

  /// 设(或覆盖)一条直接授权行(upsert;完整 RW 一级,无请求体;admin-only)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] subject (required):
  ///   策略主体串(裸主体 UID 或 \"group:<组UID>\")
  Future<Response> storageGrantSetWithHttpInfo(String uid, String subject, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/grants/{subject}'
      .replaceAll('{uid}', uid)
      .replaceAll('{subject}', subject);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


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

  /// 设(或覆盖)一条直接授权行(upsert;完整 RW 一级,无请求体;admin-only)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] subject (required):
  ///   策略主体串(裸主体 UID 或 \"group:<组UID>\")
  Future<StorageGrantView?> storageGrantSet(String uid, String subject, { Future<void>? abortTrigger, }) async {
    final response = await storageGrantSetWithHttpInfo(uid, subject, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageGrantView',) as StorageGrantView;

    }
    return null;
  }

  /// 空间授权视图(直接授权行 + 继承来源标注;admin-only)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> storageGrantsListWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/grants'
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

  /// 空间授权视图(直接授权行 + 继承来源标注;admin-only)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<StorageGrantsView?> storageGrantsList(String uid, { Future<void>? abortTrigger, }) async {
    final response = await storageGrantsListWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageGrantsView',) as StorageGrantsView;

    }
    return null;
  }

  /// 显式迁移(同步;UNCERTAIN 以 200 + 行投影 outcome 字段如实返回)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [StorageMigrateRequest] storageMigrateRequest (required):
  Future<Response> storageMigrateWithHttpInfo(String uid, StorageMigrateRequest storageMigrateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/migrate'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = storageMigrateRequest;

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

  /// 显式迁移(同步;UNCERTAIN 以 200 + 行投影 outcome 字段如实返回)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [StorageMigrateRequest] storageMigrateRequest (required):
  Future<StorageMigrationView?> storageMigrate(String uid, StorageMigrateRequest storageMigrateRequest, { Future<void>? abortTrigger, }) async {
    final response = await storageMigrateWithHttpInfo(uid, storageMigrateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageMigrationView',) as StorageMigrationView;

    }
    return null;
  }

  /// 迁移恢复判定(UNCERTAIN/COMMIT_UNCERTAIN 按观察结算;终态/RUNNING 拒绝)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] migrationUid (required):
  Future<Response> storageMigrationAdjudicateWithHttpInfo(String migrationUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/migrations/{migrationUid}/adjudicate'
      .replaceAll('{migrationUid}', migrationUid);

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

  /// 迁移恢复判定(UNCERTAIN/COMMIT_UNCERTAIN 按观察结算;终态/RUNNING 拒绝)
  ///
  /// Parameters:
  ///
  /// * [String] migrationUid (required):
  Future<StorageMigrationView?> storageMigrationAdjudicate(String migrationUid, { Future<void>? abortTrigger, }) async {
    final response = await storageMigrationAdjudicateWithHttpInfo(migrationUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageMigrationView',) as StorageMigrationView;

    }
    return null;
  }

  /// 读一次迁移尝试的台账行
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] migrationUid (required):
  Future<Response> storageMigrationGetWithHttpInfo(String migrationUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/migrations/{migrationUid}'
      .replaceAll('{migrationUid}', migrationUid);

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

  /// 读一次迁移尝试的台账行
  ///
  /// Parameters:
  ///
  /// * [String] migrationUid (required):
  Future<StorageMigrationView?> storageMigrationGet(String migrationUid, { Future<void>? abortTrigger, }) async {
    final response = await storageMigrationGetWithHttpInfo(migrationUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageMigrationView',) as StorageMigrationView;

    }
    return null;
  }

  /// 空间的迁移尝试史(老到新)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> storageMigrationsListWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/migrations'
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

  /// 空间的迁移尝试史(老到新)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<List<StorageMigrationView>?> storageMigrationsList(String uid, { Future<void>? abortTrigger, }) async {
    final response = await storageMigrationsListWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      final responseBody = await _decodeBodyBytes(response);
      return (await apiClient.deserializeAsync(responseBody, 'List<StorageMigrationView>') as List)
        .cast<StorageMigrationView>()
        .toList(growable: false);

    }
    return null;
  }

  /// 目标方案展示(纯读;goal 词汇 SINGLE_DISK/CAPACITY_FIRST/SINGLE_DISK_PROTECTION/DUAL_DISK_PROTECTION/EXISTING_DIRECTORY)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [StoragePlanRequest] storagePlanRequest (required):
  Future<Response> storagePlanWithHttpInfo(StoragePlanRequest storagePlanRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/plan';

    // ignore: prefer_final_locals
    Object? postBody = storagePlanRequest;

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

  /// 目标方案展示(纯读;goal 词汇 SINGLE_DISK/CAPACITY_FIRST/SINGLE_DISK_PROTECTION/DUAL_DISK_PROTECTION/EXISTING_DIRECTORY)
  ///
  /// Parameters:
  ///
  /// * [StoragePlanRequest] storagePlanRequest (required):
  Future<StoragePlanView?> storagePlan(StoragePlanRequest storagePlanRequest, { Future<void>? abortTrigger, }) async {
    final response = await storagePlanWithHttpInfo(storagePlanRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StoragePlanView',) as StoragePlanView;

    }
    return null;
  }

  /// CAS 移除限额(expectedVersion 必填查询参数)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] layer (required):
  ///
  /// * [String] scopeUid (required):
  ///
  /// * [String] subjectUid (required):
  ///
  /// * [int] expectedVersion (required):
  Future<Response> storageQuotaDeleteWithHttpInfo(String layer, String scopeUid, String subjectUid, int expectedVersion, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/quotas/{layer}/{scopeUid}/{subjectUid}'
      .replaceAll('{layer}', layer)
      .replaceAll('{scopeUid}', scopeUid)
      .replaceAll('{subjectUid}', subjectUid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'expectedVersion', expectedVersion));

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

  /// CAS 移除限额(expectedVersion 必填查询参数)
  ///
  /// Parameters:
  ///
  /// * [String] layer (required):
  ///
  /// * [String] scopeUid (required):
  ///
  /// * [String] subjectUid (required):
  ///
  /// * [int] expectedVersion (required):
  Future<void> storageQuotaDelete(String layer, String scopeUid, String subjectUid, int expectedVersion, { Future<void>? abortTrigger, }) async {
    final response = await storageQuotaDeleteWithHttpInfo(layer, scopeUid, subjectUid, expectedVersion, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 某层某作用域的全部限额(含最新用量观察;usage 缺席 = 从未观察)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] layer (required):
  ///
  /// * [String] scopeUid (required):
  Future<Response> storageQuotaListWithHttpInfo(String layer, String scopeUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/quotas/{layer}/{scopeUid}'
      .replaceAll('{layer}', layer)
      .replaceAll('{scopeUid}', scopeUid);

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

  /// 某层某作用域的全部限额(含最新用量观察;usage 缺席 = 从未观察)
  ///
  /// Parameters:
  ///
  /// * [String] layer (required):
  ///
  /// * [String] scopeUid (required):
  Future<List<StorageQuotaView>?> storageQuotaList(String layer, String scopeUid, { Future<void>? abortTrigger, }) async {
    final response = await storageQuotaListWithHttpInfo(layer, scopeUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      final responseBody = await _decodeBodyBytes(response);
      return (await apiClient.deserializeAsync(responseBody, 'List<StorageQuotaView>') as List)
        .cast<StorageQuotaView>()
        .toList(growable: false);

    }
    return null;
  }

  /// 限额登记/更新(CAS;Space 层后端不支持时 typed UNSUPPORTED)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [StorageQuotaRequest] storageQuotaRequest (required):
  Future<Response> storageQuotaSetWithHttpInfo(StorageQuotaRequest storageQuotaRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/quotas';

    // ignore: prefer_final_locals
    Object? postBody = storageQuotaRequest;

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

  /// 限额登记/更新(CAS;Space 层后端不支持时 typed UNSUPPORTED)
  ///
  /// Parameters:
  ///
  /// * [StorageQuotaRequest] storageQuotaRequest (required):
  Future<StorageQuotaView?> storageQuotaSet(StorageQuotaRequest storageQuotaRequest, { Future<void>? abortTrigger, }) async {
    final response = await storageQuotaSetWithHttpInfo(storageQuotaRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageQuotaView',) as StorageQuotaView;

    }
    return null;
  }

  /// 空间详情(External 空间无绑定行,binding 如实 null)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> storageSpaceGetWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}'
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

  /// 空间详情(External 空间无绑定行,binding 如实 null)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<StorageSpaceDetailView?> storageSpaceGet(String uid, { Future<void>? abortTrigger, }) async {
    final response = await storageSpaceGetWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageSpaceDetailView',) as StorageSpaceDetailView;

    }
    return null;
  }

  /// 停止管理(仅 NAS Admin;If-Match 携 entityVersion;Managed→External+绑定行删除,空间行与底层资源保留,成功只回 UID)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  Future<Response> storageSpaceReleaseWithHttpInfo(String uid, String ifMatch, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/release'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'If-Match'] = parameterToString(ifMatch);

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

  /// 停止管理(仅 NAS Admin;If-Match 携 entityVersion;Managed→External+绑定行删除,空间行与底层资源保留,成功只回 UID)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  Future<CatalogSourceRemove200Response?> storageSpaceRelease(String uid, String ifMatch, { Future<void>? abortTrigger, }) async {
    final response = await storageSpaceReleaseWithHttpInfo(uid, ifMatch, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'CatalogSourceRemove200Response',) as CatalogSourceRemove200Response;

    }
    return null;
  }

  /// Storage Space 列表
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> storageSpacesListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces';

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

  /// Storage Space 列表
  Future<StorageSpacesList200Response?> storageSpacesList({ Future<void>? abortTrigger, }) async {
    final response = await storageSpacesListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageSpacesList200Response',) as StorageSpacesList200Response;

    }
    return null;
  }

  /// 空间拓扑投影(嵌套/共享后端文件系统/同盘关系 + 去重容量聚合;呈现事实,不是授权)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> storageTopologyWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/topology';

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

  /// 空间拓扑投影(嵌套/共享后端文件系统/同盘关系 + 去重容量聚合;呈现事实,不是授权)
  Future<StorageSpaceTopologyView?> storageTopology({ Future<void>? abortTrigger, }) async {
    final response = await storageTopologyWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageSpaceTopologyView',) as StorageSpaceTopologyView;

    }
    return null;
  }

  /// ZFS 池空间暂时下线(仅 NAS Admin;zpool export,Managed 保持成员盘数据保留;台账 EXPORTED+可用性 Unavailable;挂载中数据集被内核拒则 typed 透传)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> storageZFSExportWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/export'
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

  /// ZFS 池空间暂时下线(仅 NAS Admin;zpool export,Managed 保持成员盘数据保留;台账 EXPORTED+可用性 Unavailable;挂载中数据集被内核拒则 typed 透传)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<StorageZFSExport200Response?> storageZFSExport(String uid, { Future<void>? abortTrigger, }) async {
    final response = await storageZFSExportWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageZFSExport200Response',) as StorageZFSExport200Response;

    }
    return null;
  }

  /// 显式再导入已导出的 ZFS 池(仅 NAS Admin;按台账 GUID 身份钉导入→EXPORTED→PENDING→挂载观察→MOUNTED;挂载结算失败行保持 PENDING 可显式重试)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> storageZFSImportExportedWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/storage/spaces/{uid}/import-exported'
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

  /// 显式再导入已导出的 ZFS 池(仅 NAS Admin;按台账 GUID 身份钉导入→EXPORTED→PENDING→挂载观察→MOUNTED;挂载结算失败行保持 PENDING 可显式重试)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<StorageZFSImportExported200Response?> storageZFSImportExported(String uid, { Future<void>? abortTrigger, }) async {
    final response = await storageZFSImportExportedWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'StorageZFSImportExported200Response',) as StorageZFSImportExported200Response;

    }
    return null;
  }
}
