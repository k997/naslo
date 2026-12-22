//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class NetworkApi {
  NetworkApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 应用变更(confirm=false 拒绝执行;blocked 语义在域)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [NetworkApplyEnvelope] networkApplyEnvelope (required):
  Future<Response> networkApplyWithHttpInfo(NetworkApplyEnvelope networkApplyEnvelope, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/network/changes/apply';

    // ignore: prefer_final_locals
    Object? postBody = networkApplyEnvelope;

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

  /// 应用变更(confirm=false 拒绝执行;blocked 语义在域)
  ///
  /// Parameters:
  ///
  /// * [NetworkApplyEnvelope] networkApplyEnvelope (required):
  Future<NetworkApply200Response?> networkApply(NetworkApplyEnvelope networkApplyEnvelope, { Future<void>? abortTrigger, }) async {
    final response = await networkApplyWithHttpInfo(networkApplyEnvelope, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NetworkApply200Response',) as NetworkApply200Response;

    }
    return null;
  }

  /// 确认动词(按 planDigest 撤销定时回退;naslo-dz8.2 远程修改安全流程)
  ///
  /// 远程修改的收尾确认:撤销该次变更安排的限时回退(§10「用户从新 地址确认」)。已执行的回退拒绝确认(409 NETWORK_ROLLBACK_ALREADY_EXECUTED);回退因外部修改已跳过时按 知情接受回答(outcome=drift-acknowledged);定时器结局拿不到证据 时 UNCERTAIN(不猜)。admin 门(变更族)。
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [NetworkConfirmEnvelope] networkConfirmEnvelope (required):
  Future<Response> networkConfirmWithHttpInfo(NetworkConfirmEnvelope networkConfirmEnvelope, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/network/changes/confirm';

    // ignore: prefer_final_locals
    Object? postBody = networkConfirmEnvelope;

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

  /// 确认动词(按 planDigest 撤销定时回退;naslo-dz8.2 远程修改安全流程)
  ///
  /// 远程修改的收尾确认:撤销该次变更安排的限时回退(§10「用户从新 地址确认」)。已执行的回退拒绝确认(409 NETWORK_ROLLBACK_ALREADY_EXECUTED);回退因外部修改已跳过时按 知情接受回答(outcome=drift-acknowledged);定时器结局拿不到证据 时 UNCERTAIN(不猜)。admin 门(变更族)。
  ///
  /// Parameters:
  ///
  /// * [NetworkConfirmEnvelope] networkConfirmEnvelope (required):
  Future<NetworkConfirm200Response?> networkConfirm(NetworkConfirmEnvelope networkConfirmEnvelope, { Future<void>? abortTrigger, }) async {
    final response = await networkConfirmWithHttpInfo(networkConfirmEnvelope, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NetworkConfirm200Response',) as NetworkConfirm200Response;

    }
    return null;
  }

  /// 网络观察(链路/路由/覆盖/失败源)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> networkObserveWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/network';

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

  /// 网络观察(链路/路由/覆盖/失败源)
  Future<NetworkObserve200Response?> networkObserve({ Future<void>? abortTrigger, }) async {
    final response = await networkObserveWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NetworkObserve200Response',) as NetworkObserve200Response;

    }
    return null;
  }

  /// 未决回退状态(倒计时/宿主定时器在否/结局标记的惰性对账)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> networkPendingWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/network/changes/pending';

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

  /// 未决回退状态(倒计时/宿主定时器在否/结局标记的惰性对账)
  Future<NetworkPending200Response?> networkPending({ Future<void>? abortTrigger, }) async {
    final response = await networkPendingWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NetworkPending200Response',) as NetworkPending200Response;

    }
    return null;
  }

  /// 变更预览(逐意图裁决;不碰网络)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [NetworkIntentsEnvelope] networkIntentsEnvelope (required):
  Future<Response> networkPreviewWithHttpInfo(NetworkIntentsEnvelope networkIntentsEnvelope, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/network/changes/preview';

    // ignore: prefer_final_locals
    Object? postBody = networkIntentsEnvelope;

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

  /// 变更预览(逐意图裁决;不碰网络)
  ///
  /// Parameters:
  ///
  /// * [NetworkIntentsEnvelope] networkIntentsEnvelope (required):
  Future<NetworkPreview200Response?> networkPreview(NetworkIntentsEnvelope networkIntentsEnvelope, { Future<void>? abortTrigger, }) async {
    final response = await networkPreviewWithHttpInfo(networkIntentsEnvelope, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NetworkPreview200Response',) as NetworkPreview200Response;

    }
    return null;
  }
}
