//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;


class MediaApi {
  MediaApi([ApiClient? apiClient]) : apiClient = apiClient ?? defaultApiClient;

  final ApiClient apiClient;

  /// 创建合集(上游管理动词,普通用户上游 403 typed 透传)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [MediaItemsCreateRequest] mediaItemsCreateRequest (required):
  Future<Response> mediaCollectionCreateWithHttpInfo(MediaItemsCreateRequest mediaItemsCreateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/collections';

    // ignore: prefer_final_locals
    Object? postBody = mediaItemsCreateRequest;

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

  /// 创建合集(上游管理动词,普通用户上游 403 typed 透传)
  ///
  /// Parameters:
  ///
  /// * [MediaItemsCreateRequest] mediaItemsCreateRequest (required):
  Future<MediaItemView?> mediaCollectionCreate(MediaItemsCreateRequest mediaItemsCreateRequest, { Future<void>? abortTrigger, }) async {
    final response = await mediaCollectionCreateWithHttpInfo(mediaItemsCreateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaItemView',) as MediaItemView;

    }
    return null;
  }

  /// 删除合集
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaCollectionDeleteWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/collections/{id}'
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

  /// 删除合集
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<void> mediaCollectionDelete(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaCollectionDeleteWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 合集增条目
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaItemsInput] mediaItemsInput (required):
  Future<Response> mediaCollectionItemsAddWithHttpInfo(String id, MediaItemsInput mediaItemsInput, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/collections/{id}/items'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = mediaItemsInput;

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

  /// 合集增条目
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaItemsInput] mediaItemsInput (required):
  Future<void> mediaCollectionItemsAdd(String id, MediaItemsInput mediaItemsInput, { Future<void>? abortTrigger, }) async {
    final response = await mediaCollectionItemsAddWithHttpInfo(id, mediaItemsInput, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 合集删条目
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaItemsInput] mediaItemsInput (required):
  Future<Response> mediaCollectionItemsRemoveWithHttpInfo(String id, MediaItemsInput mediaItemsInput, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/collections/{id}/items'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = mediaItemsInput;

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

  /// 合集删条目
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaItemsInput] mediaItemsInput (required):
  Future<void> mediaCollectionItemsRemove(String id, MediaItemsInput mediaItemsInput, { Future<void>? abortTrigger, }) async {
    final response = await mediaCollectionItemsRemoveWithHttpInfo(id, mediaItemsInput, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 下载出口(铸 ticket;上游 EnableContentDownloading 是真实执行点)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaDownloadWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/items/{id}/download'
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

  /// 下载出口(铸 ticket;上游 EnableContentDownloading 是真实执行点)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MediaDownloadPlan?> mediaDownload(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaDownloadWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaDownloadPlan',) as MediaDownloadPlan;

    }
    return null;
  }

  /// 剧集的集清单(上游 GET /Shows/{id}/Episodes;能力面缺席 typed 501)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [String] seasonId:
  ///   缺席 = 全季
  Future<Response> mediaEpisodesWithHttpInfo(String id, { String? seasonId, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/items/{id}/episodes'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (seasonId != null) {
      queryParams.addAll(_queryParams('', 'seasonId', seasonId));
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

  /// 剧集的集清单(上游 GET /Shows/{id}/Episodes;能力面缺席 typed 501)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [String] seasonId:
  ///   缺席 = 全季
  Future<MediaItemsPage?> mediaEpisodes(String id, { String? seasonId, Future<void>? abortTrigger, }) async {
    final response = await mediaEpisodesWithHttpInfo(id, seasonId: seasonId, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaItemsPage',) as MediaItemsPage;

    }
    return null;
  }

  /// 取消收藏
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaFavoriteClearWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/items/{id}/favorite'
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

  /// 取消收藏
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MediaFavoriteResponse?> mediaFavoriteClear(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaFavoriteClearWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaFavoriteResponse',) as MediaFavoriteResponse;

    }
    return null;
  }

  /// 标记收藏(用户内容权,不经管理权门)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaFavoriteSetWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/items/{id}/favorite'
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

  /// 标记收藏(用户内容权,不经管理权门)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MediaFavoriteResponse?> mediaFavoriteSet(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaFavoriteSetWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaFavoriteResponse',) as MediaFavoriteResponse;

    }
    return null;
  }

  /// Media Home 聚合(继续观看/最近添加以上游状态为事实来源)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> mediaHomeWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/home';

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

  /// Media Home 聚合(继续观看/最近添加以上游状态为事实来源)
  Future<MediaHomeView?> mediaHome({ Future<void>? abortTrigger, }) async {
    final response = await mediaHomeWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaHomeView',) as MediaHomeView;

    }
    return null;
  }

  /// 条目详情(含 streams 清单;列表面不携带)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaItemGetWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/items/{id}'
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

  /// 条目详情(含 streams 清单;列表面不携带)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MediaItemView?> mediaItemGet(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaItemGetWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaItemView',) as MediaItemView;

    }
    return null;
  }

  /// 条目列表(上游词汇查询参数;startIndex/limit 形状在本面校验)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] parentId:
  ///
  /// * [String] recursive:
  ///   \"true\" 时递归
  ///
  /// * [String] types:
  ///
  /// * [String] sortBy:
  ///
  /// * [String] sortOrder:
  ///
  /// * [int] startIndex:
  ///
  /// * [int] limit:
  ///
  /// * [String] searchTerm:
  ///
  /// * [List<String>] genre:
  ///
  /// * [List<String>] year:
  ///
  /// * [String] filters:
  Future<Response> mediaItemsWithHttpInfo({ String? parentId, String? recursive, String? types, String? sortBy, String? sortOrder, int? startIndex, int? limit, String? searchTerm, List<String>? genre, List<String>? year, String? filters, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/items';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (parentId != null) {
      queryParams.addAll(_queryParams('', 'parentId', parentId));
    }
    if (recursive != null) {
      queryParams.addAll(_queryParams('', 'recursive', recursive));
    }
    if (types != null) {
      queryParams.addAll(_queryParams('', 'types', types));
    }
    if (sortBy != null) {
      queryParams.addAll(_queryParams('', 'sortBy', sortBy));
    }
    if (sortOrder != null) {
      queryParams.addAll(_queryParams('', 'sortOrder', sortOrder));
    }
    if (startIndex != null) {
      queryParams.addAll(_queryParams('', 'startIndex', startIndex));
    }
    if (limit != null) {
      queryParams.addAll(_queryParams('', 'limit', limit));
    }
    if (searchTerm != null) {
      queryParams.addAll(_queryParams('', 'searchTerm', searchTerm));
    }
    if (genre != null) {
      queryParams.addAll(_queryParams('multi', 'genre', genre));
    }
    if (year != null) {
      queryParams.addAll(_queryParams('multi', 'year', year));
    }
    if (filters != null) {
      queryParams.addAll(_queryParams('', 'filters', filters));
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

  /// 条目列表(上游词汇查询参数;startIndex/limit 形状在本面校验)
  ///
  /// Parameters:
  ///
  /// * [String] parentId:
  ///
  /// * [String] recursive:
  ///   \"true\" 时递归
  ///
  /// * [String] types:
  ///
  /// * [String] sortBy:
  ///
  /// * [String] sortOrder:
  ///
  /// * [int] startIndex:
  ///
  /// * [int] limit:
  ///
  /// * [String] searchTerm:
  ///
  /// * [List<String>] genre:
  ///
  /// * [List<String>] year:
  ///
  /// * [String] filters:
  Future<MediaItemsPage?> mediaItems({ String? parentId, String? recursive, String? types, String? sortBy, String? sortOrder, int? startIndex, int? limit, String? searchTerm, List<String>? genre, List<String>? year, String? filters, Future<void>? abortTrigger, }) async {
    final response = await mediaItemsWithHttpInfo(parentId: parentId, recursive: recursive, types: types, sortBy: sortBy, sortOrder: sortOrder, startIndex: startIndex, limit: limit, searchTerm: searchTerm, genre: genre, year: year, filters: filters, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaItemsPage',) as MediaItemsPage;

    }
    return null;
  }

  /// 媒体库列表(绑定 + drift 观察;管理形态字段按主体裁剪——非管理主体的 mountPath/sharedFolders/allowedPrincipals 为空值,naslo-qom4 §11.1 可见集合)
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> mediaLibrariesListWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/libraries';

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

  /// 媒体库列表(绑定 + drift 观察;管理形态字段按主体裁剪——非管理主体的 mountPath/sharedFolders/allowedPrincipals 为空值,naslo-qom4 §11.1 可见集合)
  Future<MediaLibrariesList200Response?> mediaLibrariesList({ Future<void>? abortTrigger, }) async {
    final response = await mediaLibrariesListWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaLibrariesList200Response',) as MediaLibrariesList200Response;

    }
    return null;
  }

  /// 建库(媒体应用管理权门,先于形状门)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [MediaLibraryCreateRequest] mediaLibraryCreateRequest (required):
  Future<Response> mediaLibraryCreateWithHttpInfo(MediaLibraryCreateRequest mediaLibraryCreateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/libraries';

    // ignore: prefer_final_locals
    Object? postBody = mediaLibraryCreateRequest;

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

  /// 建库(媒体应用管理权门,先于形状门)
  ///
  /// Parameters:
  ///
  /// * [MediaLibraryCreateRequest] mediaLibraryCreateRequest (required):
  Future<MediaLibraryView?> mediaLibraryCreate(MediaLibraryCreateRequest mediaLibraryCreateRequest, { Future<void>? abortTrigger, }) async {
    final response = await mediaLibraryCreateWithHttpInfo(mediaLibraryCreateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaLibraryView',) as MediaLibraryView;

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
  Future<Response> mediaLibraryDeleteWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/libraries/{id}'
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
  Future<void> mediaLibraryDelete(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaLibraryDeleteWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 保存库 ACL(管理权门)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaLibraryPatchACLRequest] mediaLibraryPatchACLRequest (required):
  Future<Response> mediaLibraryPatchACLWithHttpInfo(String id, MediaLibraryPatchACLRequest mediaLibraryPatchACLRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/libraries/{id}'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = mediaLibraryPatchACLRequest;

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

  /// 保存库 ACL(管理权门)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaLibraryPatchACLRequest] mediaLibraryPatchACLRequest (required):
  Future<MediaLibraryView?> mediaLibraryPatchACL(String id, MediaLibraryPatchACLRequest mediaLibraryPatchACLRequest, { Future<void>? abortTrigger, }) async {
    final response = await mediaLibraryPatchACLWithHttpInfo(id, mediaLibraryPatchACLRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaLibraryView',) as MediaLibraryView;

    }
    return null;
  }

  /// 触发 Jellyfin 实例全局扫描(管理权门)
  ///
  /// Jellyfin 12.1.0 只提供全局 POST /Library/Refresh；路径 id 保留为所选库与兼容上下文，不限定实际扫描范围。
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaLibraryScanWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/libraries/{id}/scan'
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

  /// 触发 Jellyfin 实例全局扫描(管理权门)
  ///
  /// Jellyfin 12.1.0 只提供全局 POST /Library/Refresh；路径 id 保留为所选库与兼容上下文，不限定实际扫描范围。
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MediaScanState?> mediaLibraryScan(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaLibraryScanWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaScanState',) as MediaScanState;

    }
    return null;
  }

  /// 追剧面(首页 NextUp 行与播放收尾\"下一集\"共用;能力面缺席 typed 501)
  ///
  /// 上游 GET /Shows/NextUp 的最小产品子集(userId/limit/seriesId/enableResumable/ enableRewatching,12.1.0 OpenAPI 实钉;其余参数无消费方不引入)。seriesId 在场 = \"这一部剧的下一集\"(播放收尾连播),集成面据此排除 resumable——自然看完的一集 不得作为它自己的下一集回来;缺席 = 全库 NextUp 行,resumable 语义归上游默认。
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [int] limit:
  ///
  /// * [String] seriesId:
  Future<Response> mediaNextUpWithHttpInfo({ int? limit, String? seriesId, Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/nextup';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

    if (limit != null) {
      queryParams.addAll(_queryParams('', 'limit', limit));
    }
    if (seriesId != null) {
      queryParams.addAll(_queryParams('', 'seriesId', seriesId));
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

  /// 追剧面(首页 NextUp 行与播放收尾\"下一集\"共用;能力面缺席 typed 501)
  ///
  /// 上游 GET /Shows/NextUp 的最小产品子集(userId/limit/seriesId/enableResumable/ enableRewatching,12.1.0 OpenAPI 实钉;其余参数无消费方不引入)。seriesId 在场 = \"这一部剧的下一集\"(播放收尾连播),集成面据此排除 resumable——自然看完的一集 不得作为它自己的下一集回来;缺席 = 全库 NextUp 行,resumable 语义归上游默认。
  ///
  /// Parameters:
  ///
  /// * [int] limit:
  ///
  /// * [String] seriesId:
  Future<MediaItemsPage?> mediaNextUp({ int? limit, String? seriesId, Future<void>? abortTrigger, }) async {
    final response = await mediaNextUpWithHttpInfo(limit: limit, seriesId: seriesId, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaItemsPage',) as MediaItemsPage;

    }
    return null;
  }

  /// 播放准备(客户端能力上报;资源只经 ticket 路由)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaPlaybackRequest] mediaPlaybackRequest (required):
  Future<Response> mediaPlaybackPrepareWithHttpInfo(String id, MediaPlaybackRequest mediaPlaybackRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/playback/{id}/prepare'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = mediaPlaybackRequest;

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

  /// 播放准备(客户端能力上报;资源只经 ticket 路由)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaPlaybackRequest] mediaPlaybackRequest (required):
  Future<MediaPlaybackPlan?> mediaPlaybackPrepare(String id, MediaPlaybackRequest mediaPlaybackRequest, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlaybackPrepareWithHttpInfo(id, mediaPlaybackRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaPlaybackPlan',) as MediaPlaybackPlan;

    }
    return null;
  }

  /// 播放进度上报
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaPlaybackReport] mediaPlaybackReport (required):
  Future<Response> mediaPlaybackProgressWithHttpInfo(String id, MediaPlaybackReport mediaPlaybackReport, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/playback/{id}/progress'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = mediaPlaybackReport;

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

  /// 播放进度上报
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaPlaybackReport] mediaPlaybackReport (required):
  Future<void> mediaPlaybackProgress(String id, MediaPlaybackReport mediaPlaybackReport, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlaybackProgressWithHttpInfo(id, mediaPlaybackReport, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 播放开始上报(playSessionId 必填)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaPlaybackReport] mediaPlaybackReport (required):
  Future<Response> mediaPlaybackStartWithHttpInfo(String id, MediaPlaybackReport mediaPlaybackReport, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/playback/{id}/start'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = mediaPlaybackReport;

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

  /// 播放开始上报(playSessionId 必填)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaPlaybackReport] mediaPlaybackReport (required):
  Future<void> mediaPlaybackStart(String id, MediaPlaybackReport mediaPlaybackReport, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlaybackStartWithHttpInfo(id, mediaPlaybackReport, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 播放停止上报
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaPlaybackReport] mediaPlaybackReport (required):
  Future<Response> mediaPlaybackStopWithHttpInfo(String id, MediaPlaybackReport mediaPlaybackReport, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/playback/{id}/stop'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = mediaPlaybackReport;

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

  /// 播放停止上报
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaPlaybackReport] mediaPlaybackReport (required):
  Future<void> mediaPlaybackStop(String id, MediaPlaybackReport mediaPlaybackReport, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlaybackStopWithHttpInfo(id, mediaPlaybackReport, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 取消已播
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaPlayedClearWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/items/{id}/played'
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

  /// 取消已播
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MediaPlayedResponse?> mediaPlayedClear(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlayedClearWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaPlayedResponse',) as MediaPlayedResponse;

    }
    return null;
  }

  /// 标记已播
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaPlayedSetWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/items/{id}/played'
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

  /// 标记已播
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MediaPlayedResponse?> mediaPlayedSet(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlayedSetWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaPlayedResponse',) as MediaPlayedResponse;

    }
    return null;
  }

  /// 创建播放列表(能力面缺席 typed 501)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [MediaItemsCreateRequest] mediaItemsCreateRequest (required):
  Future<Response> mediaPlaylistCreateWithHttpInfo(MediaItemsCreateRequest mediaItemsCreateRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/playlists';

    // ignore: prefer_final_locals
    Object? postBody = mediaItemsCreateRequest;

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

  /// 创建播放列表(能力面缺席 typed 501)
  ///
  /// Parameters:
  ///
  /// * [MediaItemsCreateRequest] mediaItemsCreateRequest (required):
  Future<MediaItemView?> mediaPlaylistCreate(MediaItemsCreateRequest mediaItemsCreateRequest, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlaylistCreateWithHttpInfo(mediaItemsCreateRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaItemView',) as MediaItemView;

    }
    return null;
  }

  /// 删除播放列表
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaPlaylistDeleteWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/playlists/{id}'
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

  /// 删除播放列表
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<void> mediaPlaylistDelete(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlaylistDeleteWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 播放列表条目页
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaPlaylistItemsWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/playlists/{id}/items'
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

  /// 播放列表条目页
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MediaItemsPage?> mediaPlaylistItems(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlaylistItemsWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaItemsPage',) as MediaItemsPage;

    }
    return null;
  }

  /// 增条目(itemIds 至少一项)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaItemsInput] mediaItemsInput (required):
  Future<Response> mediaPlaylistItemsAddWithHttpInfo(String id, MediaItemsInput mediaItemsInput, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/playlists/{id}/items'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = mediaItemsInput;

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

  /// 增条目(itemIds 至少一项)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaItemsInput] mediaItemsInput (required):
  Future<void> mediaPlaylistItemsAdd(String id, MediaItemsInput mediaItemsInput, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlaylistItemsAddWithHttpInfo(id, mediaItemsInput, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 删条目
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaItemsInput] mediaItemsInput (required):
  Future<Response> mediaPlaylistItemsRemoveWithHttpInfo(String id, MediaItemsInput mediaItemsInput, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/playlists/{id}/items'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = mediaItemsInput;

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

  /// 删条目
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaItemsInput] mediaItemsInput (required):
  Future<void> mediaPlaylistItemsRemove(String id, MediaItemsInput mediaItemsInput, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlaylistItemsRemoveWithHttpInfo(id, mediaItemsInput, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
  }

  /// 重命名播放列表
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaPlaylistPatchRequest] mediaPlaylistPatchRequest (required):
  Future<Response> mediaPlaylistPatchWithHttpInfo(String id, MediaPlaylistPatchRequest mediaPlaylistPatchRequest, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/playlists/{id}'
      .replaceAll('{id}', id);

    // ignore: prefer_final_locals
    Object? postBody = mediaPlaylistPatchRequest;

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

  /// 重命名播放列表
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  ///
  /// * [MediaPlaylistPatchRequest] mediaPlaylistPatchRequest (required):
  Future<MediaItemView?> mediaPlaylistPatch(String id, MediaPlaylistPatchRequest mediaPlaylistPatchRequest, { Future<void>? abortTrigger, }) async {
    final response = await mediaPlaylistPatchWithHttpInfo(id, mediaPlaylistPatchRequest, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaItemView',) as MediaItemView;

    }
    return null;
  }

  /// 流式资源路由(每次请求重新校验会话;流开始前 typed 错误信封)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] ticket (required):
  Future<Response> mediaResourceWithHttpInfo(String ticket, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/resources/{ticket}'
      .replaceAll('{ticket}', ticket);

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

  /// 流式资源路由(每次请求重新校验会话;流开始前 typed 错误信封)
  ///
  /// Parameters:
  ///
  /// * [String] ticket (required):
  Future<MultipartFile?> mediaResource(String ticket, { Future<void>? abortTrigger, }) async {
    final response = await mediaResourceWithHttpInfo(ticket, abortTrigger: abortTrigger,);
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

  /// 读取 Jellyfin 实例全局扫描状态(使用权门)
  ///
  /// 只读 GET /ScheduledTasks 观察；不会启动或重复排入扫描。403 为应用使用权缺席（与读/浏览面同门，naslo-f6jy；触发扫描的写动词仍归管理权门）。
  ///
  /// Note: This method returns the HTTP [Response].
  Future<Response> mediaScanStatusWithHttpInfo({ Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/scan';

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

  /// 读取 Jellyfin 实例全局扫描状态(使用权门)
  ///
  /// 只读 GET /ScheduledTasks 观察；不会启动或重复排入扫描。403 为应用使用权缺席（与读/浏览面同门，naslo-f6jy；触发扫描的写动词仍归管理权门）。
  Future<MediaScanState?> mediaScanStatus({ Future<void>? abortTrigger, }) async {
    final response = await mediaScanStatusWithHttpInfo(abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaScanState',) as MediaScanState;

    }
    return null;
  }

  /// 全文检索(q 必填)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] q (required):
  Future<Response> mediaSearchWithHttpInfo(String q, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/search';

    // ignore: prefer_final_locals
    Object? postBody;

    final queryParams = <QueryParam>[];
    final headerParams = <String, String>{};
    final formParams = <String, String>{};

      queryParams.addAll(_queryParams('', 'q', q));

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

  /// 全文检索(q 必填)
  ///
  /// Parameters:
  ///
  /// * [String] q (required):
  Future<MediaSearch200Response?> mediaSearch(String q, { Future<void>? abortTrigger, }) async {
    final response = await mediaSearchWithHttpInfo(q, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaSearch200Response',) as MediaSearch200Response;

    }
    return null;
  }

  /// 剧集的季清单(上游 GET /Shows/{id}/Seasons,fields=ItemCounts;能力面缺席 typed 501)
  ///
  /// 季条目携带 childCount(集数)与 unplayedItemCount(UserData 未看数),上游缺席时字段位省略。
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaSeasonsWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/items/{id}/seasons'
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

  /// 剧集的季清单(上游 GET /Shows/{id}/Seasons,fields=ItemCounts;能力面缺席 typed 501)
  ///
  /// 季条目携带 childCount(集数)与 unplayedItemCount(UserData 未看数),上游缺席时字段位省略。
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MediaItemsPage?> mediaSeasons(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaSeasonsWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaItemsPage',) as MediaItemsPage;

    }
    return null;
  }

  /// 相似推荐(上游 GET /Items/{id}/Similar;页长 12 面内钉死;能力面缺席 typed 501)
  ///
  /// Note: This method returns the HTTP [Response].
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<Response> mediaSimilarWithHttpInfo(String id, { Future<void>? abortTrigger, }) async {
    // ignore: prefer_const_declarations
    final path = r'/api/media/items/{id}/similar'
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

  /// 相似推荐(上游 GET /Items/{id}/Similar;页长 12 面内钉死;能力面缺席 typed 501)
  ///
  /// Parameters:
  ///
  /// * [String] id (required):
  Future<MediaItemsPage?> mediaSimilar(String id, { Future<void>? abortTrigger, }) async {
    final response = await mediaSimilarWithHttpInfo(id, abortTrigger: abortTrigger,);
    if (response.statusCode >= HttpStatus.badRequest) {
      throw ApiException(response.statusCode, await _decodeBodyBytes(response));
    }
    // When a remote server returns no body with a status of 204, we shall not decode it.
    // At the time of writing this, `dart:convert` will throw an "Unexpected end of input"
    // FormatException when trying to decode an empty string.
    if (response.body.isNotEmpty && response.statusCode != HttpStatus.noContent) {
      return await apiClient.deserializeAsync(await _decodeBodyBytes(response), 'MediaItemsPage',) as MediaItemsPage;

    }
    return null;
  }
}
