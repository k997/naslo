//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class ServicesApi {
  ServicesApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 实例级动作影响面预检(不落副作用;确认流提交前渲染确认框;动作词汇封闭在 process.start/stop)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] action (required):
  ///   实例级动作词汇(词汇外 422——原生服务没有 config.apply/users.write 面)
  Future<Response> nativeServiceImpactWithHttpInfo(String uid, String action, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/services/{uid}/impact'
      .replaceAll('{uid}', uid);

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

  /// 实例级动作影响面预检(不落副作用;确认流提交前渲染确认框;动作词汇封闭在 process.start/stop)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] action (required):
  ///   实例级动作词汇(词汇外 422——原生服务没有 config.apply/users.write 面)
  Future<NativeServiceImpact?> nativeServiceImpact(String uid, String action, { Future<void>? abortTrigger, }) async {
    final response = await nativeServiceImpactWithHttpInfo(uid, action, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NativeServiceImpact',) as NativeServiceImpact;

    }
    return null;
  }

  /// 登记一个已有原生服务(operator 显式导入;「已有」由域面 is-enabled 观察钉死——unit 不在宿主上 404,通道缺席 409;登记零授权,§4.1)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [NativeServiceRegister] nativeServiceRegister (required):
  Future<Response> nativeServiceRegisterWithHttpInfo(NativeServiceRegister nativeServiceRegister, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/services';

    // ignore: prefer_final_locals
    Object? postBody = nativeServiceRegister;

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

  /// 登记一个已有原生服务(operator 显式导入;「已有」由域面 is-enabled 观察钉死——unit 不在宿主上 404,通道缺席 409;登记零授权,§4.1)
  ///
  /// Parameters:
  ///
  /// * [NativeServiceRegister] nativeServiceRegister (required):
  Future<NativeService?> nativeServiceRegister(NativeServiceRegister nativeServiceRegister, { Future<void>? abortTrigger, }) async {
    final response = await nativeServiceRegisterWithHttpInfo(nativeServiceRegister, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NativeService',) as NativeService;

    }
    return null;
  }

  /// 撤权清理(停止管理:登记行删除+授权行同事务清理+记录文件删除;保留实际资源,§4.1——宿主 unit 不被停止、不改写)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> nativeServiceRetireWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/services/{uid}'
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

  /// 撤权清理(停止管理:登记行删除+授权行同事务清理+记录文件删除;保留实际资源,§4.1——宿主 unit 不被停止、不改写)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<NativeServiceRetire?> nativeServiceRetire(String uid, { Future<void>? abortTrigger, }) async {
    final response = await nativeServiceRetireWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NativeServiceRetire',) as NativeServiceRetire;

    }
    return null;
  }

  /// 管理启动(Admin 角色门→身份闸→helper systemctl 腿→is-active 重观察三态结算)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> nativeServiceStartWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/services/{uid}/start'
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

  /// 管理启动(Admin 角色门→身份闸→helper systemctl 腿→is-active 重观察三态结算)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<NativeServiceControl?> nativeServiceStart(String uid, { Future<void>? abortTrigger, }) async {
    final response = await nativeServiceStartWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NativeServiceControl',) as NativeServiceControl;

    }
    return null;
  }

  /// 状态观察(is-active/is-enabled 两轴词事实,systemd 的词逐字呈现;通道缺席 = known:false + detail 如实)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///   登记面铸造的实例 ID(pin-*)
  Future<Response> nativeServiceStateWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/services/{uid}'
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

  /// 状态观察(is-active/is-enabled 两轴词事实,systemd 的词逐字呈现;通道缺席 = known:false + detail 如实)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///   登记面铸造的实例 ID(pin-*)
  Future<NativeServiceState?> nativeServiceState(String uid, { Future<void>? abortTrigger, }) async {
    final response = await nativeServiceStateWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NativeServiceState',) as NativeServiceState;

    }
    return null;
  }

  /// 管理停止(Admin 角色门→身份闸→helper systemctl 腿→is-active 重观察三态结算)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> nativeServiceStopWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/services/{uid}/stop'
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

  /// 管理停止(Admin 角色门→身份闸→helper systemctl 腿→is-active 重观察三态结算)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<NativeServiceControl?> nativeServiceStop(String uid, { Future<void>? abortTrigger, }) async {
    final response = await nativeServiceStopWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NativeServiceControl',) as NativeServiceControl;

    }
    return null;
  }

  /// 已登记原生服务全列表(登记事实+活观察;状态逐服务独立读取)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> nativeServicesListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/services';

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

  /// 已登记原生服务全列表(登记事实+活观察;状态逐服务独立读取)
  Future<List<NativeService>?> nativeServicesList({ Future<void>? abortTrigger, }) async {
    final response = await nativeServicesListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      final responseBody = await _decodeBodyBytes(response);
      return (await apiClient.deserializeAsync(responseBody, 'List<NativeService>') as List)
        .cast<NativeService>()
        .toList(growable: false);

    }
    return null;
  }
}
