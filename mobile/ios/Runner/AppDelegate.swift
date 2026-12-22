import Flutter
import UIKit
import UserNotifications
import MobileCoreServices

@main
@objc class AppDelegate: FlutterAppDelegate {
  private var files: NativeFilesBridge?
  private var photos: PhotoLibraryBridge?
  private var conditions: ExecutionConditionBridge?
  /// naslo-qn3e: the background photo-upload session. App-scoped (not
  /// per-controller): the pinned identifier reconnects to the system-side
  /// session when the app relaunches, so in-flight transfers survive.
  private var uploader: TusBackgroundUploader?
  /// The system's background-session completion handler, captured while
  /// the app is not running and replayed once Dart reconciled.
  private var backgroundSessionCompletion: (() -> Void)?
  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    UNUserNotificationCenter.current().delegate = self
    GeneratedPluginRegistrant.register(with: self)
    let started = super.application(application, didFinishLaunchingWithOptions: launchOptions)
    if let controller = window?.rootViewController as? FlutterViewController {
      files = NativeFilesBridge(controller: controller)
      // naslo-vkff: the photo-library binding (PhotoKit over the seam).
      photos = PhotoLibraryBridge(controller: controller)
      // naslo-qn3e: the real background transfer session (background
      // URLSession over the TUS contract the foreground engine speaks).
      let uploader = TusBackgroundUploader(controller: controller)
      self.uploader = uploader
      conditions = ExecutionConditionBridge(controller: controller, uploader: uploader)
    }
    return started
  }

  /// The system woke the app for background-session events: capture the
  /// completion handler; the uploader replays it once Dart has
  /// reconciled (the store is the fact source).
  func application(
    _ application: UIApplication,
    handleEventsForBackgroundURLSession identifier: String,
    completionHandler: @escaping () -> Void
  ) {
    guard identifier == TusBackgroundUploader.sessionIdentifier else {
      completionHandler()
      return
    }
    backgroundSessionCompletion = completionHandler
  }

  /// Dart reconciled the background-session events: replay the captured
  /// completion so the system can snapshot the app again.
  func completeBackgroundSessionEventsIfPending() {
    guard let completion = backgroundSessionCompletion else { return }
    backgroundSessionCompletion = nil
    completion()
  }
}

/// Local-file operations only. The extension has no NAS address, session, or
/// upload code; the authenticated main app asks the user for a destination.
private final class NativeFilesBridge: NSObject, UIDocumentPickerDelegate,
  UIImagePickerControllerDelegate, UINavigationControllerDelegate,
  UIDocumentInteractionControllerDelegate {
  private weak var controller: FlutterViewController?
  private let channel: FlutterMethodChannel
  private var selection: FlutterResult?
  private var viewer: UIDocumentInteractionController?
  private let worker = DispatchQueue(label: "dev.naslo.files")
  private let group = "group.dev.naslo.nasloMobile"

  init(controller: FlutterViewController) {
    self.controller = controller
    channel = FlutterMethodChannel(name: "dev.naslo/files", binaryMessenger: controller.binaryMessenger)
    super.init()
    channel.setMethodCallHandler { [weak self] call, result in
      self?.handle(call, result: result)
    }
  }

  private func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    guard let controller = controller else {
      result(FlutterError(code: "FILES_PLATFORM_UNAVAILABLE", message: "app controller unavailable", details: nil))
      return
    }
    switch call.method {
    case "ack":
      worker.async {
        do {
          guard let ids = call.arguments as? [String],
            let container = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: self.group) else {
            throw NSError(domain: "Files", code: 4, userInfo: [NSLocalizedDescriptionKey: "App Group unavailable"])
          }
          for id in ids {
            guard UUID(uuidString: id) != nil else {
              throw NSError(domain: "Files", code: 5, userInfo: [NSLocalizedDescriptionKey: "invalid handoff identity"])
            }
            let ready = container.appendingPathComponent("incoming/" + id + ".ready", isDirectory: true)
            if FileManager.default.fileExists(atPath: ready.path) {
              try FileManager.default.removeItem(at: ready)
            }
            guard !FileManager.default.fileExists(atPath: ready.path) else {
              throw NSError(domain: "Files", code: 5, userInfo: [NSLocalizedDescriptionKey: "handoff removal unobserved"])
            }
          }
          DispatchQueue.main.async { result(nil) }
        } catch {
          DispatchQueue.main.async {
            result(FlutterError(code: "FILES_ACK_FAILED", message: error.localizedDescription, details: nil))
          }
        }
      }
    case "drain":
      worker.async {
        do {
          let items = try self.drainGroup()
          DispatchQueue.main.async { result(items) }
        } catch {
          DispatchQueue.main.async {
            result(FlutterError(code: "FILES_IMPORT_FAILED", message: error.localizedDescription, details: nil))
          }
        }
      }
    case "pick", "capture":
      guard selection == nil, controller.presentedViewController == nil else {
        result(FlutterError(code: "FILES_BUSY", message: "another picker is open", details: nil))
        return
      }
      selection = result
      if call.method == "pick" {
        let picker = UIDocumentPickerViewController(documentTypes: [kUTTypeItem as String], in: .import)
        picker.delegate = self
        picker.allowsMultipleSelection = false
        controller.present(picker, animated: true)
      } else {
        guard UIImagePickerController.isSourceTypeAvailable(.camera) else {
          finish(nil, error: "camera unavailable")
          return
        }
        let picker = UIImagePickerController()
        picker.sourceType = .camera
        picker.delegate = self
        controller.present(picker, animated: true)
      }
    case "open", "share":
      do {
        guard let args = call.arguments as? [String: String], let path = args["path"] else {
          throw NSError(domain: "Files", code: 1, userInfo: [NSLocalizedDescriptionKey: "missing local path"])
        }
        let file = URL(fileURLWithPath: path).resolvingSymlinksInPath()
        let docs = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
          .appendingPathComponent("naslo").resolvingSymlinksInPath()
        let prefix = docs.path + "/"
        guard file.path.hasPrefix(prefix), FileManager.default.fileExists(atPath: file.path) else {
          throw NSError(domain: "Files", code: 2, userInfo: [NSLocalizedDescriptionKey: "not a completed download"])
        }
        let parts = String(file.path.dropFirst(prefix.count)).split(separator: "/")
        guard parts.count == 3, parts[1] == "downloads", !parts[2].hasSuffix(".part") else {
          throw NSError(domain: "Files", code: 2, userInfo: [NSLocalizedDescriptionKey: "not a completed download"])
        }
        if call.method == "share" {
          let sheet = UIActivityViewController(activityItems: [file], applicationActivities: nil)
          sheet.popoverPresentationController?.sourceView = controller.view
          sheet.popoverPresentationController?.sourceRect = controller.view.bounds
          controller.present(sheet, animated: true)
        } else {
          viewer = UIDocumentInteractionController(url: file)
          viewer?.delegate = self
          guard viewer?.presentPreview(animated: true) == true else {
            throw NSError(domain: "Files", code: 3, userInfo: [NSLocalizedDescriptionKey: "no system viewer"])
          }
        }
        result(nil)
      } catch {
        result(FlutterError(code: "FILES_PRESENT_FAILED", message: error.localizedDescription, details: nil))
      }
    default: result(FlutterMethodNotImplemented)
    }
  }

  private func materialize(_ source: URL) throws -> [String: String] {
    let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
      .appendingPathComponent("incoming/" + UUID().uuidString, isDirectory: true)
    try FileManager.default.createDirectory(at: base, withIntermediateDirectories: true)
    let name = source.lastPathComponent
    let dest = base.appendingPathComponent("payload")
    do {
      try FileManager.default.copyItem(at: source, to: dest)
      return ["path": dest.path, "displayName": name]
    } catch {
      try? FileManager.default.removeItem(at: base)
      throw error
    }
  }

  private func drainGroup() throws -> [[String: String]] {
    guard let container = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: group) else {
      throw NSError(domain: "Files", code: 4, userInfo: [NSLocalizedDescriptionKey: "App Group unavailable"])
    }
    let inbox = container.appendingPathComponent("incoming", isDirectory: true)
    if !FileManager.default.fileExists(atPath: inbox.path) { return [] }
    // Each extension write publishes one complete .ready directory atomically.
    // Files are imported before removing its manifest; half-written folders are ignored.
    var items: [[String: String]] = []
    for ready in try FileManager.default.contentsOfDirectory(at: inbox, includingPropertiesForKeys: nil)
      where ready.pathExtension == "ready" {
      let manifest = ready.appendingPathComponent("manifest.json")
      let data = try Data(contentsOf: manifest)
      guard let value = try JSONSerialization.jsonObject(with: data) as? [String: String],
        let name = value["displayName"], !name.isEmpty else {
        throw NSError(domain: "Files", code: 5, userInfo: [NSLocalizedDescriptionKey: "invalid share manifest"])
      }
      var item = try materialize(ready.appendingPathComponent("payload"))
      item["displayName"] = name
      item["handoffId"] = ready.deletingPathExtension().lastPathComponent
      items.append(item)
    }
    return items
  }

  private func finish(_ item: [String: String]?, error: String? = nil) {
    let result = selection
    selection = nil
    if let error = error {
      result?(FlutterError(code: "FILES_IMPORT_FAILED", message: error, details: nil))
    } else { result?(item) }
  }

  func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
    guard let source = urls.first else { finish(nil); return }
    worker.async {
      let scoped = source.startAccessingSecurityScopedResource()
      defer { if scoped { source.stopAccessingSecurityScopedResource() } }
      do {
        let item = try self.materialize(source)
        DispatchQueue.main.async { self.finish(item) }
      } catch {
        DispatchQueue.main.async { self.finish(nil, error: error.localizedDescription) }
      }
    }
  }

  func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) { finish(nil) }

  func imagePickerControllerDidCancel(_ picker: UIImagePickerController) {
    picker.dismiss(animated: true) { self.finish(nil) }
  }

  func imagePickerController(_ picker: UIImagePickerController,
    didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
    guard let image = info[.originalImage] as? UIImage else {
      picker.dismiss(animated: true) { self.finish(nil, error: "camera returned no image") }
      return
    }
    picker.dismiss(animated: true)
    worker.async {
      do {
        guard let data = image.jpegData(compressionQuality: 0.95) else {
          throw NSError(domain: "Files", code: 6, userInfo: [NSLocalizedDescriptionKey: "cannot encode camera image"])
        }
        let source = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".jpg")
        defer { try? FileManager.default.removeItem(at: source) }
        try data.write(to: source, options: .atomic)
        var item = try self.materialize(source)
        item["displayName"] = "camera.jpg"
        let captured = item
        DispatchQueue.main.async { self.finish(captured) }
      } catch {
        DispatchQueue.main.async { self.finish(nil, error: error.localizedDescription) }
      }
    }
  }

  func documentInteractionControllerViewControllerForPreview(_ controller: UIDocumentInteractionController)
    -> UIViewController { self.controller! }
}
