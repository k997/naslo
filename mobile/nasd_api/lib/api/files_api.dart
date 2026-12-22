//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class FilesApi {
  FilesApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 按 objectToken 冻结选择并异步生成 zip 或 tar.gz(逐成员授权;输出为下载或保存到 Storage)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesArchiveCreateRequest] filesArchiveCreateRequest (required):
  Future<Response> filesArchiveCreateWithHttpInfo(FilesArchiveCreateRequest filesArchiveCreateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/archive-create';

    // ignore: prefer_final_locals
    Object? postBody = filesArchiveCreateRequest;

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

  /// 按 objectToken 冻结选择并异步生成 zip 或 tar.gz(逐成员授权;输出为下载或保存到 Storage)
  ///
  /// Parameters:
  ///
  /// * [FilesArchiveCreateRequest] filesArchiveCreateRequest (required):
  Future<FilesArchiveSubmission?> filesArchiveCreate(FilesArchiveCreateRequest filesArchiveCreateRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesArchiveCreateWithHttpInfo(filesArchiveCreateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesArchiveSubmission',) as FilesArchiveSubmission;

    }
    return null;
  }

  /// GET 下载不可变归档;同一路由支持 HEAD 查询进度与结果头(无需读取归档体)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] range:
  ///   单段 byte range;多个范围拒绝,无效或越界范围返回 416
  ///
  /// * [String] ifRange:
  ///   仅与当前强 ETag 完全相等时应用 Range,否则返回完整归档
  ///
  /// * [String] ifMatch:
  ///   强 ETag 前置条件;不匹配返回 412
  Future<Response> filesArchiveDownloadWithHttpInfo(String uid, { String? range, String? ifRange, String? ifMatch, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/archives/{uid}'
      .replaceAll('{uid}', uid);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (range != null) {
      headerParams[r'Range'] = parameterToString(range);
    }
    if (ifRange != null) {
      headerParams[r'If-Range'] = parameterToString(ifRange);
    }
    if (ifMatch != null) {
      headerParams[r'If-Match'] = parameterToString(ifMatch);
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

  /// GET 下载不可变归档;同一路由支持 HEAD 查询进度与结果头(无需读取归档体)
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  ///
  /// * [String] range:
  ///   单段 byte range;多个范围拒绝,无效或越界范围返回 416
  ///
  /// * [String] ifRange:
  ///   仅与当前强 ETag 完全相等时应用 Range,否则返回完整归档
  ///
  /// * [String] ifMatch:
  ///   强 ETag 前置条件;不匹配返回 412
  Future<MultipartFile?> filesArchiveDownload(String uid, { String? range, String? ifRange, String? ifMatch, Future<void>? abortTrigger, }) async {
    final response = await filesArchiveDownloadWithHttpInfo(uid, range: range, ifRange: ifRange, ifMatch: ifMatch, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MultipartFile',) as MultipartFile;

    }
    return null;
  }

  /// 触发 interrupted 归档的领域级重新观察/结算(证据齐→结算;证据不完整→重排续做;观察不可证→typed 拒绝,行保持 interrupted)
  ///
  /// 无请求体的证据型动作(重放零新效果,仅 interrupted 行可被作用);终态行的 DEPENDENCY_BLOCKED 拒绝携带实际状态词,调用方据此区分「恢复已结算」与「别的终态先落」。
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<Response> filesArchiveRecoverWithHttpInfo(String uid, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/archives/{uid}/recover'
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

  /// 触发 interrupted 归档的领域级重新观察/结算(证据齐→结算;证据不完整→重排续做;观察不可证→typed 拒绝,行保持 interrupted)
  ///
  /// 无请求体的证据型动作(重放零新效果,仅 interrupted 行可被作用);终态行的 DEPENDENCY_BLOCKED 拒绝携带实际状态词,调用方据此区分「恢复已结算」与「别的终态先落」。
  ///
  /// Parameters:
  ///
  /// * [String] uid (required):
  Future<FilesArchiveSubmission?> filesArchiveRecover(String uid, { Future<void>? abortTrigger, }) async {
    final response = await filesArchiveRecoverWithHttpInfo(uid, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesArchiveSubmission',) as FilesArchiveSubmission;

    }
    return null;
  }

  /// 多选批操作(必带 Idempotency-Key;逐 item 报告成功/失败/不确定,部分失败不是整体成功;files.delete 批 DANGEROUS 待 confirm)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [FilesBatchRequest] filesBatchRequest (required):
  Future<Response> filesBatchWithHttpInfo(String idempotencyKey, FilesBatchRequest filesBatchRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/batch';

    // ignore: prefer_final_locals
    Object? postBody = filesBatchRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    headerParams[r'Idempotency-Key'] = parameterToString(idempotencyKey);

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

  /// 多选批操作(必带 Idempotency-Key;逐 item 报告成功/失败/不确定,部分失败不是整体成功;files.delete 批 DANGEROUS 待 confirm)
  ///
  /// Parameters:
  ///
  /// * [String] idempotencyKey (required):
  ///   幂等键(缺席 428;同 key 语义同请求重放已录结局,异请求 409 IDEMPOTENCY_KEY_REUSED)
  ///
  /// * [FilesBatchRequest] filesBatchRequest (required):
  Future<OperationView?> filesBatch(String idempotencyKey, FilesBatchRequest filesBatchRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesBatchWithHttpInfo(idempotencyKey, filesBatchRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OperationView',) as OperationView;

    }
    return null;
  }

  /// 复制文件或目录树(files.copy Operation 答 202:staging + digest 校验 + 原子发布,目录树含空目录)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesMoveRequest] filesMoveRequest (required):
  Future<Response> filesCopyWithHttpInfo(FilesMoveRequest filesMoveRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/copy';

    // ignore: prefer_final_locals
    Object? postBody = filesMoveRequest;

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

  /// 复制文件或目录树(files.copy Operation 答 202:staging + digest 校验 + 原子发布,目录树含空目录)
  ///
  /// Parameters:
  ///
  /// * [FilesMoveRequest] filesMoveRequest (required):
  Future<OperationView?> filesCopy(FilesMoveRequest filesMoveRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesCopyWithHttpInfo(filesMoveRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'OperationView',) as OperationView;

    }
    return null;
  }

  /// 新建空文件(O_CREAT|O_EXCL 原子语义;已存在 → 409 不截断;内容经 TUS 上传面写入)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesCreateRequest] filesCreateRequest (required):
  Future<Response> filesCreateWithHttpInfo(FilesCreateRequest filesCreateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/create';

    // ignore: prefer_final_locals
    Object? postBody = filesCreateRequest;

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

  /// 新建空文件(O_CREAT|O_EXCL 原子语义;已存在 → 409 不截断;内容经 TUS 上传面写入)
  ///
  /// Parameters:
  ///
  /// * [FilesCreateRequest] filesCreateRequest (required):
  Future<FilesWriteResult?> filesCreate(FilesCreateRequest filesCreateRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesCreateWithHttpInfo(filesCreateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesWriteResult',) as FilesWriteResult;

    }
    return null;
  }

  /// 单对象永久删除(直接删除;回收站是独立动词 files/trash/submit,两语义不混淆;符号链接删链不删目标)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesDeleteRequest] filesDeleteRequest (required):
  Future<Response> filesDeleteWithHttpInfo(FilesDeleteRequest filesDeleteRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/delete';

    // ignore: prefer_final_locals
    Object? postBody = filesDeleteRequest;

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

  /// 单对象永久删除(直接删除;回收站是独立动词 files/trash/submit,两语义不混淆;符号链接删链不删目标)
  ///
  /// Parameters:
  ///
  /// * [FilesDeleteRequest] filesDeleteRequest (required):
  Future<FilesWriteResult?> filesDelete(FilesDeleteRequest filesDeleteRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesDeleteWithHttpInfo(filesDeleteRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesWriteResult',) as FilesWriteResult;

    }
    return null;
  }

  /// 解压 zip 归档到授权目录范围(zip-slip/绝对路径/符号链接逃逸拒绝;超大/超深资源上限)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesExtractRequest] filesExtractRequest (required):
  Future<Response> filesExtractWithHttpInfo(FilesExtractRequest filesExtractRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/extract';

    // ignore: prefer_final_locals
    Object? postBody = filesExtractRequest;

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

  /// 解压 zip 归档到授权目录范围(zip-slip/绝对路径/符号链接逃逸拒绝;超大/超深资源上限)
  ///
  /// Parameters:
  ///
  /// * [FilesExtractRequest] filesExtractRequest (required):
  Future<FilesExtract200Response?> filesExtract(FilesExtractRequest filesExtractRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesExtractWithHttpInfo(filesExtractRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesExtract200Response',) as FilesExtract200Response;

    }
    return null;
  }

  /// 列目录(cursor 绑定目录代际;limit 1..500,缺省 100;服务端排序 sort/order naslo-nub6p——size/mtime 键 O(n) stat/页,续页词形逐字回传)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesListRequest] filesListRequest (required):
  Future<Response> filesListWithHttpInfo(FilesListRequest filesListRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/list';

    // ignore: prefer_final_locals
    Object? postBody = filesListRequest;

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

  /// 列目录(cursor 绑定目录代际;limit 1..500,缺省 100;服务端排序 sort/order naslo-nub6p——size/mtime 键 O(n) stat/页,续页词形逐字回传)
  ///
  /// Parameters:
  ///
  /// * [FilesListRequest] filesListRequest (required):
  Future<FilesListResponse?> filesList(FilesListRequest filesListRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesListWithHttpInfo(filesListRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesListResponse',) as FilesListResponse;

    }
    return null;
  }

  /// 新建文件夹(单层;父目录须存在;目标占用 → 409;UNCERTAIN 503 逐字透传)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesMkdirRequest] filesMkdirRequest (required):
  Future<Response> filesMkdirWithHttpInfo(FilesMkdirRequest filesMkdirRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/mkdir';

    // ignore: prefer_final_locals
    Object? postBody = filesMkdirRequest;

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

  /// 新建文件夹(单层;父目录须存在;目标占用 → 409;UNCERTAIN 503 逐字透传)
  ///
  /// Parameters:
  ///
  /// * [FilesMkdirRequest] filesMkdirRequest (required):
  Future<FilesWriteResult?> filesMkdir(FilesMkdirRequest filesMkdirRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesMkdirWithHttpInfo(filesMkdirRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesWriteResult',) as FilesWriteResult;

    }
    return null;
  }

  /// 移动(同根 = 同步 rename 握手答 200;跨根 = files.move Operation 答 202:先复制并校验,删源前重新核对)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesMoveRequest] filesMoveRequest (required):
  Future<Response> filesMoveWithHttpInfo(FilesMoveRequest filesMoveRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/move';

    // ignore: prefer_final_locals
    Object? postBody = filesMoveRequest;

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

  /// 移动(同根 = 同步 rename 握手答 200;跨根 = files.move Operation 答 202:先复制并校验,删源前重新核对)
  ///
  /// Parameters:
  ///
  /// * [FilesMoveRequest] filesMoveRequest (required):
  Future<FilesWriteResult?> filesMove(FilesMoveRequest filesMoveRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesMoveWithHttpInfo(filesMoveRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesWriteResult',) as FilesWriteResult;

    }
    return null;
  }

  /// 预览(逐请求 files.read 授权;按内容嗅探出图片/视频字节流或文本抽样,类型由内容决定不看文件名;预算门在首字节前,超限 typed 拒绝不截断冒充;响应 nosniff+inline)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesPreviewRequest] filesPreviewRequest (required):
  Future<Response> filesPreviewWithHttpInfo(FilesPreviewRequest filesPreviewRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/preview';

    // ignore: prefer_final_locals
    Object? postBody = filesPreviewRequest;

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

  /// 预览(逐请求 files.read 授权;按内容嗅探出图片/视频字节流或文本抽样,类型由内容决定不看文件名;预算门在首字节前,超限 typed 拒绝不截断冒充;响应 nosniff+inline)
  ///
  /// Parameters:
  ///
  /// * [FilesPreviewRequest] filesPreviewRequest (required):
  Future<MultipartFile?> filesPreview(FilesPreviewRequest filesPreviewRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesPreviewWithHttpInfo(filesPreviewRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MultipartFile',) as MultipartFile;

    }
    return null;
  }

  /// 预览/缩略图能力应答(静态;只过会话门,不指名对象;前端据此渲染入口,无能力不显示入口)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> filesPreviewCapabilitiesWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/preview/capabilities';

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

  /// 预览/缩略图能力应答(静态;只过会话门,不指名对象;前端据此渲染入口,无能力不显示入口)
  Future<FilesPreviewCapabilities?> filesPreviewCapabilities({ Future<void>? abortTrigger, }) async {
    final response = await filesPreviewCapabilitiesWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesPreviewCapabilities',) as FilesPreviewCapabilities;

    }
    return null;
  }

  /// 读文件内容(range 字段支持单段 Range;206/416;版本钉扎按打开句柄的 dev/ino/mtime/size)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesReadRequest] filesReadRequest (required):
  Future<Response> filesReadWithHttpInfo(FilesReadRequest filesReadRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/read';

    // ignore: prefer_final_locals
    Object? postBody = filesReadRequest;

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

  /// 读文件内容(range 字段支持单段 Range;206/416;版本钉扎按打开句柄的 dev/ino/mtime/size)
  ///
  /// Parameters:
  ///
  /// * [FilesReadRequest] filesReadRequest (required):
  Future<MultipartFile?> filesRead(FilesReadRequest filesReadRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesReadWithHttpInfo(filesReadRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MultipartFile',) as MultipartFile;

    }
    return null;
  }

  /// 同根重命名/移位(token 握手原子 no-replace;目标占用 → 409;objectToken 可选作缓存守卫,不符 → OBJECT_DRIFTED)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesRenameRequest] filesRenameRequest (required):
  Future<Response> filesRenameWithHttpInfo(FilesRenameRequest filesRenameRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/rename';

    // ignore: prefer_final_locals
    Object? postBody = filesRenameRequest;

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

  /// 同根重命名/移位(token 握手原子 no-replace;目标占用 → 409;objectToken 可选作缓存守卫,不符 → OBJECT_DRIFTED)
  ///
  /// Parameters:
  ///
  /// * [FilesRenameRequest] filesRenameRequest (required):
  Future<FilesWriteResult?> filesRename(FilesRenameRequest filesRenameRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesRenameWithHttpInfo(filesRenameRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesWriteResult',) as FilesWriteResult;

    }
    return null;
  }

  /// 当前主体有效授权覆盖的 Storage 集合(含父子嵌套标注;无任何 Storage 时空数组,诚实空态)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> filesRootsWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/roots';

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

  /// 当前主体有效授权覆盖的 Storage 集合(含父子嵌套标注;无任何 Storage 时空数组,诚实空态)
  Future<FilesRootsView?> filesRoots({ Future<void>? abortTrigger, }) async {
    final response = await filesRootsWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesRootsView',) as FilesRootsView;

    }
    return null;
  }

  /// 单条目详情(携带 objectToken 时按新鲜观察复验,漂移 410 OBJECT_DRIFTED)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesStatRequest] filesStatRequest (required):
  Future<Response> filesStatWithHttpInfo(FilesStatRequest filesStatRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/stat';

    // ignore: prefer_final_locals
    Object? postBody = filesStatRequest;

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

  /// 单条目详情(携带 objectToken 时按新鲜观察复验,漂移 410 OBJECT_DRIFTED)
  ///
  /// Parameters:
  ///
  /// * [FilesStatRequest] filesStatRequest (required):
  Future<FilesStatResponse?> filesStat(FilesStatRequest filesStatRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesStatWithHttpInfo(filesStatRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesStatResponse',) as FilesStatResponse;

    }
    return null;
  }

  /// 缩略图(逐请求 files.read 授权;png/jpeg/gif 源 → 服务端生成 PNG;生成失败 typed 透传(SERVER_BUSY/PAYLOAD_TOO_LARGE/UNSUPPORTED/TIMEOUT),绝不伪装占位图)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesPreviewRequest] filesPreviewRequest (required):
  Future<Response> filesThumbnailWithHttpInfo(FilesPreviewRequest filesPreviewRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/thumbnail';

    // ignore: prefer_final_locals
    Object? postBody = filesPreviewRequest;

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

  /// 缩略图(逐请求 files.read 授权;png/jpeg/gif 源 → 服务端生成 PNG;生成失败 typed 透传(SERVER_BUSY/PAYLOAD_TOO_LARGE/UNSUPPORTED/TIMEOUT),绝不伪装占位图)
  ///
  /// Parameters:
  ///
  /// * [FilesPreviewRequest] filesPreviewRequest (required):
  Future<MultipartFile?> filesThumbnail(FilesPreviewRequest filesPreviewRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesThumbnailWithHttpInfo(filesPreviewRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MultipartFile',) as MultipartFile;

    }
    return null;
  }

  /// 条件覆盖写——整体替换既有普通文件内容(轻量编辑的保存通道;新建对象内容仍走 TUS 上传面,发布绝不覆盖)
  ///
  /// objectToken 是版本前置条件(ifMatch):令牌引用的观察版本与生效前的 新鲜观察不符 → 409 RESOURCE_VERSION_CONFLICT,绝不替调用方覆盖; 缺省时为显式无条件替换。内容以内联 base64 走 JSON,预算 32 MiB (413 超出);授权与既有写动词同链(逐请求 files.write,域内判定)。 生效应答携带更新后对象的新版本证据(新 objectToken/强 ETag/RFC3339 mtime),与 stat/read 面同一词汇。替换沿目标根 staging 保留段写入、 fsync 后同 FS rename 原子替换;保存失败不触碰既有内容。
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [FilesUpdateRequest] filesUpdateRequest (required):
  Future<Response> filesUpdateWithHttpInfo(FilesUpdateRequest filesUpdateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/update';

    // ignore: prefer_final_locals
    Object? postBody = filesUpdateRequest;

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

  /// 条件覆盖写——整体替换既有普通文件内容(轻量编辑的保存通道;新建对象内容仍走 TUS 上传面,发布绝不覆盖)
  ///
  /// objectToken 是版本前置条件(ifMatch):令牌引用的观察版本与生效前的 新鲜观察不符 → 409 RESOURCE_VERSION_CONFLICT,绝不替调用方覆盖; 缺省时为显式无条件替换。内容以内联 base64 走 JSON,预算 32 MiB (413 超出);授权与既有写动词同链(逐请求 files.write,域内判定)。 生效应答携带更新后对象的新版本证据(新 objectToken/强 ETag/RFC3339 mtime),与 stat/read 面同一词汇。替换沿目标根 staging 保留段写入、 fsync 后同 FS rename 原子替换;保存失败不触碰既有内容。
  ///
  /// Parameters:
  ///
  /// * [FilesUpdateRequest] filesUpdateRequest (required):
  Future<FilesUpdateResult?> filesUpdate(FilesUpdateRequest filesUpdateRequest, { Future<void>? abortTrigger, }) async {
    final response = await filesUpdateWithHttpInfo(filesUpdateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'FilesUpdateResult',) as FilesUpdateResult;

    }
    return null;
  }

  /// 枚举指定空间下该主体有授权且已启用回收站的目录(35lga 票A:非管理员回收站 submit 的 folderUid 解析读面;会话门非角色门,admin 为全部有绑定空间;条目投影与 roots/{uid}/folders 同形)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] rootId (required):
  ///   Storage Space UID
  Future<Response> listTrashFoldersWithHttpInfo(String rootId, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/v1/files/trash/folders';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'rootId', rootId));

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

  /// 枚举指定空间下该主体有授权且已启用回收站的目录(35lga 票A:非管理员回收站 submit 的 folderUid 解析读面;会话门非角色门,admin 为全部有绑定空间;条目投影与 roots/{uid}/folders 同形)
  ///
  /// Parameters:
  ///
  /// * [String] rootId (required):
  ///   Storage Space UID
  Future<RootsFoldersList200Response?> listTrashFolders(String rootId, { Future<void>? abortTrigger, }) async {
    final response = await listTrashFoldersWithHttpInfo(rootId, abortTrigger: abortTrigger,);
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
}
