//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class UploadsApi {
  UploadsApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// tus 创建会话(Upload-Metadata 携带 rootId/path/sha256)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] tusResumable (required):
  ///
  /// * [int] uploadLength (required):
  ///
  /// * [String] uploadMetadata (required):
  ///   base64 编码的逗号分隔键值;必含 rootId、path、sha256
  Future<Response> tusUploadCreateWithHttpInfo(String tusResumable, int uploadLength, String uploadMetadata, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/uploads/';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'Tus-Resumable'] = parameterToString(tusResumable);
    headerParams[r'Upload-Length'] = parameterToString(uploadLength);
    headerParams[r'Upload-Metadata'] = parameterToString(uploadMetadata);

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

  /// tus 创建会话(Upload-Metadata 携带 rootId/path/sha256)
  ///
  /// Parameters:
  ///
  /// * [String] tusResumable (required):
  ///
  /// * [int] uploadLength (required):
  ///
  /// * [String] uploadMetadata (required):
  ///   base64 编码的逗号分隔键值;必含 rootId、path、sha256
  Future<void> tusUploadCreate(String tusResumable, int uploadLength, String uploadMetadata, { Future<void>? abortTrigger, }) async {
    final response = await tusUploadCreateWithHttpInfo(tusResumable, uploadLength, uploadMetadata, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// tus v1 协议能力发现
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> tusUploadDiscoveryWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/uploads/';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'OPTIONS',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// tus v1 协议能力发现
  Future<void> tusUploadDiscovery({ Future<void>? abortTrigger, }) async {
    final response = await tusUploadDiscoveryWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// tus 读取服务端确认的 offset 与声明长度
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] tusResumable (required):
  Future<Response> tusUploadHeadWithHttpInfo(String uid, String tusResumable, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/uploads/{uid}'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'Tus-Resumable'] = parameterToString(tusResumable);

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'HEAD',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// tus 读取服务端确认的 offset 与声明长度
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] tusResumable (required):
  Future<void> tusUploadHead(String uid, String tusResumable, { Future<void>? abortTrigger, }) async {
    final response = await tusUploadHeadWithHttpInfo(uid, tusResumable, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// tus 追加分块;最后一块在同一请求中校验并发布
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] tusResumable (required):
  ///
  /// * [int] uploadOffset (required):
  ///   必须匹配服务端 frontier
  ///
  /// * [MultipartFile] body (required):
  Future<Response> tusUploadPatchWithHttpInfo(String uid, String tusResumable, int uploadOffset, MultipartFile body, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/uploads/{uid}'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = body;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'Tus-Resumable'] = parameterToString(tusResumable);
    headerParams[r'Upload-Offset'] = parameterToString(uploadOffset);

    const contentTypes = <String>['application/offset+octet-stream'];


    return apiClient.invokeAPI(
      path,
      'PATCH',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// tus 追加分块;最后一块在同一请求中校验并发布
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] tusResumable (required):
  ///
  /// * [int] uploadOffset (required):
  ///   必须匹配服务端 frontier
  ///
  /// * [MultipartFile] body (required):
  Future<void> tusUploadPatch(String uid, String tusResumable, int uploadOffset, MultipartFile body, { Future<void>? abortTrigger, }) async {
    final response = await tusUploadPatchWithHttpInfo(uid, tusResumable, uploadOffset, body, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// tus 上传资源协议能力发现
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> tusUploadResourceDiscoveryWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/uploads/{uid}'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>[];


    return apiClient.invokeAPI(
      path,
      'OPTIONS',
      queryParams,
      postBody,
      headerParams,
      formParams,
      contentTypes.isEmpty ? null : contentTypes.first,
      abortTrigger: abortTrigger,
    );
  }

  /// tus 上传资源协议能力发现
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<void> tusUploadResourceDiscovery(String uid, { Future<void>? abortTrigger, }) async {
    final response = await tusUploadResourceDiscoveryWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// tus termination 终止会话并释放配额预留
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] tusResumable (required):
  Future<Response> tusUploadTerminateWithHttpInfo(String uid, String tusResumable, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/uploads/{uid}'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'Tus-Resumable'] = parameterToString(tusResumable);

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

  /// tus termination 终止会话并释放配额预留
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] tusResumable (required):
  Future<void> tusUploadTerminate(String uid, String tusResumable, { Future<void>? abortTrigger, }) async {
    final response = await tusUploadTerminateWithHttpInfo(uid, tusResumable, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 显式裁决 COMMIT_UNCERTAIN(decision=CONFIRM|ABANDON;重复 CONFIRM 对已提交会话幂等)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [UploadAdjudicateRequest] uploadAdjudicateRequest (required):
  Future<Response> uploadAdjudicateWithHttpInfo(String uid, UploadAdjudicateRequest uploadAdjudicateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/uploads/{uid}/adjudicate'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody = uploadAdjudicateRequest;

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

  /// 显式裁决 COMMIT_UNCERTAIN(decision=CONFIRM|ABANDON;重复 CONFIRM 对已提交会话幂等)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [UploadAdjudicateRequest] uploadAdjudicateRequest (required):
  Future<UploadSessionView?> uploadAdjudicate(String uid, UploadAdjudicateRequest uploadAdjudicateRequest, { Future<void>? abortTrigger, }) async {
    final response = await uploadAdjudicateWithHttpInfo(uid, uploadAdjudicateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'UploadSessionView',) as UploadSessionView;

    }
    return null;
  }
}
