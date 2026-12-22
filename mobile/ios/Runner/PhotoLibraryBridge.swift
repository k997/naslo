import Flutter
import Foundation
import Photos

/// The native photo-library binding (naslo-vkff), channel `dev.naslo/photos`.
///
/// Speaks the seam's vocabulary only: an access observation, albums, one
/// page of assets per album (opaque localIdentifiers + display anchors),
/// and materialization of the ORIGINAL bytes into the caller's scratch
/// directory. Nothing here knows about NAS, sessions, or uploads.
///
/// ACCESS IS REPORTED, NEVER ASSUMED (acceptance: 权限如实呈现):
///  - .authorized -> granted; .limited (iOS 14+ "Selected Photos") ->
///    limited, a first-class state that is never folded into
///    granted/denied; .denied/.restricted -> denied; .notDetermined ->
///    prompt (the Dart side then requests, which shows the system sheet).
///
/// Materialization writes the asset resource's ORIGINAL bytes
/// (PHAssetResourceManager - no re-encoding, which is what the upload
/// digest anchors to). The library resource is NEVER treated as a
/// permanently readable file path: every upload materializes fresh, and
/// an iCloud-only or vanished asset refuses typed (ASSET_MISSING).
///
/// iOS exposes no public original-file size at listing time, so
/// `byteSize` is reported as 0: the queue treats it as display metadata
/// (the resume identity anchor is the digest, re-proven over the
/// materialized bytes) - never invented.
final class PhotoLibraryBridge: NSObject {
  private let channel: FlutterMethodChannel
  private static let allAlbums = "__all__"

  init(controller: FlutterViewController) {
    channel = FlutterMethodChannel(name: "dev.naslo/photos", binaryMessenger: controller.binaryMessenger)
    super.init()
    channel.setMethodCallHandler { [weak self] call, result in
      self?.handle(call, result: result)
    }
  }

  private func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "access":
      result(["state": Self.observedAccess()])
    case "requestAccess":
      PHPhotoLibrary.requestAuthorization(for: .readOnly) { _ in
        DispatchQueue.main.async { result(["state": Self.observedAccess()]) }
      }
    case "albums":
      albums(result)
    case "assets":
      assets(call, result: result)
    case "materialize":
      materialize(call, result: result)
    case "release":
      if let args = call.arguments as? [String: String], let path = args["path"] {
        try? FileManager.default.removeItem(atPath: path)
      }
      result(nil)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private static func observedAccess() -> String {
    switch PHPhotoLibrary.authorizationStatus(for: .readOnly) {
    case .authorized:
      return "granted"
    case .limited:
      return "limited"
    case .denied, .restricted:
      return "denied"
    case .notDetermined:
      return "prompt"
    @unknown default:
      return "denied"
    }
  }

  private func guardAccess(_ result: @escaping FlutterResult) -> Bool {
    let access = Self.observedAccess()
    if access == "granted" || access == "limited" {
      return true
    }
    result(FlutterError(
      code: "ACCESS_DENIED",
      message: "photo library access not granted",
      details: nil))
    return false
  }

  private func albums(_ result: @escaping FlutterResult) {
    guard guardAccess(result) else { return }
    var rows: [[String: Any]] = []
    for kind in [PHAssetCollectionType.album, .smartAlbum] {
      let collections = PHAssetCollection.fetchAssetCollections(
        with: kind, subtype: .any, options: nil)
      collections.enumerateObjects { collection, _, _ in
        let count = PHAsset.fetchAssets(in: collection, options: nil).count
        if count > 0, let name = collection.localizedTitle {
          rows.append([
            "id": collection.localIdentifier,
            "name": name,
            "assetCount": count,
          ])
        }
      }
    }
    result(rows)
  }

  private func assets(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    guard guardAccess(result) else { return }
    guard let args = call.arguments as? [String: Any],
      let albumId = args["albumId"] as? String
    else {
      result(FlutterError(code: "PHOTO_BAD_ARGS", message: "albumId required", details: nil))
      return
    }
    let offset = max((args["offset"] as? NSNumber)?.intValue ?? 0, 0)
    let limit = (args["limit"] as? NSNumber)?.intValue ?? 0
    let fetch: PHFetchResult<PHAsset>
    if albumId == Self.allAlbums {
      fetch = PHAsset.fetchAssets(with: nil)
    } else {
      let collections = PHAssetCollection.fetchAssetCollections(
        withLocalIdentifiers: [albumId], options: nil)
      guard let collection = collections.firstObject else {
        result(FlutterError(
          code: "ASSET_MISSING", message: "no such album", details: nil))
        return
      }
      fetch = PHAsset.fetchAssets(in: collection, options: nil)
    }
    let total = fetch.count
    let from = min(offset, total)
    let to = limit > 0 ? min(from + limit, total) : total
    var rows: [[String: Any]] = []
    for index in from..<to {
      rows.append(Self.row(for: fetch.object(at: index)))
    }
    result(rows)
  }

  private static func row(for asset: PHAsset) -> [String: Any] {
    let resources = PHAssetResource.assetResources(for: asset)
    let fileName = resources.first?.originalFilename ?? "asset"
    let modified = (asset.modificationDate ?? asset.creationDate ?? Date.distantPast)
      .timeIntervalSince1970
    return [
      "id": asset.localIdentifier,
      "fileName": fileName,
      "byteSize": 0,
      "modifiedAtMs": Int(modified * 1000),
    ]
  }

  private func materialize(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    guard guardAccess(result) else { return }
    guard let args = call.arguments as? [String: Any],
      let assetId = args["assetId"] as? String,
      let scratchDir = args["scratchDir"] as? String
    else {
      result(FlutterError(code: "PHOTO_BAD_ARGS", message: "assetId/scratchDir required", details: nil))
      return
    }
    let assets = PHAsset.fetchAssets(withLocalIdentifiers: [assetId], options: nil)
    guard let asset = assets.firstObject,
      let resource = PHAssetResource.assetResources(for: asset).first
    else {
      result(FlutterError(
        code: "ASSET_MISSING",
        message: "the library no longer resolves this asset",
        details: nil))
      return
    }
    let directory = URL(fileURLWithPath: scratchDir, isDirectory: true)
    do {
      try FileManager.default.createDirectory(
        at: directory, withIntermediateDirectories: true)
    } catch {
      result(FlutterError(code: "ASSET_MISSING", message: error.localizedDescription, details: nil))
      return
    }
    // localIdentifier contains slashes; keep the scratch name a single
    // path component (sanitize, never truncate the identity itself).
    let safeId = assetId.replacingOccurrences(of: "/", with: "_")
    let dest = directory.appendingPathComponent("\(safeId)-\(resource.originalFilename)")
    try? FileManager.default.removeItem(at: dest)
    PHAssetResourceManager.default().writeData(for: resource, toFile: dest, options: nil) {
      error in
      DispatchQueue.main.async {
        if let error = error {
          try? FileManager.default.removeItem(at: dest)
          result(FlutterError(
            code: "ASSET_MISSING", message: error.localizedDescription, details: nil))
        } else {
          result(["path": dest.path])
        }
      }
    }
  }
}
