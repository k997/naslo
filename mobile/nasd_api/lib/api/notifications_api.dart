//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class NotificationsApi {
  NotificationsApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 渠道注册表只读枚举(naslo-jaq;注册名读回,名字即当前装配的传输类型词,凭据永不过面)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> notificationChannelsListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/notification-channels';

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

  /// 渠道注册表只读枚举(naslo-jaq;注册名读回,名字即当前装配的传输类型词,凭据永不过面)
  Future<NotificationChannelsView?> notificationChannelsList({ Future<void>? abortTrigger, }) async {
    final response = await notificationChannelsListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NotificationChannelsView',) as NotificationChannelsView;

    }
    return null;
  }

  /// 已读落账(幂等:已读重放同答 204;无请求体)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> notificationMarkReadWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/notifications/{uid}/read'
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

  /// 已读落账(幂等:已读重放同答 204;无请求体)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<void> notificationMarkRead(String uid, { Future<void>? abortTrigger, }) async {
    final response = await notificationMarkReadWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 显式重投(仅 NAS Admin;FAILED/EXPIRED 回 PENDING 并重开投递生命周期;PENDING/SENDING/SENT 409;可选 reason 进审计)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [NotificationRequeueRequest] notificationRequeueRequest:
  Future<Response> notificationRequeueWithHttpInfo(String uid, { NotificationRequeueRequest? notificationRequeueRequest, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/notifications/{uid}/requeue'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = notificationRequeueRequest;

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

  /// 显式重投(仅 NAS Admin;FAILED/EXPIRED 回 PENDING 并重开投递生命周期;PENDING/SENDING/SENT 409;可选 reason 进审计)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [NotificationRequeueRequest] notificationRequeueRequest:
  Future<void> notificationRequeue(String uid, { NotificationRequeueRequest? notificationRequeueRequest, Future<void>? abortTrigger, }) async {
    final response = await notificationRequeueWithHttpInfo(uid, notificationRequeueRequest: notificationRequeueRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 注册系统通知投递规则(仅 NAS Admin; uid/时间服务端铸造;词汇校验单点在域)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [NotificationRuleSpec] notificationRuleSpec (required):
  Future<Response> notificationRuleAddWithHttpInfo(NotificationRuleSpec notificationRuleSpec, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/notification-rules';

    // ignore: prefer_final_locals
    Object? postBody = notificationRuleSpec;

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

  /// 注册系统通知投递规则(仅 NAS Admin; uid/时间服务端铸造;词汇校验单点在域)
  ///
  /// Parameters:
  ///
  /// * [NotificationRuleSpec] notificationRuleSpec (required):
  Future<NotificationRule?> notificationRuleAdd(NotificationRuleSpec notificationRuleSpec, { Future<void>? abortTrigger, }) async {
    final response = await notificationRuleAddWithHttpInfo(notificationRuleSpec, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NotificationRule',) as NotificationRule;

    }
    return null;
  }

  /// 撤销系统通知投递规则(仅 NAS Admin;未知 uid 404;已落投递记录不受影响)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> notificationRuleRemoveWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/notification-rules/{uid}'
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

  /// 撤销系统通知投递规则(仅 NAS Admin;未知 uid 404;已落投递记录不受影响)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<void> notificationRuleRemove(String uid, { Future<void>? abortTrigger, }) async {
    final response = await notificationRuleRemoveWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 订阅规则全量(注册顺序)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> notificationRulesListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/notification-rules';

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

  /// 订阅规则全量(注册顺序)
  Future<NotificationRulesList200Response?> notificationRulesList({ Future<void>? abortTrigger, }) async {
    final response = await notificationRulesListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NotificationRulesList200Response',) as NotificationRulesList200Response;

    }
    return null;
  }

  /// 站内通知列表(keyset on seq,新→旧;state/severity 词汇校验在域)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] state:
  ///
  /// * [String] severity:
  ///
  /// * [int] limit:
  ///   页大小,域缺省 100,越界 422
  ///
  /// * [String] cursor:
  ///   上一页最后一行的十进制 seq
  Future<Response> notificationsListWithHttpInfo({ String? state, String? severity, int? limit, String? cursor, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/notifications';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (state != null) {
      queryParams.addAll(_queryParams('', 'state', state));
    }
    if (severity != null) {
      queryParams.addAll(_queryParams('', 'severity', severity));
    }
    if (limit != null) {
      queryParams.addAll(_queryParams('', 'limit', limit));
    }
    if (cursor != null) {
      queryParams.addAll(_queryParams('', 'cursor', cursor));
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

  /// 站内通知列表(keyset on seq,新→旧;state/severity 词汇校验在域)
  ///
  /// Parameters:
  ///
  /// * [String] state:
  ///
  /// * [String] severity:
  ///
  /// * [int] limit:
  ///   页大小,域缺省 100,越界 422
  ///
  /// * [String] cursor:
  ///   上一页最后一行的十进制 seq
  Future<NotificationsListResponse?> notificationsList({ String? state, String? severity, int? limit, String? cursor, Future<void>? abortTrigger, }) async {
    final response = await notificationsListWithHttpInfo(state: state, severity: severity, limit: limit, cursor: cursor, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NotificationsListResponse',) as NotificationsListResponse;

    }
    return null;
  }

  /// 未读计数(read_at 缺席的行数)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> notificationsUnreadCountWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/notifications/unread-count';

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

  /// 未读计数(read_at 缺席的行数)
  Future<NotificationsUnreadCount200Response?> notificationsUnreadCount({ Future<void>? abortTrigger, }) async {
    final response = await notificationsUnreadCountWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'NotificationsUnreadCount200Response',) as NotificationsUnreadCount200Response;

    }
    return null;
  }

  /// 注销 Push 设备(未知 id 与越权同为 404,不泄露存在性)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> pushDeviceDeregisterWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/push-devices/{id}'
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

  /// 注销 Push 设备(未知 id 与越权同为 404,不泄露存在性)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<void> pushDeviceDeregister(String id, { Future<void>? abortTrigger, }) async {
    final response = await pushDeviceDeregisterWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 登记 Push 设备(同 token 重登记 = 所有权转移;成功 201)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [PushDeviceSpec] pushDeviceSpec (required):
  Future<Response> pushDeviceRegisterWithHttpInfo(PushDeviceSpec pushDeviceSpec, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/push-devices';

    // ignore: prefer_final_locals
    Object? postBody = pushDeviceSpec;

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

  /// 登记 Push 设备(同 token 重登记 = 所有权转移;成功 201)
  ///
  /// Parameters:
  ///
  /// * [PushDeviceSpec] pushDeviceSpec (required):
  Future<PushDevice?> pushDeviceRegister(PushDeviceSpec pushDeviceSpec, { Future<void>? abortTrigger, }) async {
    final response = await pushDeviceRegisterWithHttpInfo(pushDeviceSpec, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PushDevice',) as PushDevice;

    }
    return null;
  }

  /// 本主体已登记 Push 设备(自助面,principal 取会话)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> pushDevicesListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/push-devices';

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

  /// 本主体已登记 Push 设备(自助面,principal 取会话)
  Future<PushDevicesList200Response?> pushDevicesList({ Future<void>? abortTrigger, }) async {
    final response = await pushDevicesListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PushDevicesList200Response',) as PushDevicesList200Response;

    }
    return null;
  }
}
