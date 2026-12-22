//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ApiClient {
  ApiClient({this.basePath = 'http://localhost', this.authentication,});

  final String basePath;
  final Authentication? authentication;

  var _client = Client();
  final _defaultHeaderMap = <String, String>{};

  /// Returns the current HTTP [Client] instance to use in this class.
  ///
  /// The return value is guaranteed to never be null.
  Client get client => _client;

  /// Requests to use a new HTTP [Client] in this class.
  set client(Client newClient) {
    _client = newClient;
  }

  Map<String, String> get defaultHeaderMap => _defaultHeaderMap;

  void addDefaultHeader(String key, String value) {
     _defaultHeaderMap[key] = value;
  }

  // We don't use a Map<String, String> for queryParams.
  // If collectionFormat is 'multi', a key might appear multiple times.
  Future<Response> invokeAPI(
    String path,
    String method,
    List<QueryParam> queryParams,
    Object? body,
    Map<String, String> headerParams,
    Map<String, String> formParams,
    String? contentType, {
    Future<void>? abortTrigger,
  }) async {
    await authentication?.applyToParams(queryParams, headerParams);

    headerParams.addAll(_defaultHeaderMap);
    if (contentType != null) {
      headerParams['Content-Type'] = contentType;
    }

    final urlEncodedQueryParams = queryParams.map((param) => '$param');
    final queryString = urlEncodedQueryParams.isNotEmpty ? '?${urlEncodedQueryParams.join('&')}' : '';
    final uri = Uri.parse('$basePath$path$queryString');

    try {
      // Special case for uploading a single file which isn't a 'multipart/form-data'.
      if (
        body is MultipartFile && (contentType == null ||
        !contentType.toLowerCase().startsWith('multipart/form-data'))
      ) {
        final request = AbortableStreamedRequest(method, uri, abortTrigger: abortTrigger);
        request.headers.addAll(headerParams);
        request.contentLength = body.length;
        body.finalize().listen(
          request.sink.add,
          onDone: request.sink.close,
          // ignore: avoid_types_on_closure_parameters
          onError: (Object error, StackTrace trace) => request.sink.close(),
          cancelOnError: true,
        );
        final response = await _client.send(request);
        return Response.fromStream(response);
      }

      if (body is MultipartRequest) {
        final request = AbortableMultipartRequest(method, uri, abortTrigger: abortTrigger);
        request.fields.addAll(body.fields);
        request.files.addAll(body.files);
        request.headers.addAll(body.headers);
        request.headers.addAll(headerParams);
        final response = await _client.send(request);
        return Response.fromStream(response);
      }

      final msgBody = contentType == 'application/x-www-form-urlencoded'
        ? formParams
        : await serializeAsync(body);
      final nullableHeaderParams = headerParams.isEmpty ? null : headerParams;

      final request = AbortableRequest(method, uri, abortTrigger: abortTrigger);
      if (nullableHeaderParams != null) {
        request.headers.addAll(nullableHeaderParams);
      }
      if (msgBody is String && msgBody.isNotEmpty) {
        request.body = msgBody;
      } else if (msgBody is List<int> && msgBody.isNotEmpty) {
        request.bodyBytes = msgBody;
      } else if (msgBody is Map<String, String>) {
        request.bodyFields = msgBody;
      }
      final response = await _client.send(request);
      return Response.fromStream(response);
    } on SocketException catch (error, trace) {
      throw ApiException.withInner(
        HttpStatus.badRequest,
        'Socket operation failed: $method $path',
        error,
        trace,
      );
    } on TlsException catch (error, trace) {
      throw ApiException.withInner(
        HttpStatus.badRequest,
        'TLS/SSL communication failed: $method $path',
        error,
        trace,
      );
    } on IOException catch (error, trace) {
      throw ApiException.withInner(
        HttpStatus.badRequest,
        'I/O operation failed: $method $path',
        error,
        trace,
      );
    } on ClientException catch (error, trace) {
      throw ApiException.withInner(
        HttpStatus.badRequest,
        'HTTP connection failed: $method $path',
        error,
        trace,
      );
    } on Exception catch (error, trace) {
      throw ApiException.withInner(
        HttpStatus.badRequest,
        'Exception occurred: $method $path',
        error,
        trace,
      );
    }
  }

  Future<dynamic> deserializeAsync(String value, String targetType, {bool growable = false,}) async =>
    // ignore: deprecated_member_use_from_same_package
    deserialize(value, targetType, growable: growable);

  @Deprecated('Scheduled for removal in OpenAPI Generator 6.x. Use deserializeAsync() instead.')
  dynamic deserialize(String value, String targetType, {bool growable = false,}) {
    // Remove all spaces. Necessary for regular expressions as well.
    targetType = targetType.replaceAll(' ', ''); // ignore: parameter_assignments

    // If the expected target type is String, nothing to do...
    return targetType == 'String'
      ? value
      : fromJson(json.decode(value), targetType, growable: growable);
  }

  // ignore: deprecated_member_use_from_same_package
  Future<String> serializeAsync(Object? value) async => serialize(value);

  @Deprecated('Scheduled for removal in OpenAPI Generator 6.x. Use serializeAsync() instead.')
  String serialize(Object? value) => value == null ? '' : json.encode(value);

  /// Returns a native instance of an OpenAPI class matching the [specified type][targetType].
  static dynamic fromJson(dynamic value, String targetType, {bool growable = false,}) {
    try {
      switch (targetType) {
        case 'String':
          return value is String ? value : value.toString();
        case 'int':
          return value is int ? value : int.parse('$value');
        case 'double':
          return value is double ? value : double.parse('$value');
        case 'bool':
          if (value is bool) {
            return value;
          }
          final valueString = '$value'.toLowerCase();
          return valueString == 'true' || valueString == '1';
        case 'DateTime':
          return value is DateTime ? value : DateTime.tryParse(value);
        case 'AccountPasswordChange200Response':
          return AccountPasswordChange200Response.fromJson(value);
        case 'AccountPasswordChangeRequest':
          return AccountPasswordChangeRequest.fromJson(value);
        case 'AccountPreferences':
          return AccountPreferences.fromJson(value);
        case 'AccountPreferencesUpdate':
          return AccountPreferencesUpdate.fromJson(value);
        case 'AccountSensitiveReauth200Response':
          return AccountSensitiveReauth200Response.fromJson(value);
        case 'AccountSensitiveReauthPasskeyOptions200Response':
          return AccountSensitiveReauthPasskeyOptions200Response.fromJson(value);
        case 'AccountSensitiveReauthPasskeyOptions200ResponseOptions':
          return AccountSensitiveReauthPasskeyOptions200ResponseOptions.fromJson(value);
        case 'AccountSensitiveReauthPasskeyOptionsRequest':
          return AccountSensitiveReauthPasskeyOptionsRequest.fromJson(value);
        case 'AccountSensitiveReauthPasskeyVerifyRequest':
          return AccountSensitiveReauthPasskeyVerifyRequest.fromJson(value);
        case 'AccountSensitiveReauthRequest':
          return AccountSensitiveReauthRequest.fromJson(value);
        case 'AccountSession':
          return AccountSession.fromJson(value);
        case 'AccountSessionsList200Response':
          return AccountSessionsList200Response.fromJson(value);
        case 'ApiErrorCode':
          return ApiErrorCodeTypeTransformer().decode(value);
        case 'AppComposeDependencyView':
          return AppComposeDependencyView.fromJson(value);
        case 'AppComposeHealthcheckView':
          return AppComposeHealthcheckView.fromJson(value);
        case 'AppComposePortView':
          return AppComposePortView.fromJson(value);
        case 'AppComposeServiceView':
          return AppComposeServiceView.fromJson(value);
        case 'AppComposeView':
          return AppComposeView.fromJson(value);
        case 'AppComposeVolumeView':
          return AppComposeVolumeView.fromJson(value);
        case 'AppContainerMountView':
          return AppContainerMountView.fromJson(value);
        case 'AppContainerMountsView':
          return AppContainerMountsView.fromJson(value);
        case 'AppDataDeleteRequest':
          return AppDataDeleteRequest.fromJson(value);
        case 'AppDataMappingList':
          return AppDataMappingList.fromJson(value);
        case 'AppDataMappingView':
          return AppDataMappingView.fromJson(value);
        case 'AppDriftView':
          return AppDriftView.fromJson(value);
        case 'AppLogsView':
          return AppLogsView.fromJson(value);
        case 'AppRuntimeServiceState':
          return AppRuntimeServiceState.fromJson(value);
        case 'AppRuntimeView':
          return AppRuntimeView.fromJson(value);
        case 'AppUpgradeRequest':
          return AppUpgradeRequest.fromJson(value);
        case 'AppView':
          return AppView.fromJson(value);
        case 'AppVolumeMappingRequest':
          return AppVolumeMappingRequest.fromJson(value);
        case 'AppVolumeMountCheckView':
          return AppVolumeMountCheckView.fromJson(value);
        case 'AppVolumeMountsView':
          return AppVolumeMountsView.fromJson(value);
        case 'AppsAcknowledgeComposeRequest':
          return AppsAcknowledgeComposeRequest.fromJson(value);
        case 'AppsList200Response':
          return AppsList200Response.fromJson(value);
        case 'AppsTakeOverRequest':
          return AppsTakeOverRequest.fromJson(value);
        case 'AuditEvent':
          return AuditEvent.fromJson(value);
        case 'AuditEventPage':
          return AuditEventPage.fromJson(value);
        case 'BackupAppComposition':
          return BackupAppComposition.fromJson(value);
        case 'BackupAppCredentialRef':
          return BackupAppCredentialRef.fromJson(value);
        case 'BackupAppExternalState':
          return BackupAppExternalState.fromJson(value);
        case 'BackupAppRestore':
          return BackupAppRestore.fromJson(value);
        case 'BackupManifestItem':
          return BackupManifestItem.fromJson(value);
        case 'BackupOperationView':
          return BackupOperationView.fromJson(value);
        case 'BackupOrphanView':
          return BackupOrphanView.fromJson(value);
        case 'BackupOrphansResponse':
          return BackupOrphansResponse.fromJson(value);
        case 'BackupOverviewView':
          return BackupOverviewView.fromJson(value);
        case 'BackupPointView':
          return BackupPointView.fromJson(value);
        case 'BackupPointsResponse':
          return BackupPointsResponse.fromJson(value);
        case 'BackupRestorePlan':
          return BackupRestorePlan.fromJson(value);
        case 'BackupTaskAppSource':
          return BackupTaskAppSource.fromJson(value);
        case 'BackupTaskFactView':
          return BackupTaskFactView.fromJson(value);
        case 'BackupTaskView':
          return BackupTaskView.fromJson(value);
        case 'BackupTasksList200Response':
          return BackupTasksList200Response.fromJson(value);
        case 'BackupVerifyEvidenceResponse':
          return BackupVerifyEvidenceResponse.fromJson(value);
        case 'BackupVerifyEvidenceView':
          return BackupVerifyEvidenceView.fromJson(value);
        case 'BackupVerifyPlan':
          return BackupVerifyPlan.fromJson(value);
        case 'BuildView':
          return BuildView.fromJson(value);
        case 'CapabilityModule':
          return CapabilityModule.fromJson(value);
        case 'CapabilityView':
          return CapabilityView.fromJson(value);
        case 'CatalogAppView':
          return CatalogAppView.fromJson(value);
        case 'CatalogEntriesResponse':
          return CatalogEntriesResponse.fromJson(value);
        case 'CatalogEntryPointView':
          return CatalogEntryPointView.fromJson(value);
        case 'CatalogEntryView':
          return CatalogEntryView.fromJson(value);
        case 'CatalogInstallRequest':
          return CatalogInstallRequest.fromJson(value);
        case 'CatalogInstallResponse':
          return CatalogInstallResponse.fromJson(value);
        case 'CatalogParamView':
          return CatalogParamView.fromJson(value);
        case 'CatalogScreenshotView':
          return CatalogScreenshotView.fromJson(value);
        case 'CatalogSourceAddRequest':
          return CatalogSourceAddRequest.fromJson(value);
        case 'CatalogSourceRemove200Response':
          return CatalogSourceRemove200Response.fromJson(value);
        case 'CatalogSourceView':
          return CatalogSourceView.fromJson(value);
        case 'CatalogSourcesList200Response':
          return CatalogSourcesList200Response.fromJson(value);
        case 'CertGeneration':
          return CertGeneration.fromJson(value);
        case 'CertIdentity':
          return CertIdentity.fromJson(value);
        case 'CertImportRequest':
          return CertImportRequest.fromJson(value);
        case 'CertRollbackRequest':
          return CertRollbackRequest.fromJson(value);
        case 'CertStateResponse':
          return CertStateResponse.fromJson(value);
        case 'CertTrustGuidance':
          return CertTrustGuidance.fromJson(value);
        case 'CreatedPrincipalView':
          return CreatedPrincipalView.fromJson(value);
        case 'CredentialView':
          return CredentialView.fromJson(value);
        case 'DiskView':
          return DiskView.fromJson(value);
        case 'DupefindGroup':
          return DupefindGroup.fromJson(value);
        case 'DupefindGroupsPage':
          return DupefindGroupsPage.fromJson(value);
        case 'DupefindMember':
          return DupefindMember.fromJson(value);
        case 'DupefindMembersPage':
          return DupefindMembersPage.fromJson(value);
        case 'DupefindRootsView':
          return DupefindRootsView.fromJson(value);
        case 'DupefindRootsViewRootsInner':
          return DupefindRootsViewRootsInner.fromJson(value);
        case 'DupefindScanRequest':
          return DupefindScanRequest.fromJson(value);
        case 'DupefindScanRequestBudget':
          return DupefindScanRequestBudget.fromJson(value);
        case 'Error':
          return Error.fromJson(value);
        case 'ErrorBody':
          return ErrorBody.fromJson(value);
        case 'ExternalBackupDiscoveryView':
          return ExternalBackupDiscoveryView.fromJson(value);
        case 'ExternalCandidate':
          return ExternalCandidate.fromJson(value);
        case 'ExternalCandidateContainer':
          return ExternalCandidateContainer.fromJson(value);
        case 'ExternalCandidatesView':
          return ExternalCandidatesView.fromJson(value);
        case 'ExternalDeleteResponse':
          return ExternalDeleteResponse.fromJson(value);
        case 'ExternalDiscoveriesView':
          return ExternalDiscoveriesView.fromJson(value);
        case 'ExternalDiscoveryChannelView':
          return ExternalDiscoveryChannelView.fromJson(value);
        case 'ExternalDiscoveryImportRequest':
          return ExternalDiscoveryImportRequest.fromJson(value);
        case 'ExternalEntriesView':
          return ExternalEntriesView.fromJson(value);
        case 'ExternalEntryView':
          return ExternalEntryView.fromJson(value);
        case 'ExternalImportRequest':
          return ExternalImportRequest.fromJson(value);
        case 'ExternalRegisterRequest':
          return ExternalRegisterRequest.fromJson(value);
        case 'ExternalRepoIdentityView':
          return ExternalRepoIdentityView.fromJson(value);
        case 'ExternalRepoView':
          return ExternalRepoView.fromJson(value);
        case 'ExternalReposList200Response':
          return ExternalReposList200Response.fromJson(value);
        case 'ExternalRestorePreviewView':
          return ExternalRestorePreviewView.fromJson(value);
        case 'ExternalRestoreRequest':
          return ExternalRestoreRequest.fromJson(value);
        case 'ExternalRestoreSubmitView':
          return ExternalRestoreSubmitView.fromJson(value);
        case 'ExternalSnapshotListResponse':
          return ExternalSnapshotListResponse.fromJson(value);
        case 'ExternalSnapshotView':
          return ExternalSnapshotView.fromJson(value);
        case 'FileEntry':
          return FileEntry.fromJson(value);
        case 'FilesArchiveCreateItem':
          return FilesArchiveCreateItem.fromJson(value);
        case 'FilesArchiveCreateRequest':
          return FilesArchiveCreateRequest.fromJson(value);
        case 'FilesArchiveOutput':
          return FilesArchiveOutput.fromJson(value);
        case 'FilesArchiveSubmission':
          return FilesArchiveSubmission.fromJson(value);
        case 'FilesBatchRequest':
          return FilesBatchRequest.fromJson(value);
        case 'FilesBatchRequestItemsInner':
          return FilesBatchRequestItemsInner.fromJson(value);
        case 'FilesCreateRequest':
          return FilesCreateRequest.fromJson(value);
        case 'FilesDeleteRequest':
          return FilesDeleteRequest.fromJson(value);
        case 'FilesExtract200Response':
          return FilesExtract200Response.fromJson(value);
        case 'FilesExtract200ResponseFailuresInner':
          return FilesExtract200ResponseFailuresInner.fromJson(value);
        case 'FilesExtractRequest':
          return FilesExtractRequest.fromJson(value);
        case 'FilesListRequest':
          return FilesListRequest.fromJson(value);
        case 'FilesListResponse':
          return FilesListResponse.fromJson(value);
        case 'FilesMkdirRequest':
          return FilesMkdirRequest.fromJson(value);
        case 'FilesMoveRequest':
          return FilesMoveRequest.fromJson(value);
        case 'FilesPreviewCapabilities':
          return FilesPreviewCapabilities.fromJson(value);
        case 'FilesPreviewCapabilitiesLimits':
          return FilesPreviewCapabilitiesLimits.fromJson(value);
        case 'FilesPreviewCapabilitiesOffice':
          return FilesPreviewCapabilitiesOffice.fromJson(value);
        case 'FilesPreviewCapabilitiesPreview':
          return FilesPreviewCapabilitiesPreview.fromJson(value);
        case 'FilesPreviewCapabilitiesThumbnail':
          return FilesPreviewCapabilitiesThumbnail.fromJson(value);
        case 'FilesPreviewRequest':
          return FilesPreviewRequest.fromJson(value);
        case 'FilesReadRequest':
          return FilesReadRequest.fromJson(value);
        case 'FilesRenameRequest':
          return FilesRenameRequest.fromJson(value);
        case 'FilesRoot':
          return FilesRoot.fromJson(value);
        case 'FilesRootsView':
          return FilesRootsView.fromJson(value);
        case 'FilesStatRequest':
          return FilesStatRequest.fromJson(value);
        case 'FilesStatResponse':
          return FilesStatResponse.fromJson(value);
        case 'FilesUpdateRequest':
          return FilesUpdateRequest.fromJson(value);
        case 'FilesUpdateResult':
          return FilesUpdateResult.fromJson(value);
        case 'FilesWriteResult':
          return FilesWriteResult.fromJson(value);
        case 'FolderGrantView':
          return FolderGrantView.fromJson(value);
        case 'FolderView':
          return FolderView.fromJson(value);
        case 'GroupMemberView':
          return GroupMemberView.fromJson(value);
        case 'GroupView':
          return GroupView.fromJson(value);
        case 'Healthz200Response':
          return Healthz200Response.fromJson(value);
        case 'HostUserImportRequest':
          return HostUserImportRequest.fromJson(value);
        case 'HostUserView':
          return HostUserView.fromJson(value);
        case 'HostUsersImportSuggestions200Response':
          return HostUsersImportSuggestions200Response.fromJson(value);
        case 'HostUsersObserve200Response':
          return HostUsersObserve200Response.fromJson(value);
        case 'HostView':
          return HostView.fromJson(value);
        case 'IdentityAccountCreateRequest':
          return IdentityAccountCreateRequest.fromJson(value);
        case 'IdentityAccountSMBCredentialSupplyRequest':
          return IdentityAccountSMBCredentialSupplyRequest.fromJson(value);
        case 'IdentityAccountsList200Response':
          return IdentityAccountsList200Response.fromJson(value);
        case 'IdentityGroupCreateRequest':
          return IdentityGroupCreateRequest.fromJson(value);
        case 'IdentityGroupMemberAddRequest':
          return IdentityGroupMemberAddRequest.fromJson(value);
        case 'IdentityGroupMembersList200Response':
          return IdentityGroupMembersList200Response.fromJson(value);
        case 'IdentityGroupsList200Response':
          return IdentityGroupsList200Response.fromJson(value);
        case 'IdentityLoginLimitClear200Response':
          return IdentityLoginLimitClear200Response.fromJson(value);
        case 'IdentityUserCredentialEstablishRequest':
          return IdentityUserCredentialEstablishRequest.fromJson(value);
        case 'IdentityUserDeleteRequest':
          return IdentityUserDeleteRequest.fromJson(value);
        case 'IdentityUserRoleSetRequest':
          return IdentityUserRoleSetRequest.fromJson(value);
        case 'IdentityUserStateSetRequest':
          return IdentityUserStateSetRequest.fromJson(value);
        case 'ImportSuggestionView':
          return ImportSuggestionView.fromJson(value);
        case 'ImportedPrincipalView':
          return ImportedPrincipalView.fromJson(value);
        case 'IntegrationsImmichConnectRequest':
          return IntegrationsImmichConnectRequest.fromJson(value);
        case 'IntegrationsJellyfinConnect201Response':
          return IntegrationsJellyfinConnect201Response.fromJson(value);
        case 'IntegrationsJellyfinConnectRequest':
          return IntegrationsJellyfinConnectRequest.fromJson(value);
        case 'IntegrationsOnlyOfficeConnect201Response':
          return IntegrationsOnlyOfficeConnect201Response.fromJson(value);
        case 'IntegrationsOnlyOfficeConnectRequest':
          return IntegrationsOnlyOfficeConnectRequest.fromJson(value);
        case 'IntegrationsOnlyOfficeDisconnect200Response':
          return IntegrationsOnlyOfficeDisconnect200Response.fromJson(value);
        case 'IntegrationsOnlyOfficeStatus200Response':
          return IntegrationsOnlyOfficeStatus200Response.fromJson(value);
        case 'LoginRequest':
          return LoginRequest.fromJson(value);
        case 'LoginResponse':
          return LoginResponse.fromJson(value);
        case 'MediaDownloadPlan':
          return MediaDownloadPlan.fromJson(value);
        case 'MediaFavoriteResponse':
          return MediaFavoriteResponse.fromJson(value);
        case 'MediaHomeView':
          return MediaHomeView.fromJson(value);
        case 'MediaItemView':
          return MediaItemView.fromJson(value);
        case 'MediaItemsCreateRequest':
          return MediaItemsCreateRequest.fromJson(value);
        case 'MediaItemsInput':
          return MediaItemsInput.fromJson(value);
        case 'MediaItemsPage':
          return MediaItemsPage.fromJson(value);
        case 'MediaLibrariesList200Response':
          return MediaLibrariesList200Response.fromJson(value);
        case 'MediaLibraryCreateRequest':
          return MediaLibraryCreateRequest.fromJson(value);
        case 'MediaLibraryFolder':
          return MediaLibraryFolder.fromJson(value);
        case 'MediaLibraryPatchACLRequest':
          return MediaLibraryPatchACLRequest.fromJson(value);
        case 'MediaLibraryView':
          return MediaLibraryView.fromJson(value);
        case 'MediaPlaybackPlan':
          return MediaPlaybackPlan.fromJson(value);
        case 'MediaPlaybackReport':
          return MediaPlaybackReport.fromJson(value);
        case 'MediaPlaybackRequest':
          return MediaPlaybackRequest.fromJson(value);
        case 'MediaPlayedResponse':
          return MediaPlayedResponse.fromJson(value);
        case 'MediaPlaylistPatchRequest':
          return MediaPlaylistPatchRequest.fromJson(value);
        case 'MediaScanState':
          return MediaScanState.fromJson(value);
        case 'MediaSearch200Response':
          return MediaSearch200Response.fromJson(value);
        case 'MediaSourceView':
          return MediaSourceView.fromJson(value);
        case 'MediaStreamView':
          return MediaStreamView.fromJson(value);
        case 'MemView':
          return MemView.fromJson(value);
        case 'NativeService':
          return NativeService.fromJson(value);
        case 'NativeServiceControl':
          return NativeServiceControl.fromJson(value);
        case 'NativeServiceImpact':
          return NativeServiceImpact.fromJson(value);
        case 'NativeServiceRegister':
          return NativeServiceRegister.fromJson(value);
        case 'NativeServiceRetire':
          return NativeServiceRetire.fromJson(value);
        case 'NativeServiceState':
          return NativeServiceState.fromJson(value);
        case 'NativeServiceStateWord':
          return NativeServiceStateWord.fromJson(value);
        case 'NetworkAddress':
          return NetworkAddress.fromJson(value);
        case 'NetworkAdminPath':
          return NetworkAdminPath.fromJson(value);
        case 'NetworkApply200Response':
          return NetworkApply200Response.fromJson(value);
        case 'NetworkApplyEnvelope':
          return NetworkApplyEnvelope.fromJson(value);
        case 'NetworkApplyResult':
          return NetworkApplyResult.fromJson(value);
        case 'NetworkConfirm200Response':
          return NetworkConfirm200Response.fromJson(value);
        case 'NetworkConfirmEnvelope':
          return NetworkConfirmEnvelope.fromJson(value);
        case 'NetworkConfirmResult':
          return NetworkConfirmResult.fromJson(value);
        case 'NetworkFirewallRule':
          return NetworkFirewallRule.fromJson(value);
        case 'NetworkIntentSpec':
          return NetworkIntentSpec.fromJson(value);
        case 'NetworkIntentVerdict':
          return NetworkIntentVerdict.fromJson(value);
        case 'NetworkIntentsEnvelope':
          return NetworkIntentsEnvelope.fromJson(value);
        case 'NetworkLink':
          return NetworkLink.fromJson(value);
        case 'NetworkLinkDetail':
          return NetworkLinkDetail.fromJson(value);
        case 'NetworkObservation':
          return NetworkObservation.fromJson(value);
        case 'NetworkObserve200Response':
          return NetworkObserve200Response.fromJson(value);
        case 'NetworkPending200Response':
          return NetworkPending200Response.fromJson(value);
        case 'NetworkPendingRollback':
          return NetworkPendingRollback.fromJson(value);
        case 'NetworkPreview':
          return NetworkPreview.fromJson(value);
        case 'NetworkPreview200Response':
          return NetworkPreview200Response.fromJson(value);
        case 'NetworkRollbackSchedule':
          return NetworkRollbackSchedule.fromJson(value);
        case 'NetworkRoute':
          return NetworkRoute.fromJson(value);
        case 'NotificationChannelsView':
          return NotificationChannelsView.fromJson(value);
        case 'NotificationRecord':
          return NotificationRecord.fromJson(value);
        case 'NotificationRequeueRequest':
          return NotificationRequeueRequest.fromJson(value);
        case 'NotificationRule':
          return NotificationRule.fromJson(value);
        case 'NotificationRuleSelector':
          return NotificationRuleSelector.fromJson(value);
        case 'NotificationRuleSpec':
          return NotificationRuleSpec.fromJson(value);
        case 'NotificationRulesList200Response':
          return NotificationRulesList200Response.fromJson(value);
        case 'NotificationsListResponse':
          return NotificationsListResponse.fromJson(value);
        case 'NotificationsUnreadCount200Response':
          return NotificationsUnreadCount200Response.fromJson(value);
        case 'ObjectRestorePlan':
          return ObjectRestorePlan.fromJson(value);
        case 'ObjectRestorePreviewView':
          return ObjectRestorePreviewView.fromJson(value);
        case 'ObjectRestoreSubmitView':
          return ObjectRestoreSubmitView.fromJson(value);
        case 'ObjectVersionView':
          return ObjectVersionView.fromJson(value);
        case 'ObjectVersionsView':
          return ObjectVersionsView.fromJson(value);
        case 'OfficeCallback200Response':
          return OfficeCallback200Response.fromJson(value);
        case 'OfficeSessionRequest':
          return OfficeSessionRequest.fromJson(value);
        case 'OfficeSessionResponse':
          return OfficeSessionResponse.fromJson(value);
        case 'OfficialDeleteDataRequest':
          return OfficialDeleteDataRequest.fromJson(value);
        case 'OfficialImmichInstallRequest':
          return OfficialImmichInstallRequest.fromJson(value);
        case 'OfficialImmichInstallRequestExternalInner':
          return OfficialImmichInstallRequestExternalInner.fromJson(value);
        case 'OfficialInstanceView':
          return OfficialInstanceView.fromJson(value);
        case 'OfficialJellyfinInstall201Response':
          return OfficialJellyfinInstall201Response.fromJson(value);
        case 'OfficialJellyfinInstallRequest':
          return OfficialJellyfinInstallRequest.fromJson(value);
        case 'OfficialJellyfinInstallRequestMediaMountsInner':
          return OfficialJellyfinInstallRequestMediaMountsInner.fromJson(value);
        case 'OfficialRecoveryRollbackRequest':
          return OfficialRecoveryRollbackRequest.fromJson(value);
        case 'OfficialRecoveryView':
          return OfficialRecoveryView.fromJson(value);
        case 'OfficialUpgrade200Response':
          return OfficialUpgrade200Response.fromJson(value);
        case 'OfficialUpgradeRequest':
          return OfficialUpgradeRequest.fromJson(value);
        case 'OfficialUpgradeRequestExternalInner':
          return OfficialUpgradeRequestExternalInner.fromJson(value);
        case 'OfficialUpgradeRequestMediaMountsInner':
          return OfficialUpgradeRequestMediaMountsInner.fromJson(value);
        case 'OnlyOfficeInstance':
          return OnlyOfficeInstance.fromJson(value);
        case 'OperationView':
          return OperationView.fromJson(value);
        case 'OperationsListResponse':
          return OperationsListResponse.fromJson(value);
        case 'PasskeyEnable200Response':
          return PasskeyEnable200Response.fromJson(value);
        case 'PasskeyEnableRequest':
          return PasskeyEnableRequest.fromJson(value);
        case 'PasskeyList200Response':
          return PasskeyList200Response.fromJson(value);
        case 'PasskeyList200ResponsePasskeysInner':
          return PasskeyList200ResponsePasskeysInner.fromJson(value);
        case 'PasskeyLoginVerifyRequest':
          return PasskeyLoginVerifyRequest.fromJson(value);
        case 'PasskeyRemove200Response':
          return PasskeyRemove200Response.fromJson(value);
        case 'PasskeyRemoveRequest':
          return PasskeyRemoveRequest.fromJson(value);
        case 'PhotosAlbumAssetMutationRequest':
          return PhotosAlbumAssetMutationRequest.fromJson(value);
        case 'PhotosAlbumAssetMutationResponse':
          return PhotosAlbumAssetMutationResponse.fromJson(value);
        case 'PhotosAlbumAssetMutationResult':
          return PhotosAlbumAssetMutationResult.fromJson(value);
        case 'PhotosAlbumCreateRequest':
          return PhotosAlbumCreateRequest.fromJson(value);
        case 'PhotosAlbumMemberView':
          return PhotosAlbumMemberView.fromJson(value);
        case 'PhotosAlbumPatchRequest':
          return PhotosAlbumPatchRequest.fromJson(value);
        case 'PhotosAlbumShareRequest':
          return PhotosAlbumShareRequest.fromJson(value);
        case 'PhotosAlbumShareResponse':
          return PhotosAlbumShareResponse.fromJson(value);
        case 'PhotosAlbumShareUserView':
          return PhotosAlbumShareUserView.fromJson(value);
        case 'PhotosAlbumShareUsers200Response':
          return PhotosAlbumShareUsers200Response.fromJson(value);
        case 'PhotosAlbumView':
          return PhotosAlbumView.fromJson(value);
        case 'PhotosAlbumsList200Response':
          return PhotosAlbumsList200Response.fromJson(value);
        case 'PhotosAssetRef':
          return PhotosAssetRef.fromJson(value);
        case 'PhotosAssetUpdate':
          return PhotosAssetUpdate.fromJson(value);
        case 'PhotosAssetView':
          return PhotosAssetView.fromJson(value);
        case 'PhotosAssetsTrashRequest':
          return PhotosAssetsTrashRequest.fromJson(value);
        case 'PhotosAssetsUpdateRequest':
          return PhotosAssetsUpdateRequest.fromJson(value);
        case 'PhotosLibrariesList200Response':
          return PhotosLibrariesList200Response.fromJson(value);
        case 'PhotosLibraryCreateRequest':
          return PhotosLibraryCreateRequest.fromJson(value);
        case 'PhotosLibraryUpdateRequest':
          return PhotosLibraryUpdateRequest.fromJson(value);
        case 'PhotosLibraryView':
          return PhotosLibraryView.fromJson(value);
        case 'PhotosMap200Response':
          return PhotosMap200Response.fromJson(value);
        case 'PhotosMapMarkerView':
          return PhotosMapMarkerView.fromJson(value);
        case 'PhotosMemories200Response':
          return PhotosMemories200Response.fromJson(value);
        case 'PhotosMemoryView':
          return PhotosMemoryView.fromJson(value);
        case 'PhotosPeopleList200Response':
          return PhotosPeopleList200Response.fromJson(value);
        case 'PhotosPersonRef':
          return PhotosPersonRef.fromJson(value);
        case 'PhotosPersonView':
          return PhotosPersonView.fromJson(value);
        case 'PhotosScanState':
          return PhotosScanState.fromJson(value);
        case 'PhotosSearch200Response':
          return PhotosSearch200Response.fromJson(value);
        case 'PhotosSearchRequest':
          return PhotosSearchRequest.fromJson(value);
        case 'PhotosTimelineBucketView':
          return PhotosTimelineBucketView.fromJson(value);
        case 'PhotosTimelineBuckets200Response':
          return PhotosTimelineBuckets200Response.fromJson(value);
        case 'PhotosTrashRestoreRequest':
          return PhotosTrashRestoreRequest.fromJson(value);
        case 'PhotosUploadCheckRequest':
          return PhotosUploadCheckRequest.fromJson(value);
        case 'PhotosUploadCheckRequestAssetsInner':
          return PhotosUploadCheckRequestAssetsInner.fromJson(value);
        case 'PhotosUploadCheckResult':
          return PhotosUploadCheckResult.fromJson(value);
        case 'PhotosUploadCheckResultResultsInner':
          return PhotosUploadCheckResultResultsInner.fromJson(value);
        case 'PhotosUploadResult':
          return PhotosUploadResult.fromJson(value);
        case 'ProtectionOverviewView':
          return ProtectionOverviewView.fromJson(value);
        case 'ProtectionPartitionView':
          return ProtectionPartitionView.fromJson(value);
        case 'PushDevice':
          return PushDevice.fromJson(value);
        case 'PushDeviceSpec':
          return PushDeviceSpec.fromJson(value);
        case 'PushDevicesList200Response':
          return PushDevicesList200Response.fromJson(value);
        case 'RestorePreviewView':
          return RestorePreviewView.fromJson(value);
        case 'RestoreSubmitView':
          return RestoreSubmitView.fromJson(value);
        case 'RootGrantView':
          return RootGrantView.fromJson(value);
        case 'RootView':
          return RootView.fromJson(value);
        case 'RootsFolderCreateRequest':
          return RootsFolderCreateRequest.fromJson(value);
        case 'RootsFolderGrantRequest':
          return RootsFolderGrantRequest.fromJson(value);
        case 'RootsFolderGrantsList200Response':
          return RootsFolderGrantsList200Response.fromJson(value);
        case 'RootsFolderUpdateRequest':
          return RootsFolderUpdateRequest.fromJson(value);
        case 'RootsFoldersList200Response':
          return RootsFoldersList200Response.fromJson(value);
        case 'RootsGrantRequest':
          return RootsGrantRequest.fromJson(value);
        case 'RootsGrantsList200Response':
          return RootsGrantsList200Response.fromJson(value);
        case 'RootsList200Response':
          return RootsList200Response.fromJson(value);
        case 'RootsRegisterRequest':
          return RootsRegisterRequest.fromJson(value);
        case 'SMBAccountEffectView':
          return SMBAccountEffectView.fromJson(value);
        case 'SearchFolderPassView':
          return SearchFolderPassView.fromJson(value);
        case 'SearchHitView':
          return SearchHitView.fromJson(value);
        case 'SearchPolicyRequest':
          return SearchPolicyRequest.fromJson(value);
        case 'SearchPolicyResponse':
          return SearchPolicyResponse.fromJson(value);
        case 'SearchQueryRequest':
          return SearchQueryRequest.fromJson(value);
        case 'SearchReindexRequest':
          return SearchReindexRequest.fromJson(value);
        case 'SearchReindexView':
          return SearchReindexView.fromJson(value);
        case 'SearchResultView':
          return SearchResultView.fromJson(value);
        case 'SelftestDeviceView':
          return SelftestDeviceView.fromJson(value);
        case 'SelftestDevicesResponse':
          return SelftestDevicesResponse.fromJson(value);
        case 'SelftestLogView':
          return SelftestLogView.fromJson(value);
        case 'SelftestRunView':
          return SelftestRunView.fromJson(value);
        case 'SelftestScheduleDeleteResponse':
          return SelftestScheduleDeleteResponse.fromJson(value);
        case 'SelftestScheduleRequest':
          return SelftestScheduleRequest.fromJson(value);
        case 'SelftestScheduleView':
          return SelftestScheduleView.fromJson(value);
        case 'SelftestSchedulesResponse':
          return SelftestSchedulesResponse.fromJson(value);
        case 'SelftestTriggerRequest':
          return SelftestTriggerRequest.fromJson(value);
        case 'SetupBootstrapRequest':
          return SetupBootstrapRequest.fromJson(value);
        case 'SetupBootstrapResponse':
          return SetupBootstrapResponse.fromJson(value);
        case 'SetupComplete200Response':
          return SetupComplete200Response.fromJson(value);
        case 'SetupCompleteRequest':
          return SetupCompleteRequest.fromJson(value);
        case 'SetupNasRequest':
          return SetupNasRequest.fromJson(value);
        case 'SetupNetworkRequest':
          return SetupNetworkRequest.fromJson(value);
        case 'SetupNetworkStep':
          return SetupNetworkStep.fromJson(value);
        case 'SetupPublicState':
          return SetupPublicState.fromJson(value);
        case 'SetupState':
          return SetupState.fromJson(value);
        case 'SetupStep':
          return SetupStep.fromJson(value);
        case 'SetupStorageChooseRequest':
          return SetupStorageChooseRequest.fromJson(value);
        case 'SetupStorageDevice':
          return SetupStorageDevice.fromJson(value);
        case 'SetupStorageList200Response':
          return SetupStorageList200Response.fromJson(value);
        case 'SetupStorageSpaceRequest':
          return SetupStorageSpaceRequest.fromJson(value);
        case 'SetupStorageSpaceStep':
          return SetupStorageSpaceStep.fromJson(value);
        case 'SetupStorageStep':
          return SetupStorageStep.fromJson(value);
        case 'SetupTimezoneRequest':
          return SetupTimezoneRequest.fromJson(value);
        case 'SharingBindingCreate':
          return SharingBindingCreate.fromJson(value);
        case 'SharingBindingCreatedResponse':
          return SharingBindingCreatedResponse.fromJson(value);
        case 'SharingBindingDeleteView':
          return SharingBindingDeleteView.fromJson(value);
        case 'SharingBindingDeleteViewDrain':
          return SharingBindingDeleteViewDrain.fromJson(value);
        case 'SharingBindingDeleteViewLastBindingDisposition':
          return SharingBindingDeleteViewLastBindingDisposition.fromJson(value);
        case 'SharingBindingDeleteViewLastBindingDispositionInstancesInner':
          return SharingBindingDeleteViewLastBindingDispositionInstancesInner.fromJson(value);
        case 'SharingBindingView':
          return SharingBindingView.fromJson(value);
        case 'SharingBindingsResponse':
          return SharingBindingsResponse.fromJson(value);
        case 'SharingConflictWarning':
          return SharingConflictWarning.fromJson(value);
        case 'SharingConflictsResponse':
          return SharingConflictsResponse.fromJson(value);
        case 'SharingFTPSFTPApplyView':
          return SharingFTPSFTPApplyView.fromJson(value);
        case 'SharingFTPSFTPObservationView':
          return SharingFTPSFTPObservationView.fromJson(value);
        case 'SharingFTPSFTPObservationViewBindingsInner':
          return SharingFTPSFTPObservationViewBindingsInner.fromJson(value);
        case 'SharingFTPSFTPObservationViewConfig':
          return SharingFTPSFTPObservationViewConfig.fromJson(value);
        case 'SharingFTPSFTPObservationViewRenderedConfig':
          return SharingFTPSFTPObservationViewRenderedConfig.fromJson(value);
        case 'SharingFTPSFTPObservationViewRenderedUsers':
          return SharingFTPSFTPObservationViewRenderedUsers.fromJson(value);
        case 'SharingFTPSFTPObservationViewUsers':
          return SharingFTPSFTPObservationViewUsers.fromJson(value);
        case 'SharingFTPSFTPUserEditView':
          return SharingFTPSFTPUserEditView.fromJson(value);
        case 'SharingFTPSFTPUserSet':
          return SharingFTPSFTPUserSet.fromJson(value);
        case 'SharingFTPSFTPUserView':
          return SharingFTPSFTPUserView.fromJson(value);
        case 'SharingFTPSFTPUsersView':
          return SharingFTPSFTPUsersView.fromJson(value);
        case 'SharingFolderCreate':
          return SharingFolderCreate.fromJson(value);
        case 'SharingFolderUpdate':
          return SharingFolderUpdate.fromJson(value);
        case 'SharingFolderView':
          return SharingFolderView.fromJson(value);
        case 'SharingFoldersList200Response':
          return SharingFoldersList200Response.fromJson(value);
        case 'SharingGerberaContainer':
          return SharingGerberaContainer.fromJson(value);
        case 'SharingGerberaDeployReceipt':
          return SharingGerberaDeployReceipt.fromJson(value);
        case 'SharingGerberaFace':
          return SharingGerberaFace.fromJson(value);
        case 'SharingGerberaL2':
          return SharingGerberaL2.fromJson(value);
        case 'SharingGerberaL3':
          return SharingGerberaL3.fromJson(value);
        case 'SharingGerberaObservation':
          return SharingGerberaObservation.fromJson(value);
        case 'SharingGerberaOccupancy':
          return SharingGerberaOccupancy.fromJson(value);
        case 'SharingGerberaPlanReceipt':
          return SharingGerberaPlanReceipt.fromJson(value);
        case 'SharingGerberaPlanRequest':
          return SharingGerberaPlanRequest.fromJson(value);
        case 'SharingGerberaSource':
          return SharingGerberaSource.fromJson(value);
        case 'SharingInstanceImpact':
          return SharingInstanceImpact.fromJson(value);
        case 'SharingInstanceListView':
          return SharingInstanceListView.fromJson(value);
        case 'SharingInstancesResponse':
          return SharingInstancesResponse.fromJson(value);
        case 'SharingS3GatewayBucket':
          return SharingS3GatewayBucket.fromJson(value);
        case 'SharingS3GatewayBucketProbe':
          return SharingS3GatewayBucketProbe.fromJson(value);
        case 'SharingS3GatewayEndpoint':
          return SharingS3GatewayEndpoint.fromJson(value);
        case 'SharingS3GatewayEvidence':
          return SharingS3GatewayEvidence.fromJson(value);
        case 'SharingS3GatewayGrant':
          return SharingS3GatewayGrant.fromJson(value);
        case 'SharingS3GatewayL1':
          return SharingS3GatewayL1.fromJson(value);
        case 'SharingS3GatewayL2':
          return SharingS3GatewayL2.fromJson(value);
        case 'SharingS3GatewayL3':
          return SharingS3GatewayL3.fromJson(value);
        case 'SharingS3GatewayObservation':
          return SharingS3GatewayObservation.fromJson(value);
        case 'SharingS3GatewayPlanReceipt':
          return SharingS3GatewayPlanReceipt.fromJson(value);
        case 'SharingS3GatewayPlanRequest':
          return SharingS3GatewayPlanRequest.fromJson(value);
        case 'SharingS3GatewayTLS':
          return SharingS3GatewayTLS.fromJson(value);
        case 'SnapshotCapabilities200Response':
          return SnapshotCapabilities200Response.fromJson(value);
        case 'SnapshotCapabilityView':
          return SnapshotCapabilityView.fromJson(value);
        case 'SnapshotCreateView':
          return SnapshotCreateView.fromJson(value);
        case 'SnapshotEntriesResponse':
          return SnapshotEntriesResponse.fromJson(value);
        case 'SnapshotEntryView':
          return SnapshotEntryView.fromJson(value);
        case 'SnapshotListResponse':
          return SnapshotListResponse.fromJson(value);
        case 'SnapshotNodeView':
          return SnapshotNodeView.fromJson(value);
        case 'SnapshotOperationView':
          return SnapshotOperationView.fromJson(value);
        case 'SnapshotRestorePlan':
          return SnapshotRestorePlan.fromJson(value);
        case 'SnapshotRestorePreviewView':
          return SnapshotRestorePreviewView.fromJson(value);
        case 'SnapshotRestoreSubmitView':
          return SnapshotRestoreSubmitView.fromJson(value);
        case 'SnapshotScopeItem':
          return SnapshotScopeItem.fromJson(value);
        case 'StatusHistoryView':
          return StatusHistoryView.fromJson(value);
        case 'StatusSampleView':
          return StatusSampleView.fromJson(value);
        case 'StatusView':
          return StatusView.fromJson(value);
        case 'StorageBackendFSCapacityView':
          return StorageBackendFSCapacityView.fromJson(value);
        case 'StorageCapacityAggregateView':
          return StorageCapacityAggregateView.fromJson(value);
        case 'StorageCreateDiskRequest':
          return StorageCreateDiskRequest.fromJson(value);
        case 'StorageCreateRedundantSpaceRequest':
          return StorageCreateRedundantSpaceRequest.fromJson(value);
        case 'StorageDestroyOutcomeView':
          return StorageDestroyOutcomeView.fromJson(value);
        case 'StorageDestroyPlanView':
          return StorageDestroyPlanView.fromJson(value);
        case 'StorageDestroyPrecheckView':
          return StorageDestroyPrecheckView.fromJson(value);
        case 'StorageDestroyRequest':
          return StorageDestroyRequest.fromJson(value);
        case 'StorageDiskInitOutcomeView':
          return StorageDiskInitOutcomeView.fromJson(value);
        case 'StorageDiskInitRequest':
          return StorageDiskInitRequest.fromJson(value);
        case 'StorageDiskView':
          return StorageDiskView.fromJson(value);
        case 'StorageDisksResponse':
          return StorageDisksResponse.fromJson(value);
        case 'StorageGrantDelete200Response':
          return StorageGrantDelete200Response.fromJson(value);
        case 'StorageGrantInheritanceView':
          return StorageGrantInheritanceView.fromJson(value);
        case 'StorageGrantView':
          return StorageGrantView.fromJson(value);
        case 'StorageGrantsView':
          return StorageGrantsView.fromJson(value);
        case 'StorageInitSpaceView':
          return StorageInitSpaceView.fromJson(value);
        case 'StorageMigrateRequest':
          return StorageMigrateRequest.fromJson(value);
        case 'StorageMigrationView':
          return StorageMigrationView.fromJson(value);
        case 'StorageOptionView':
          return StorageOptionView.fromJson(value);
        case 'StoragePartitionReceiptView':
          return StoragePartitionReceiptView.fromJson(value);
        case 'StoragePlanRequest':
          return StoragePlanRequest.fromJson(value);
        case 'StoragePlanView':
          return StoragePlanView.fromJson(value);
        case 'StorageQuotaRequest':
          return StorageQuotaRequest.fromJson(value);
        case 'StorageQuotaUsageView':
          return StorageQuotaUsageView.fromJson(value);
        case 'StorageQuotaView':
          return StorageQuotaView.fromJson(value);
        case 'StorageRedundantMemberSpec':
          return StorageRedundantMemberSpec.fromJson(value);
        case 'StorageRedundantSpaceOutcomeView':
          return StorageRedundantSpaceOutcomeView.fromJson(value);
        case 'StorageScanView':
          return StorageScanView.fromJson(value);
        case 'StorageSpaceBindingView':
          return StorageSpaceBindingView.fromJson(value);
        case 'StorageSpaceDetailView':
          return StorageSpaceDetailView.fromJson(value);
        case 'StorageSpaceOutcomeView':
          return StorageSpaceOutcomeView.fromJson(value);
        case 'StorageSpaceRelationView':
          return StorageSpaceRelationView.fromJson(value);
        case 'StorageSpaceTopologyEntryView':
          return StorageSpaceTopologyEntryView.fromJson(value);
        case 'StorageSpaceTopologyView':
          return StorageSpaceTopologyView.fromJson(value);
        case 'StorageSpaceView':
          return StorageSpaceView.fromJson(value);
        case 'StorageSpacesList200Response':
          return StorageSpacesList200Response.fromJson(value);
        case 'StorageZFSExport200Response':
          return StorageZFSExport200Response.fromJson(value);
        case 'StorageZFSImportExported200Response':
          return StorageZFSImportExported200Response.fromJson(value);
        case 'SupportExportRequest':
          return SupportExportRequest.fromJson(value);
        case 'SupportExportResponse':
          return SupportExportResponse.fromJson(value);
        case 'SupportStatusResponse':
          return SupportStatusResponse.fromJson(value);
        case 'SyncAuthorizeDeletionResult':
          return SyncAuthorizeDeletionResult.fromJson(value);
        case 'SyncConflictSelection':
          return SyncConflictSelection.fromJson(value);
        case 'SyncConflictView':
          return SyncConflictView.fromJson(value);
        case 'SyncConflictsResponse':
          return SyncConflictsResponse.fromJson(value);
        case 'SyncEndpointCapabilitiesView':
          return SyncEndpointCapabilitiesView.fromJson(value);
        case 'SyncEndpointCapabilityFacts':
          return SyncEndpointCapabilityFacts.fromJson(value);
        case 'SyncEndpointCreate':
          return SyncEndpointCreate.fromJson(value);
        case 'SyncEndpointRef':
          return SyncEndpointRef.fromJson(value);
        case 'SyncEndpointView':
          return SyncEndpointView.fromJson(value);
        case 'SyncEndpointsListResponse':
          return SyncEndpointsListResponse.fromJson(value);
        case 'SyncFilterSpec':
          return SyncFilterSpec.fromJson(value);
        case 'SyncJobAuthorizeDeletionRequest':
          return SyncJobAuthorizeDeletionRequest.fromJson(value);
        case 'SyncJobFactView':
          return SyncJobFactView.fromJson(value);
        case 'SyncJobSpec':
          return SyncJobSpec.fromJson(value);
        case 'SyncJobSummary':
          return SyncJobSummary.fromJson(value);
        case 'SyncJobView':
          return SyncJobView.fromJson(value);
        case 'SyncJobsListResponse':
          return SyncJobsListResponse.fromJson(value);
        case 'SyncListRuns200Response':
          return SyncListRuns200Response.fromJson(value);
        case 'SyncModeGate':
          return SyncModeGate.fromJson(value);
        case 'SyncOverviewView':
          return SyncOverviewView.fromJson(value);
        case 'SyncPreview':
          return SyncPreview.fromJson(value);
        case 'SyncPreviewItem':
          return SyncPreviewItem.fromJson(value);
        case 'SyncRebaselineCoverage':
          return SyncRebaselineCoverage.fromJson(value);
        case 'SyncRebaselineResult':
          return SyncRebaselineResult.fromJson(value);
        case 'SyncResolveInput':
          return SyncResolveInput.fromJson(value);
        case 'SyncResolveResult':
          return SyncResolveResult.fromJson(value);
        case 'SyncResolvedConflict':
          return SyncResolvedConflict.fromJson(value);
        case 'SyncRunAccepted':
          return SyncRunAccepted.fromJson(value);
        case 'SyncRunView':
          return SyncRunView.fromJson(value);
        case 'SystemLogEntry':
          return SystemLogEntry.fromJson(value);
        case 'SystemLogPage':
          return SystemLogPage.fromJson(value);
        case 'TempView':
          return TempView.fromJson(value);
        case 'TotpCodeRequest':
          return TotpCodeRequest.fromJson(value);
        case 'TotpEnableResponse':
          return TotpEnableResponse.fromJson(value);
        case 'TotpSetupResponse':
          return TotpSetupResponse.fromJson(value);
        case 'TotpStatusResponse':
          return TotpStatusResponse.fromJson(value);
        case 'TrashBatchSubmitRequest':
          return TrashBatchSubmitRequest.fromJson(value);
        case 'TrashBatchSubmitRequestItemsInner':
          return TrashBatchSubmitRequestItemsInner.fromJson(value);
        case 'TrashCandidate':
          return TrashCandidate.fromJson(value);
        case 'TrashCandidates200Response':
          return TrashCandidates200Response.fromJson(value);
        case 'TrashEntries200Response':
          return TrashEntries200Response.fromJson(value);
        case 'TrashEntry':
          return TrashEntry.fromJson(value);
        case 'TrashPolicyRequest':
          return TrashPolicyRequest.fromJson(value);
        case 'TrashPolicyResponse':
          return TrashPolicyResponse.fromJson(value);
        case 'TrashPurgeView':
          return TrashPurgeView.fromJson(value);
        case 'TrashSubmitRequest':
          return TrashSubmitRequest.fromJson(value);
        case 'UploadAdjudicateRequest':
          return UploadAdjudicateRequest.fromJson(value);
        case 'UploadSessionView':
          return UploadSessionView.fromJson(value);
        case 'UpsView':
          return UpsView.fromJson(value);
        case 'UserAccountView':
          return UserAccountView.fromJson(value);
        case 'UserDeletionHoldingsView':
          return UserDeletionHoldingsView.fromJson(value);
        case 'UserDeletionHoldingsViewLifecycle':
          return UserDeletionHoldingsViewLifecycle.fromJson(value);
        case 'VersionNoteView':
          return VersionNoteView.fromJson(value);
        case 'VersionSourceView':
          return VersionSourceView.fromJson(value);
        case 'VersionSources200Response':
          return VersionSources200Response.fromJson(value);
        case 'VersionsOverviewView':
          return VersionsOverviewView.fromJson(value);
        default:
          dynamic match;
          if (value is List && (match = _regList.firstMatch(targetType)?.group(1)) != null) {
            return value
              .map<dynamic>((dynamic v) => fromJson(v, match, growable: growable,))
              .toList(growable: growable);
          }
          if (value is Set && (match = _regSet.firstMatch(targetType)?.group(1)) != null) {
            return value
              .map<dynamic>((dynamic v) => fromJson(v, match, growable: growable,))
              .toSet();
          }
          if (value is Map && (match = _regMap.firstMatch(targetType)?.group(1)) != null) {
            return Map<String, dynamic>.fromIterables(
              value.keys.cast<String>(),
              value.values.map<dynamic>((dynamic v) => fromJson(v, match, growable: growable,)),
            );
          }
      }
    } on Exception catch (error, trace) {
      throw ApiException.withInner(HttpStatus.internalServerError, 'Exception during deserialization.', error, trace,);
    }
    throw ApiException(HttpStatus.internalServerError, 'Could not find a suitable class for deserialization',);
  }
}

/// Primarily intended for use in an isolate.
class DeserializationMessage {
  const DeserializationMessage({
    required this.json,
    required this.targetType,
    this.growable = false,
  });

  /// The JSON value to deserialize.
  final String json;

  /// Target type to deserialize to.
  final String targetType;

  /// Whether to make deserialized lists or maps growable.
  final bool growable;
}

/// Primarily intended for use in an isolate.
Future<dynamic> decodeAsync(DeserializationMessage message) async {
  // Remove all spaces. Necessary for regular expressions as well.
  final targetType = message.targetType.replaceAll(' ', '');

  // If the expected target type is String, nothing to do...
  return targetType == 'String'
    ? message.json
    : json.decode(message.json);
}

/// Primarily intended for use in an isolate.
Future<dynamic> deserializeAsync(DeserializationMessage message) async {
  // Remove all spaces. Necessary for regular expressions as well.
  final targetType = message.targetType.replaceAll(' ', '');

  // If the expected target type is String, nothing to do...
  return targetType == 'String'
    ? message.json
    : ApiClient.fromJson(
        json.decode(message.json),
        targetType,
        growable: message.growable,
      );
}

/// Primarily intended for use in an isolate.
Future<String> serializeAsync(Object? value) async => value == null ? '' : json.encode(value);
