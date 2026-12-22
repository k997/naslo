//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class SharingApi {
  SharingApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 挂协议 binding(成功应答随行该 folder 当前的权限语义冲突告警集)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [SharingBindingCreate] sharingBindingCreate (required):
  Future<Response> sharingBindingCreateWithHttpInfo(String uid, SharingBindingCreate sharingBindingCreate, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/folders/{uid}/bindings'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = sharingBindingCreate;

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

  /// 挂协议 binding(成功应答随行该 folder 当前的权限语义冲突告警集)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [SharingBindingCreate] sharingBindingCreate (required):
  Future<SharingBindingCreatedResponse?> sharingBindingCreate(String uid, SharingBindingCreate sharingBindingCreate, { Future<void>? abortTrigger, }) async {
    final response = await sharingBindingCreateWithHttpInfo(uid, sharingBindingCreate, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingBindingCreatedResponse',) as SharingBindingCreatedResponse;

    }
    return null;
  }

  /// 移除一条协议 binding(naslo-allv;先断后删:协议腿 drain 三态结局随回执陈述,最后一条 binding 场景附实例处置评估)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] bindingUid (required):
  ///
  /// * [String] ifMatch (required):
  ///   调用方读到的 entityVersion
  Future<Response> sharingBindingDeleteWithHttpInfo(String uid, String bindingUid, String ifMatch, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/folders/{uid}/bindings/{bindingUid}'
      .replaceAll('{uid}', uid)
      .replaceAll('{bindingUid}', bindingUid);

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

  /// 移除一条协议 binding(naslo-allv;先断后删:协议腿 drain 三态结局随回执陈述,最后一条 binding 场景附实例处置评估)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] bindingUid (required):
  ///
  /// * [String] ifMatch (required):
  ///   调用方读到的 entityVersion
  Future<SharingBindingDeleteView?> sharingBindingDelete(String uid, String bindingUid, String ifMatch, { Future<void>? abortTrigger, }) async {
    final response = await sharingBindingDeleteWithHttpInfo(uid, bindingUid, ifMatch, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingBindingDeleteView',) as SharingBindingDeleteView;

    }
    return null;
  }

  /// 停用一条协议 binding(禁用 = 协议面 available=no:定义保留、树连接拒绝;删除是另一个动词)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] bindingUid (required):
  ///
  /// * [String] ifMatch (required):
  ///   调用方读到的 entityVersion
  Future<Response> sharingBindingDisableWithHttpInfo(String uid, String bindingUid, String ifMatch, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/folders/{uid}/bindings/{bindingUid}/disable'
      .replaceAll('{uid}', uid)
      .replaceAll('{bindingUid}', bindingUid);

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

  /// 停用一条协议 binding(禁用 = 协议面 available=no:定义保留、树连接拒绝;删除是另一个动词)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] bindingUid (required):
  ///
  /// * [String] ifMatch (required):
  ///   调用方读到的 entityVersion
  Future<SharingBindingView?> sharingBindingDisable(String uid, String bindingUid, String ifMatch, { Future<void>? abortTrigger, }) async {
    final response = await sharingBindingDisableWithHttpInfo(uid, bindingUid, ifMatch, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingBindingView',) as SharingBindingView;

    }
    return null;
  }

  /// 启用一条协议 binding(naslo-lzw;§5.2「绑定启停」——域 Enabled/Disabled 事实切换 + 装配侧协议渲染/Apply 写后观察)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] bindingUid (required):
  ///
  /// * [String] ifMatch (required):
  ///   调用方读到的 entityVersion
  Future<Response> sharingBindingEnableWithHttpInfo(String uid, String bindingUid, String ifMatch, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/folders/{uid}/bindings/{bindingUid}/enable'
      .replaceAll('{uid}', uid)
      .replaceAll('{bindingUid}', bindingUid);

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

  /// 启用一条协议 binding(naslo-lzw;§5.2「绑定启停」——域 Enabled/Disabled 事实切换 + 装配侧协议渲染/Apply 写后观察)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] bindingUid (required):
  ///
  /// * [String] ifMatch (required):
  ///   调用方读到的 entityVersion
  Future<SharingBindingView?> sharingBindingEnable(String uid, String bindingUid, String ifMatch, { Future<void>? abortTrigger, }) async {
    final response = await sharingBindingEnableWithHttpInfo(uid, bindingUid, ifMatch, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingBindingView',) as SharingBindingView;

    }
    return null;
  }

  /// 该 folder 的协议 binding 全列表(Enabled 与 Disabled 都如实列)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> sharingBindingsListWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/folders/{uid}/bindings'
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

  /// 该 folder 的协议 binding 全列表(Enabled 与 Disabled 都如实列)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<SharingBindingsResponse?> sharingBindingsList(String uid, { Future<void>? abortTrigger, }) async {
    final response = await sharingBindingsListWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingBindingsResponse',) as SharingBindingsResponse;

    }
    return null;
  }

  /// 权限语义冲突告警(派生数据,随时重算;未知 folder 404)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> sharingFolderConflictsWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/folders/{uid}/conflicts'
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

  /// 权限语义冲突告警(派生数据,随时重算;未知 folder 404)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<SharingConflictsResponse?> sharingFolderConflicts(String uid, { Future<void>? abortTrigger, }) async {
    final response = await sharingFolderConflictsWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingConflictsResponse',) as SharingConflictsResponse;

    }
    return null;
  }

  /// 创建(=导入已有目录;准入三件在域;uid 服务端铸造;无幂等键)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [SharingFolderCreate] sharingFolderCreate (required):
  Future<Response> sharingFolderCreateWithHttpInfo(SharingFolderCreate sharingFolderCreate, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/folders';

    // ignore: prefer_final_locals
    Object? postBody = sharingFolderCreate;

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

  /// 创建(=导入已有目录;准入三件在域;uid 服务端铸造;无幂等键)
  ///
  /// Parameters:
  ///
  /// * [SharingFolderCreate] sharingFolderCreate (required):
  Future<SharingFolderView?> sharingFolderCreate(SharingFolderCreate sharingFolderCreate, { Future<void>? abortTrigger, }) async {
    final response = await sharingFolderCreateWithHttpInfo(sharingFolderCreate, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingFolderView',) as SharingFolderView;

    }
    return null;
  }

  /// 停止共享(Active→Deleted 墓碑 CAS;If-Match 必带;同事务移除全部 binding)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  Future<Response> sharingFolderDeleteWithHttpInfo(String uid, String ifMatch, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/folders/{uid}'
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
      'DELETE',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// 停止共享(Active→Deleted 墓碑 CAS;If-Match 必带;同事务移除全部 binding)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  Future<CatalogSourceRemove200Response?> sharingFolderDelete(String uid, String ifMatch, { Future<void>? abortTrigger, }) async {
    final response = await sharingFolderDeleteWithHttpInfo(uid, ifMatch, abortTrigger: abortTrigger,);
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

  /// 按 UID 读取(墓碑行可读,携带 status)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> sharingFolderGetWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/folders/{uid}'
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

  /// 按 UID 读取(墓碑行可读,携带 status)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<SharingFolderView?> sharingFolderGet(String uid, { Future<void>? abortTrigger, }) async {
    final response = await sharingFolderGetWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingFolderView',) as SharingFolderView;

    }
    return null;
  }

  /// 更新(PUT 全量替换 name/path/readOnly;If-Match 必带;空间不可改,跨空间=删除+重建)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  ///
  /// * [SharingFolderUpdate] sharingFolderUpdate (required):
  Future<Response> sharingFolderUpdateWithHttpInfo(String uid, String ifMatch, SharingFolderUpdate sharingFolderUpdate, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/folders/{uid}'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = sharingFolderUpdate;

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

  /// 更新(PUT 全量替换 name/path/readOnly;If-Match 必带;空间不可改,跨空间=删除+重建)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] ifMatch (required):
  ///   读到的 entityVersion
  ///
  /// * [SharingFolderUpdate] sharingFolderUpdate (required):
  Future<SharingFolderView?> sharingFolderUpdate(String uid, String ifMatch, SharingFolderUpdate sharingFolderUpdate, { Future<void>? abortTrigger, }) async {
    final response = await sharingFolderUpdateWithHttpInfo(uid, ifMatch, sharingFolderUpdate, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingFolderView',) as SharingFolderView;

    }
    return null;
  }

  /// Active folder 全列表(墓碑不进产品列表)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> sharingFoldersListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/folders';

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

  /// Active folder 全列表(墓碑不进产品列表)
  Future<SharingFoldersList200Response?> sharingFoldersList({ Future<void>? abortTrigger, }) async {
    final response = await sharingFoldersListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingFoldersList200Response',) as SharingFoldersList200Response;

    }
    return null;
  }

  /// FTP/SFTP(SFTPGo)实例三级证据观察(naslo-gdd;L1 逐 binding 协议门面 / L2 双管理文件结构 / L3 双文件字节身份;逐轴独立保留,availability 是一次性折叠——不可观察不冒充健康)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///   登记面铸造的实例 ID(pin-*)
  Future<Response> sharingFtpsftpObservationWithHttpInfo(String instanceUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/ftpsftp/{instanceUid}/observation'
      .replaceAll('{instanceUid}', instanceUid);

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

  /// FTP/SFTP(SFTPGo)实例三级证据观察(naslo-gdd;L1 逐 binding 协议门面 / L2 双管理文件结构 / L3 双文件字节身份;逐轴独立保留,availability 是一次性折叠——不可观察不冒充健康)
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///   登记面铸造的实例 ID(pin-*)
  Future<SharingFTPSFTPObservationView?> sharingFtpsftpObservation(String instanceUid, { Future<void>? abortTrigger, }) async {
    final response = await sharingFtpsftpObservationWithHttpInfo(instanceUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingFTPSFTPObservationView',) as SharingFTPSFTPObservationView;

    }
    return null;
  }

  /// 撤回账号供给(naslo-gdd):记录退出下一次渲染的 dump,门关闭;成功同样驱动 Apply 并应答读回投影与回执(未在册账号是幂等缺席)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///
  /// * [String] username (required):
  Future<Response> sharingFtpsftpUserClearWithHttpInfo(String instanceUid, String username, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/ftpsftp/{instanceUid}/users/{username}'
      .replaceAll('{instanceUid}', instanceUid)
      .replaceAll('{username}', username);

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

  /// 撤回账号供给(naslo-gdd):记录退出下一次渲染的 dump,门关闭;成功同样驱动 Apply 并应答读回投影与回执(未在册账号是幂等缺席)
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///
  /// * [String] username (required):
  Future<SharingFTPSFTPUserEditView?> sharingFtpsftpUserClear(String instanceUid, String username, { Future<void>? abortTrigger, }) async {
    final response = await sharingFtpsftpUserClearWithHttpInfo(instanceUid, username, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingFTPSFTPUserEditView',) as SharingFTPSFTPUserEditView;

    }
    return null;
  }

  /// 运行时账号供给(naslo-gdd;权限编辑的产品动词):供给/轮换凭据(口令或 SSH 公钥,至少一项;口令只过请求体,服务端 argon2id,明文永不落库/落盘)——成功即驱动一次 Apply 并应答读回投影与回执
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///
  /// * [String] username (required):
  ///   SFTPGo 账号名(保守字母表 [A-Za-z_] 开头,随后 [A-Za-z0-9._-];越形 422)
  ///
  /// * [SharingFTPSFTPUserSet] sharingFTPSFTPUserSet (required):
  Future<Response> sharingFtpsftpUserSetWithHttpInfo(String instanceUid, String username, SharingFTPSFTPUserSet sharingFTPSFTPUserSet, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/ftpsftp/{instanceUid}/users/{username}'
      .replaceAll('{instanceUid}', instanceUid)
      .replaceAll('{username}', username);

    // ignore: prefer_final_locals
    Object? postBody = sharingFTPSFTPUserSet;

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

  /// 运行时账号供给(naslo-gdd;权限编辑的产品动词):供给/轮换凭据(口令或 SSH 公钥,至少一项;口令只过请求体,服务端 argon2id,明文永不落库/落盘)——成功即驱动一次 Apply 并应答读回投影与回执
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///
  /// * [String] username (required):
  ///   SFTPGo 账号名(保守字母表 [A-Za-z_] 开头,随后 [A-Za-z0-9._-];越形 422)
  ///
  /// * [SharingFTPSFTPUserSet] sharingFTPSFTPUserSet (required):
  Future<SharingFTPSFTPUserEditView?> sharingFtpsftpUserSet(String instanceUid, String username, SharingFTPSFTPUserSet sharingFTPSFTPUserSet, { Future<void>? abortTrigger, }) async {
    final response = await sharingFtpsftpUserSetWithHttpInfo(instanceUid, username, sharingFTPSFTPUserSet, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingFTPSFTPUserEditView',) as SharingFTPSFTPUserEditView;

    }
    return null;
  }

  /// 账号面读回(naslo-gdd):users 是落盘 dump 的规范投影(permface 四态;首次落盘前如实 []);pending 是已授权但凭据未供给的账号——门是关闭的,供给凭据才打开
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  Future<Response> sharingFtpsftpUsersListWithHttpInfo(String instanceUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/ftpsftp/{instanceUid}/users'
      .replaceAll('{instanceUid}', instanceUid);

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

  /// 账号面读回(naslo-gdd):users 是落盘 dump 的规范投影(permface 四态;首次落盘前如实 []);pending 是已授权但凭据未供给的账号——门是关闭的,供给凭据才打开
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  Future<SharingFTPSFTPUsersView?> sharingFtpsftpUsersList(String instanceUid, { Future<void>? abortTrigger, }) async {
    final response = await sharingFtpsftpUsersListWithHttpInfo(instanceUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingFTPSFTPUsersView',) as SharingFTPSFTPUsersView;

    }
    return null;
  }

  /// 部署/重建容器(naslo-lim.7;引擎方言闸按 naslo-tp9:docker 唯一受支持,podman typed 拒):占用闸 self/foreign 分诊(占用表不归属——容器进程对宿主 ss 不可归属;容器在跑按 self 先移除再复核,缺席时持有者必是 foreign 零触碰拒)。结算上限 = 容器在跑 + 声明端口上门面已服务;docker run 的 exit 0 与容器对象存在都不是结算证据
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  Future<Response> sharingGerberaDeployWithHttpInfo(String instanceUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/gerbera/instances/{instanceUid}/deploy'
      .replaceAll('{instanceUid}', instanceUid);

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

  /// 部署/重建容器(naslo-lim.7;引擎方言闸按 naslo-tp9:docker 唯一受支持,podman typed 拒):占用闸 self/foreign 分诊(占用表不归属——容器进程对宿主 ss 不可归属;容器在跑按 self 先移除再复核,缺席时持有者必是 foreign 零触碰拒)。结算上限 = 容器在跑 + 声明端口上门面已服务;docker run 的 exit 0 与容器对象存在都不是结算证据
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  Future<SharingGerberaDeployReceipt?> sharingGerberaDeploy(String instanceUid, { Future<void>? abortTrigger, }) async {
    final response = await sharingGerberaDeployWithHttpInfo(instanceUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingGerberaDeployReceipt',) as SharingGerberaDeployReceipt;

    }
    return null;
  }

  /// DLNA 媒体服务(Gerbera,naslo-lim.7)对登记实例的完整观察:门面(description.xml 友好名/UDN 核对)+ plan/config 双文件结构与字节身份 + 容器轴 + 端口占用轴(UDP 1900 的占用是观察事实不是冲突——协作共存合法且不可区分,结算在门面)。plan 缺席(首落盘前)= planPersisted:false,面不发明观察。容器生命周期管理面的诚实禁用(docker 缺席/引擎判别 podman)不影响观察面
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  Future<Response> sharingGerberaObservationWithHttpInfo(String instanceUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/gerbera/instances/{instanceUid}/observation'
      .replaceAll('{instanceUid}', instanceUid);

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

  /// DLNA 媒体服务(Gerbera,naslo-lim.7)对登记实例的完整观察:门面(description.xml 友好名/UDN 核对)+ plan/config 双文件结构与字节身份 + 容器轴 + 端口占用轴(UDP 1900 的占用是观察事实不是冲突——协作共存合法且不可区分,结算在门面)。plan 缺席(首落盘前)= planPersisted:false,面不发明观察。容器生命周期管理面的诚实禁用(docker 缺席/引擎判别 podman)不影响观察面
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  Future<SharingGerberaObservation?> sharingGerberaObservation(String instanceUid, { Future<void>? abortTrigger, }) async {
    final response = await sharingGerberaObservationWithHttpInfo(instanceUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingGerberaObservation',) as SharingGerberaObservation;

    }
    return null;
  }

  /// 提交新一代 serving 声明(naslo-lim.7;ExpectedDigest 基线缝,漂移 = RESOURCE_VERSION_CONFLICT 零触碰):服务面安全字段(友好名/端口/接口绑定)+ 内容源授权集(Shared Folder 以稳定产品身份引用,宿主路径由装配解析并落进确认基线;挂载恒 ro 按构造成立)+ 镜像钉版(浮动 tag 拒绝)。授权闸(SharedConfig)与身份闸在 Provider 缝内,发生在任何宿主触碰之前。回执 restartPending 恒 true(后端无配置热加载,实测钉死):运行中容器在重建(deploy)之前继续服务旧代际
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///
  /// * [SharingGerberaPlanRequest] sharingGerberaPlanRequest (required):
  Future<Response> sharingGerberaPlanApplyWithHttpInfo(String instanceUid, SharingGerberaPlanRequest sharingGerberaPlanRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/gerbera/instances/{instanceUid}/plan'
      .replaceAll('{instanceUid}', instanceUid);

    // ignore: prefer_final_locals
    Object? postBody = sharingGerberaPlanRequest;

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

  /// 提交新一代 serving 声明(naslo-lim.7;ExpectedDigest 基线缝,漂移 = RESOURCE_VERSION_CONFLICT 零触碰):服务面安全字段(友好名/端口/接口绑定)+ 内容源授权集(Shared Folder 以稳定产品身份引用,宿主路径由装配解析并落进确认基线;挂载恒 ro 按构造成立)+ 镜像钉版(浮动 tag 拒绝)。授权闸(SharedConfig)与身份闸在 Provider 缝内,发生在任何宿主触碰之前。回执 restartPending 恒 true(后端无配置热加载,实测钉死):运行中容器在重建(deploy)之前继续服务旧代际
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///
  /// * [SharingGerberaPlanRequest] sharingGerberaPlanRequest (required):
  Future<SharingGerberaPlanReceipt?> sharingGerberaPlanApply(String instanceUid, SharingGerberaPlanRequest sharingGerberaPlanRequest, { Future<void>? abortTrigger, }) async {
    final response = await sharingGerberaPlanApplyWithHttpInfo(instanceUid, sharingGerberaPlanRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingGerberaPlanReceipt',) as SharingGerberaPlanReceipt;

    }
    return null;
  }

  /// 移除容器(naslo-lim.7;幂等缺席;结算 = 移除后的状态读回,仍在 = 结果不明绝不结算成功)。只停容器,不动 plan/config 文件(「停止管理」与「销毁」是不同操作)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  Future<Response> sharingGerberaStopWithHttpInfo(String instanceUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/gerbera/instances/{instanceUid}/stop'
      .replaceAll('{instanceUid}', instanceUid);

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

  /// 移除容器(naslo-lim.7;幂等缺席;结算 = 移除后的状态读回,仍在 = 结果不明绝不结算成功)。只停容器,不动 plan/config 文件(「停止管理」与「销毁」是不同操作)
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  Future<SharingGerberaDeployReceipt?> sharingGerberaStop(String instanceUid, { Future<void>? abortTrigger, }) async {
    final response = await sharingGerberaStopWithHttpInfo(instanceUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingGerberaDeployReceipt',) as SharingGerberaDeployReceipt;

    }
    return null;
  }

  /// 实例级动作影响面预检(§4.1;确认流提交前调它渲染确认框;不落副作用)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///   登记面铸造的实例 ID(pin-*)
  ///
  /// * [String] action (required):
  ///   实例级动作词汇(词汇校验单点在域面)
  Future<Response> sharingInstanceImpactWithHttpInfo(String instanceUid, String action, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/instances/{instanceUid}/impact'
      .replaceAll('{instanceUid}', instanceUid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'action', action));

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

  /// 实例级动作影响面预检(§4.1;确认流提交前调它渲染确认框;不落副作用)
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///   登记面铸造的实例 ID(pin-*)
  ///
  /// * [String] action (required):
  ///   实例级动作词汇(词汇校验单点在域面)
  Future<SharingInstanceImpact?> sharingInstanceImpact(String instanceUid, String action, { Future<void>? abortTrigger, }) async {
    final response = await sharingInstanceImpactWithHttpInfo(instanceUid, action, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingInstanceImpact',) as SharingInstanceImpact;

    }
    return null;
  }

  /// 本 NAS 登记的实例清单(naslo-6gtip;实例是装配时自动铸造的登记行,如实列出,不做外部实例发现)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> sharingInstancesListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/instances';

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

  /// 本 NAS 登记的实例清单(naslo-6gtip;实例是装配时自动铸造的登记行,如实列出,不做外部实例发现)
  Future<SharingInstancesResponse?> sharingInstancesList({ Future<void>? abortTrigger, }) async {
    final response = await sharingInstancesListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingInstancesResponse',) as SharingInstancesResponse;

    }
    return null;
  }

  /// S3 网关三级证据链观察(naslo-ppx;L1 可达性/L2 S3 协议面 + 逐 bucket 授权字节比对/L3 落盘 plan 重发射——各轴独立保留,availability 是一次性折叠,任一轴 Unknown 即 Unknown)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///   登记面铸造的实例 ID(pin-*)
  Future<Response> sharingS3GatewayObservationWithHttpInfo(String instanceUid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/s3gateway/instances/{instanceUid}/observation'
      .replaceAll('{instanceUid}', instanceUid);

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

  /// S3 网关三级证据链观察(naslo-ppx;L1 可达性/L2 S3 协议面 + 逐 bucket 授权字节比对/L3 落盘 plan 重发射——各轴独立保留,availability 是一次性折叠,任一轴 Unknown 即 Unknown)
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///   登记面铸造的实例 ID(pin-*)
  Future<SharingS3GatewayObservation?> sharingS3GatewayObservation(String instanceUid, { Future<void>? abortTrigger, }) async {
    final response = await sharingS3GatewayObservationWithHttpInfo(instanceUid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingS3GatewayObservation',) as SharingS3GatewayObservation;

    }
    return null;
  }

  /// 提交新一代 serving plan(naslo-ppx;ExpectedDigest 基线缝:期望摘要 = 调用方最后读回的落盘 digest,空 = 首落盘;漂移 typed RESOURCE_VERSION_CONFLICT 零触碰。授权闸 SharedConfig+Process 与身份闸在 Provider 缝,发生在任何宿主触碰之前;回执三态 + 三链观察 + 写后读回的落盘 digest)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///
  /// * [SharingS3GatewayPlanRequest] sharingS3GatewayPlanRequest (required):
  Future<Response> sharingS3GatewayPlanApplyWithHttpInfo(String instanceUid, SharingS3GatewayPlanRequest sharingS3GatewayPlanRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/s3gateway/instances/{instanceUid}/plan'
      .replaceAll('{instanceUid}', instanceUid);

    // ignore: prefer_final_locals
    Object? postBody = sharingS3GatewayPlanRequest;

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

  /// 提交新一代 serving plan(naslo-ppx;ExpectedDigest 基线缝:期望摘要 = 调用方最后读回的落盘 digest,空 = 首落盘;漂移 typed RESOURCE_VERSION_CONFLICT 零触碰。授权闸 SharedConfig+Process 与身份闸在 Provider 缝,发生在任何宿主触碰之前;回执三态 + 三链观察 + 写后读回的落盘 digest)
  ///
  /// Parameters:
  ///
  /// * [String] instanceUid (required):
  ///
  /// * [SharingS3GatewayPlanRequest] sharingS3GatewayPlanRequest (required):
  Future<SharingS3GatewayPlanReceipt?> sharingS3GatewayPlanApply(String instanceUid, SharingS3GatewayPlanRequest sharingS3GatewayPlanRequest, { Future<void>? abortTrigger, }) async {
    final response = await sharingS3GatewayPlanApplyWithHttpInfo(instanceUid, sharingS3GatewayPlanRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'SharingS3GatewayPlanReceipt',) as SharingS3GatewayPlanReceipt;

    }
    return null;
  }

  /// SMB 协议账户凭据供给(§6.1;口令仅本次请求携带,不落明文/NT hash;admin 门)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> sharingSmbAccountEstablishWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/smb/accounts/establish';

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

  /// SMB 协议账户凭据供给(§6.1;口令仅本次请求携带,不落明文/NT hash;admin 门)
  Future<void> sharingSmbAccountEstablish({ Future<void>? abortTrigger, }) async {
    final response = await sharingSmbAccountEstablishWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// SMB 账号面前置门观察(能力/依赖在场事实;admin 门)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> sharingSmbAccountGatesWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/smb/accounts/gates';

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

  /// SMB 账号面前置门观察(能力/依赖在场事实;admin 门)
  Future<void> sharingSmbAccountGates({ Future<void>? abortTrigger, }) async {
    final response = await sharingSmbAccountGatesWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// SMB 协议账户启用/停用(停用先关新认证再撤既有连接;admin 门)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> sharingSmbAccountStateWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/smb/accounts/state';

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

  /// SMB 协议账户启用/停用(停用先关新认证再撤既有连接;admin 门)
  Future<void> sharingSmbAccountState({ Future<void>? abortTrigger, }) async {
    final response = await sharingSmbAccountStateWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// SMB 凭据撤回(§6.1 独立于停用;admin 门)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> sharingSmbAccountWithdrawalWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/smb/accounts/withdrawal';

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

  /// SMB 凭据撤回(§6.1 独立于停用;admin 门)
  Future<void> sharingSmbAccountWithdrawal({ Future<void>? abortTrigger, }) async {
    final response = await sharingSmbAccountWithdrawalWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 协议账户 Unix 身份证明材料(UID/GID 绑定证据;admin 门)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> sharingSmbProtocolIdProofWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/smb/protocol-id-proof';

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

  /// 协议账户 Unix 身份证明材料(UID/GID 绑定证据;admin 门)
  Future<void> sharingSmbProtocolIdProof({ Future<void>? abortTrigger, }) async {
    final response = await sharingSmbProtocolIdProofWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// SMB 账号/授权收敛对账(配置收敛与读回;admin 门)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> sharingSmbReconcileWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/sharing/smb/reconcile';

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

  /// SMB 账号/授权收敛对账(配置收敛与读回;admin 门)
  Future<void> sharingSmbReconcile({ Future<void>? abortTrigger, }) async {
    final response = await sharingSmbReconcileWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }
}
