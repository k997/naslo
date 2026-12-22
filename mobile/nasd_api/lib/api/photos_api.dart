//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class PhotosApi {
  PhotosApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 把照片加入相册
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosAlbumAssetMutationRequest] photosAlbumAssetMutationRequest (required):
  Future<Response> photosAlbumAssetsAddWithHttpInfo(String id, PhotosAlbumAssetMutationRequest photosAlbumAssetMutationRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/albums/{id}/assets'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = photosAlbumAssetMutationRequest;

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

  /// 把照片加入相册
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosAlbumAssetMutationRequest] photosAlbumAssetMutationRequest (required):
  Future<PhotosAlbumAssetMutationResponse?> photosAlbumAssetsAdd(String id, PhotosAlbumAssetMutationRequest photosAlbumAssetMutationRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosAlbumAssetsAddWithHttpInfo(id, photosAlbumAssetMutationRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosAlbumAssetMutationResponse',) as PhotosAlbumAssetMutationResponse;

    }
    return null;
  }

  /// 从相册移除照片
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosAlbumAssetMutationRequest] photosAlbumAssetMutationRequest (required):
  Future<Response> photosAlbumAssetsRemoveWithHttpInfo(String id, PhotosAlbumAssetMutationRequest photosAlbumAssetMutationRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/albums/{id}/assets'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = photosAlbumAssetMutationRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>['application/json'];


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

  /// 从相册移除照片
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosAlbumAssetMutationRequest] photosAlbumAssetMutationRequest (required):
  Future<PhotosAlbumAssetMutationResponse?> photosAlbumAssetsRemove(String id, PhotosAlbumAssetMutationRequest photosAlbumAssetMutationRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosAlbumAssetsRemoveWithHttpInfo(id, photosAlbumAssetMutationRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosAlbumAssetMutationResponse',) as PhotosAlbumAssetMutationResponse;

    }
    return null;
  }

  /// 建相册
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [PhotosAlbumCreateRequest] photosAlbumCreateRequest (required):
  Future<Response> photosAlbumCreateWithHttpInfo(PhotosAlbumCreateRequest photosAlbumCreateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/albums';

    // ignore: prefer_final_locals
    Object? postBody = photosAlbumCreateRequest;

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

  /// 建相册
  ///
  /// Parameters:
  ///
  /// * [PhotosAlbumCreateRequest] photosAlbumCreateRequest (required):
  Future<PhotosAlbumView?> photosAlbumCreate(PhotosAlbumCreateRequest photosAlbumCreateRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosAlbumCreateWithHttpInfo(photosAlbumCreateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosAlbumView',) as PhotosAlbumView;

    }
    return null;
  }

  /// 删相册
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> photosAlbumDeleteWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/albums/{id}'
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

  /// 删相册
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<void> photosAlbumDelete(String id, { Future<void>? abortTrigger, }) async {
    final response = await photosAlbumDeleteWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 相册详情
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> photosAlbumGetWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/albums/{id}'
      .replaceAll('{id}', id);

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

  /// 相册详情
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<PhotosAlbumView?> photosAlbumGet(String id, { Future<void>? abortTrigger, }) async {
    final response = await photosAlbumGetWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosAlbumView',) as PhotosAlbumView;

    }
    return null;
  }

  /// 改相册(两字段至少其一,否则 422)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosAlbumPatchRequest] photosAlbumPatchRequest (required):
  Future<Response> photosAlbumPatchWithHttpInfo(String id, PhotosAlbumPatchRequest photosAlbumPatchRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/albums/{id}'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = photosAlbumPatchRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>['application/json'];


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

  /// 改相册(两字段至少其一,否则 422)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosAlbumPatchRequest] photosAlbumPatchRequest (required):
  Future<PhotosAlbumView?> photosAlbumPatch(String id, PhotosAlbumPatchRequest photosAlbumPatchRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosAlbumPatchWithHttpInfo(id, photosAlbumPatchRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosAlbumView',) as PhotosAlbumView;

    }
    return null;
  }

  /// 分享相册给 Naslo 用户(角色仅 editor 或 viewer)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosAlbumShareRequest] photosAlbumShareRequest (required):
  Future<Response> photosAlbumShareWithHttpInfo(String id, PhotosAlbumShareRequest photosAlbumShareRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/albums/{id}/users'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = photosAlbumShareRequest;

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

  /// 分享相册给 Naslo 用户(角色仅 editor 或 viewer)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosAlbumShareRequest] photosAlbumShareRequest (required):
  Future<PhotosAlbumShareResponse?> photosAlbumShare(String id, PhotosAlbumShareRequest photosAlbumShareRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosAlbumShareWithHttpInfo(id, photosAlbumShareRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosAlbumShareResponse',) as PhotosAlbumShareResponse;

    }
    return null;
  }

  /// 列出可共享的 Naslo 用户(仅相册 owner)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> photosAlbumShareUsersWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/albums/{id}/share-users'
      .replaceAll('{id}', id);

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

  /// 列出可共享的 Naslo 用户(仅相册 owner)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<PhotosAlbumShareUsers200Response?> photosAlbumShareUsers(String id, { Future<void>? abortTrigger, }) async {
    final response = await photosAlbumShareUsersWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosAlbumShareUsers200Response',) as PhotosAlbumShareUsers200Response;

    }
    return null;
  }

  /// 取消 Naslo 用户的相册共享
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [String] userId (required):
  ///   Naslo principal UID
  Future<Response> photosAlbumUnshareWithHttpInfo(String id, String userId, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/albums/{id}/users/{userId}'
      .replaceAll('{id}', id)
      .replaceAll('{userId}', userId);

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

  /// 取消 Naslo 用户的相册共享
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [String] userId (required):
  ///   Naslo principal UID
  Future<PhotosAlbumShareResponse?> photosAlbumUnshare(String id, String userId, { Future<void>? abortTrigger, }) async {
    final response = await photosAlbumUnshareWithHttpInfo(id, userId, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosAlbumShareResponse',) as PhotosAlbumShareResponse;

    }
    return null;
  }

  /// 相册列表
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> photosAlbumsListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/albums';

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

  /// 相册列表
  Future<PhotosAlbumsList200Response?> photosAlbumsList({ Future<void>? abortTrigger, }) async {
    final response = await photosAlbumsListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosAlbumsList200Response',) as PhotosAlbumsList200Response;

    }
    return null;
  }

  /// 资产详情
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> photosAssetGetWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/assets/{id}'
      .replaceAll('{id}', id);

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

  /// 资产详情
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<PhotosAssetView?> photosAssetGet(String id, { Future<void>? abortTrigger, }) async {
    final response = await photosAssetGetWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosAssetView',) as PhotosAssetView;

    }
    return null;
  }

  /// 单资产写(§6.13 收藏/归档/描述;上游 200 应答更新后完整资产,客户端直接 patch)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosAssetUpdate] photosAssetUpdate (required):
  Future<Response> photosAssetUpdateWithHttpInfo(String id, PhotosAssetUpdate photosAssetUpdate, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/assets/{id}'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = photosAssetUpdate;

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

  /// 单资产写(§6.13 收藏/归档/描述;上游 200 应答更新后完整资产,客户端直接 patch)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosAssetUpdate] photosAssetUpdate (required):
  Future<PhotosAssetView?> photosAssetUpdate(String id, PhotosAssetUpdate photosAssetUpdate, { Future<void>? abortTrigger, }) async {
    final response = await photosAssetUpdateWithHttpInfo(id, photosAssetUpdate, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosAssetView',) as PhotosAssetView;

    }
    return null;
  }

  /// 删除入回收站(§6.10/§6.13 上游 DELETE /assets force=false 面;永久清除是 trash/empty 动词)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [PhotosAssetsTrashRequest] photosAssetsTrashRequest (required):
  Future<Response> photosAssetsTrashWithHttpInfo(PhotosAssetsTrashRequest photosAssetsTrashRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/assets';

    // ignore: prefer_final_locals
    Object? postBody = photosAssetsTrashRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>['application/json'];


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

  /// 删除入回收站(§6.10/§6.13 上游 DELETE /assets force=false 面;永久清除是 trash/empty 动词)
  ///
  /// Parameters:
  ///
  /// * [PhotosAssetsTrashRequest] photosAssetsTrashRequest (required):
  Future<void> photosAssetsTrash(PhotosAssetsTrashRequest photosAssetsTrashRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosAssetsTrashWithHttpInfo(photosAssetsTrashRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 批量资产写(§6.13 收藏/归档;上游 PUT /assets 204 面,状态由读回/过滤词观察)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [PhotosAssetsUpdateRequest] photosAssetsUpdateRequest (required):
  Future<Response> photosAssetsUpdateWithHttpInfo(PhotosAssetsUpdateRequest photosAssetsUpdateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/assets';

    // ignore: prefer_final_locals
    Object? postBody = photosAssetsUpdateRequest;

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

  /// 批量资产写(§6.13 收藏/归档;上游 PUT /assets 204 面,状态由读回/过滤词观察)
  ///
  /// Parameters:
  ///
  /// * [PhotosAssetsUpdateRequest] photosAssetsUpdateRequest (required):
  Future<void> photosAssetsUpdate(PhotosAssetsUpdateRequest photosAssetsUpdateRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosAssetsUpdateWithHttpInfo(photosAssetsUpdateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 相册库列表
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> photosLibrariesListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/libraries';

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

  /// 相册库列表
  Future<PhotosLibrariesList200Response?> photosLibrariesList({ Future<void>? abortTrigger, }) async {
    final response = await photosLibrariesListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosLibrariesList200Response',) as PhotosLibrariesList200Response;

    }
    return null;
  }

  /// 建相册库(相册应用管理权门)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [PhotosLibraryCreateRequest] photosLibraryCreateRequest (required):
  Future<Response> photosLibraryCreateWithHttpInfo(PhotosLibraryCreateRequest photosLibraryCreateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/libraries';

    // ignore: prefer_final_locals
    Object? postBody = photosLibraryCreateRequest;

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

  /// 建相册库(相册应用管理权门)
  ///
  /// Parameters:
  ///
  /// * [PhotosLibraryCreateRequest] photosLibraryCreateRequest (required):
  Future<PhotosLibraryView?> photosLibraryCreate(PhotosLibraryCreateRequest photosLibraryCreateRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosLibraryCreateWithHttpInfo(photosLibraryCreateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosLibraryView',) as PhotosLibraryView;

    }
    return null;
  }

  /// 删库(管理权门)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> photosLibraryDeleteWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/libraries/{id}'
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

  /// 删库(管理权门)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<void> photosLibraryDelete(String id, { Future<void>? abortTrigger, }) async {
    final response = await photosLibraryDeleteWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 改库配置(管理权门)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosLibraryUpdateRequest] photosLibraryUpdateRequest (required):
  Future<Response> photosLibraryPatchWithHttpInfo(String id, PhotosLibraryUpdateRequest photosLibraryUpdateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/libraries/{id}'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = photosLibraryUpdateRequest;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    const contentTypes = <String>['application/json'];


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

  /// 改库配置(管理权门)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [PhotosLibraryUpdateRequest] photosLibraryUpdateRequest (required):
  Future<PhotosLibraryView?> photosLibraryPatch(String id, PhotosLibraryUpdateRequest photosLibraryUpdateRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosLibraryPatchWithHttpInfo(id, photosLibraryUpdateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosLibraryView',) as PhotosLibraryView;

    }
    return null;
  }

  /// 提交图库扫描并返回受理状态(管理权门)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> photosLibraryScanWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/libraries/{id}/scan'
      .replaceAll('{id}', id);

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

  /// 提交图库扫描并返回受理状态(管理权门)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<PhotosScanState?> photosLibraryScan(String id, { Future<void>? abortTrigger, }) async {
    final response = await photosLibraryScanWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosScanState',) as PhotosScanState;

    }
    return null;
  }

  /// 地图标记
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> photosMapWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/map';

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

  /// 地图标记
  Future<PhotosMap200Response?> photosMap({ Future<void>? abortTrigger, }) async {
    final response = await photosMapWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosMap200Response',) as PhotosMap200Response;

    }
    return null;
  }

  /// 回忆聚合
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> photosMemoriesWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/memories';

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

  /// 回忆聚合
  Future<PhotosMemories200Response?> photosMemories({ Future<void>? abortTrigger, }) async {
    final response = await photosMemoriesWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosMemories200Response',) as PhotosMemories200Response;

    }
    return null;
  }

  /// 原图字节流
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> photosOriginalWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/assets/{id}/original'
      .replaceAll('{id}', id);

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

  /// 原图字节流
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MultipartFile?> photosOriginal(String id, { Future<void>? abortTrigger, }) async {
    final response = await photosOriginalWithHttpInfo(id, abortTrigger: abortTrigger,);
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

  /// 人物列表
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> photosPeopleListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/people';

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

  /// 人物列表
  Future<PhotosPeopleList200Response?> photosPeopleList({ Future<void>? abortTrigger, }) async {
    final response = await photosPeopleListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosPeopleList200Response',) as PhotosPeopleList200Response;

    }
    return null;
  }

  /// 单个人物
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> photosPersonGetWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/people/{id}'
      .replaceAll('{id}', id);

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

  /// 单个人物
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<PhotosPersonView?> photosPersonGet(String id, { Future<void>? abortTrigger, }) async {
    final response = await photosPersonGetWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosPersonView',) as PhotosPersonView;

    }
    return null;
  }

  /// 搜索(语义/结构化;至少一个条件)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [PhotosSearchRequest] photosSearchRequest (required):
  Future<Response> photosSearchWithHttpInfo(PhotosSearchRequest photosSearchRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/search';

    // ignore: prefer_final_locals
    Object? postBody = photosSearchRequest;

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

  /// 搜索(语义/结构化;至少一个条件)
  ///
  /// Parameters:
  ///
  /// * [PhotosSearchRequest] photosSearchRequest (required):
  Future<PhotosSearch200Response?> photosSearch(PhotosSearchRequest photosSearchRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosSearchWithHttpInfo(photosSearchRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosSearch200Response',) as PhotosSearch200Response;

    }
    return null;
  }

  /// 缩略图(size=thumbnail|preview,缺省 thumbnail;流式)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [String] size:
  Future<Response> photosThumbnailWithHttpInfo(String id, { String? size, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/assets/{id}/thumbnail'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (size != null) {
      queryParams.addAll(_queryParams('', 'size', size));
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

  /// 缩略图(size=thumbnail|preview,缺省 thumbnail;流式)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [String] size:
  Future<MultipartFile?> photosThumbnail(String id, { String? size, Future<void>? abortTrigger, }) async {
    final response = await photosThumbnailWithHttpInfo(id, size: size, abortTrigger: abortTrigger,);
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

  /// 一个时间桶的资产(timeBucket 必填;§6.13 过滤词同 buckets,naslo-6xx.18 起下推)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] timeBucket (required):
  ///
  /// * [String] favorite:
  ///
  /// * [String] trashed:
  ///
  /// * [String] archived:
  ///
  /// * [String] personId:
  ///
  /// * [String] albumId:
  ///
  /// * [String] order:
  Future<Response> photosTimelineBucketWithHttpInfo(String timeBucket, { String? favorite, String? trashed, String? archived, String? personId, String? albumId, String? order, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/timeline/bucket';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'timeBucket', timeBucket));
    if (favorite != null) {
      queryParams.addAll(_queryParams('', 'favorite', favorite));
    }
    if (trashed != null) {
      queryParams.addAll(_queryParams('', 'trashed', trashed));
    }
    if (archived != null) {
      queryParams.addAll(_queryParams('', 'archived', archived));
    }
    if (personId != null) {
      queryParams.addAll(_queryParams('', 'personId', personId));
    }
    if (albumId != null) {
      queryParams.addAll(_queryParams('', 'albumId', albumId));
    }
    if (order != null) {
      queryParams.addAll(_queryParams('', 'order', order));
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

  /// 一个时间桶的资产(timeBucket 必填;§6.13 过滤词同 buckets,naslo-6xx.18 起下推)
  ///
  /// Parameters:
  ///
  /// * [String] timeBucket (required):
  ///
  /// * [String] favorite:
  ///
  /// * [String] trashed:
  ///
  /// * [String] archived:
  ///
  /// * [String] personId:
  ///
  /// * [String] albumId:
  ///
  /// * [String] order:
  Future<PhotosTimelineBucketView?> photosTimelineBucket(String timeBucket, { String? favorite, String? trashed, String? archived, String? personId, String? albumId, String? order, Future<void>? abortTrigger, }) async {
    final response = await photosTimelineBucketWithHttpInfo(timeBucket, favorite: favorite, trashed: trashed, archived: archived, personId: personId, albumId: albumId, order: order, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosTimelineBucketView',) as PhotosTimelineBucketView;

    }
    return null;
  }

  /// 时间线桶聚合(§6.13 Favorites/Trash/归档视图过滤词,naslo-6xx.18 起下推)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] favorite:
  ///
  /// * [String] trashed:
  ///
  /// * [String] archived:
  ///
  /// * [String] personId:
  ///
  /// * [String] albumId:
  ///
  /// * [String] order:
  Future<Response> photosTimelineBucketsWithHttpInfo({ String? favorite, String? trashed, String? archived, String? personId, String? albumId, String? order, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/timeline/buckets';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (favorite != null) {
      queryParams.addAll(_queryParams('', 'favorite', favorite));
    }
    if (trashed != null) {
      queryParams.addAll(_queryParams('', 'trashed', trashed));
    }
    if (archived != null) {
      queryParams.addAll(_queryParams('', 'archived', archived));
    }
    if (personId != null) {
      queryParams.addAll(_queryParams('', 'personId', personId));
    }
    if (albumId != null) {
      queryParams.addAll(_queryParams('', 'albumId', albumId));
    }
    if (order != null) {
      queryParams.addAll(_queryParams('', 'order', order));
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

  /// 时间线桶聚合(§6.13 Favorites/Trash/归档视图过滤词,naslo-6xx.18 起下推)
  ///
  /// Parameters:
  ///
  /// * [String] favorite:
  ///
  /// * [String] trashed:
  ///
  /// * [String] archived:
  ///
  /// * [String] personId:
  ///
  /// * [String] albumId:
  ///
  /// * [String] order:
  Future<PhotosTimelineBuckets200Response?> photosTimelineBuckets({ String? favorite, String? trashed, String? archived, String? personId, String? albumId, String? order, Future<void>? abortTrigger, }) async {
    final response = await photosTimelineBucketsWithHttpInfo(favorite: favorite, trashed: trashed, archived: archived, personId: personId, albumId: albumId, order: order, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosTimelineBuckets200Response',) as PhotosTimelineBuckets200Response;

    }
    return null;
  }

  /// 清空回收站
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> photosTrashEmptyWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/trash/empty';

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

  /// 清空回收站
  Future<void> photosTrashEmpty({ Future<void>? abortTrigger, }) async {
    final response = await photosTrashEmptyWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 回收站恢复(assetIds 至少一项)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [PhotosTrashRestoreRequest] photosTrashRestoreRequest (required):
  Future<Response> photosTrashRestoreWithHttpInfo(PhotosTrashRestoreRequest photosTrashRestoreRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/trash/restore';

    // ignore: prefer_final_locals
    Object? postBody = photosTrashRestoreRequest;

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

  /// 回收站恢复(assetIds 至少一项)
  ///
  /// Parameters:
  ///
  /// * [PhotosTrashRestoreRequest] photosTrashRestoreRequest (required):
  Future<void> photosTrashRestore(PhotosTrashRestoreRequest photosTrashRestoreRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosTrashRestoreWithHttpInfo(photosTrashRestoreRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 上传资产(字节流直交后端面;元数据取查询参数 + X-Photos-Checksum 头)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] filename (required):
  ///
  /// * [MultipartFile] body (required):
  ///
  /// * [String] fileCreatedAt:
  ///
  /// * [String] fileModifiedAt:
  ///
  /// * [String] duration:
  ///
  /// * [String] isFavorite:
  ///   \"true\" 时收藏
  ///
  /// * [String] xPhotosChecksum:
  ///   SHA-1 hex(40 位)
  Future<Response> photosUploadWithHttpInfo(String filename, MultipartFile body, { String? fileCreatedAt, String? fileModifiedAt, String? duration, String? isFavorite, String? xPhotosChecksum, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/uploads';

    // ignore: prefer_final_locals
    Object? postBody = body;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'filename', filename));
    if (fileCreatedAt != null) {
      queryParams.addAll(_queryParams('', 'fileCreatedAt', fileCreatedAt));
    }
    if (fileModifiedAt != null) {
      queryParams.addAll(_queryParams('', 'fileModifiedAt', fileModifiedAt));
    }
    if (duration != null) {
      queryParams.addAll(_queryParams('', 'duration', duration));
    }
    if (isFavorite != null) {
      queryParams.addAll(_queryParams('', 'isFavorite', isFavorite));
    }

    if (xPhotosChecksum != null) {
      headerParams[r'X-Photos-Checksum'] = parameterToString(xPhotosChecksum);
    }

    const contentTypes = <String>['application/octet-stream'];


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

  /// 上传资产(字节流直交后端面;元数据取查询参数 + X-Photos-Checksum 头)
  ///
  /// Parameters:
  ///
  /// * [String] filename (required):
  ///
  /// * [MultipartFile] body (required):
  ///
  /// * [String] fileCreatedAt:
  ///
  /// * [String] fileModifiedAt:
  ///
  /// * [String] duration:
  ///
  /// * [String] isFavorite:
  ///   \"true\" 时收藏
  ///
  /// * [String] xPhotosChecksum:
  ///   SHA-1 hex(40 位)
  Future<PhotosUploadResult?> photosUpload(String filename, MultipartFile body, { String? fileCreatedAt, String? fileModifiedAt, String? duration, String? isFavorite, String? xPhotosChecksum, Future<void>? abortTrigger, }) async {
    final response = await photosUploadWithHttpInfo(filename, body, fileCreatedAt: fileCreatedAt, fileModifiedAt: fileModifiedAt, duration: duration, isFavorite: isFavorite, xPhotosChecksum: xPhotosChecksum, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosUploadResult',) as PhotosUploadResult;

    }
    return null;
  }

  /// 上传前批量去重检查(客户端算 SHA-1,server 转发检查)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [PhotosUploadCheckRequest] photosUploadCheckRequest (required):
  Future<Response> photosUploadCheckWithHttpInfo(PhotosUploadCheckRequest photosUploadCheckRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/uploads/check';

    // ignore: prefer_final_locals
    Object? postBody = photosUploadCheckRequest;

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

  /// 上传前批量去重检查(客户端算 SHA-1,server 转发检查)
  ///
  /// Parameters:
  ///
  /// * [PhotosUploadCheckRequest] photosUploadCheckRequest (required):
  Future<PhotosUploadCheckResult?> photosUploadCheck(PhotosUploadCheckRequest photosUploadCheckRequest, { Future<void>? abortTrigger, }) async {
    final response = await photosUploadCheckWithHttpInfo(photosUploadCheckRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'PhotosUploadCheckResult',) as PhotosUploadCheckResult;

    }
    return null;
  }

  /// 视频字节流
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> photosVideoWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/photos/assets/{id}/video'
      .replaceAll('{id}', id);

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

  /// 视频字节流
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MultipartFile?> photosVideo(String id, { Future<void>? abortTrigger, }) async {
    final response = await photosVideoWithHttpInfo(id, abortTrigger: abortTrigger,);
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
}
