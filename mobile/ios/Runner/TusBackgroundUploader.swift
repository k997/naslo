import Foundation
import Flutter
import CryptoKit

/// Real background photo upload on iOS (naslo-qn3e): queued LOCAL files
/// transfer inside a background `URLSession`, speaking the SAME TUS contract
/// the foreground Flutter engine speaks (the server is the single truth —
/// there is no second upload protocol).
///
/// Per queued photo the session walks the TUS legs natively:
///   1. POST /api/v1/uploads/ (Tus-Resumable / Upload-Length /
///      Upload-Metadata) → the Location header is the session uid;
///   2. HEAD the session → Upload-Offset is the server frontier (the sole
///      progress authority);
///   3. PATCH the remaining slice (an on-disk chunk file, so the background
///      session can stream it) with Upload-Offset; a 204 answer's
///      Upload-Offset advances the frontier;
///   4. the frontier reaching Upload-Length publishes the object
///      server-side (the server's inline-publish contract at the final
///      PATCH). The Dart side then RE-READS the session state before
///      marking the row committed — an OS-reported task end is never read
///      as "published".
///
/// What crosses the bridge: the LOCAL file path plus the request facts the
/// foreground session already holds (base URL, root id, target path, size,
/// session cookie, CSRF token) — never the queue, never a second store.
/// The authenticated identity is the one the vault restored; a 401/403 on
/// any leg fails the task and the Dart side refuses the run (session
/// revocation is never bypassed by resuming).
final class TusBackgroundUploader: NSObject {
  static let sessionIdentifier = "dev.naslo.photobackup"

  private let channel: FlutterMethodChannel
  private var session: URLSession?
  /// task identifier → the queued photo it serves (the bridge's task id is
  /// the correlation; the queue facts stay in Dart).
  private var pending: [Int: PendingUpload] = [:]

  private struct PendingUpload {
    let taskId: String
    let fileURL: URL
    let baseURL: URL
    let rootId: String
    let targetRel: String
    /// The create-time whole-file SHA-256 (hex) — the tus creation
    /// contract's mandatory digest key (same shape the Dart leg sends;
    /// its absence makes the server refuse every creation typed,
    /// naslo-yytc).
    let sha256Hex: String
    let totalSize: Int64
    var offset: Int64
    var sessionPath: String?
    let cookie: String
    let csrf: String
  }

  init(controller: FlutterViewController) {
    channel = FlutterMethodChannel(name: "dev.naslo/photos-backup", binaryMessenger: controller.binaryMessenger)
    super.init()
    channel.setMethodCallHandler { [weak self] call, result in
      self?.handle(call, result: result)
    }
  }

  /// The background session is created lazily and pinned to ONE identifier:
  /// relaunching the app reconnects to the system-side session (the
  /// in-flight transfers survive).
  private func ensureSession() -> URLSession {
    if let session = session {
      return session
    }
    let configuration = URLSessionConfiguration.background(withIdentifier: Self.sessionIdentifier)
    configuration.isDiscretionary = false
    configuration.sessionSendsLaunchEvents = true
    // waitsForConnectivity lets a transfer ride out network changes
    // instead of failing at the first refusal.
    configuration.waitsForConnectivity = true
    let created = URLSession(
      configuration: configuration, delegate: self, delegateQueue: nil)
    session = created
    return created
  }

  private func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "enqueue":
      enqueue(call.arguments, result: result)
    case "cancel":
      let live = session
      live?.getAllTasks { tasks in
        tasks.forEach { $0.cancel() }
      }
      pending.removeAll()
      result(nil)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func enqueue(_ arguments: Any?, result: @escaping FlutterResult) {
    guard let args = arguments as? [String: Any],
      let taskId = args["taskId"] as? String,
      let filePath = args["filePath"] as? String,
      let baseURLString = args["baseUrl"] as? String,
      let baseURL = URL(string: baseURLString),
      let rootId = args["rootId"] as? String,
      let targetRel = args["targetRel"] as? String,
      let cookie = args["cookie"] as? String,
      let csrf = args["csrf"] as? String
    else {
      result(
        FlutterError(code: "BACKUP_BAD_REQUEST", message: "missing upload facts", details: nil))
      return
    }
    let totalSize: Int64
    if let value = args["totalSize"] as? Int64 {
      totalSize = value
    } else if let value = args["totalSize"] as? Int {
      totalSize = Int64(value)
    } else if let value = args["totalSize"] as? NSNumber {
      totalSize = value.int64Value
    } else {
      result(
        FlutterError(code: "BACKUP_BAD_REQUEST", message: "missing total size", details: nil))
      return
    }
    let fileURL = URL(fileURLWithPath: filePath)
    guard FileManager.default.fileExists(atPath: fileURL.path) else {
      // The materialized copy vanished (OS purge): the Dart side owns the
      // row; the native side refuses typed, never fabricates a transfer.
      result(
        FlutterError(code: "BACKUP_FILE_GONE", message: "the local copy is gone", details: nil))
      return
    }
    // The digest is computed HERE (streamed, 1 MiB windows — nothing
    // file-sized is held whole) because the queue row's digest is a
    // resume anchor the Dart side stores only AFTER a successful create;
    // at handoff time it is still null.
    let digest: String
    do {
      digest = try sha256Hex(fileURL)
    } catch {
      result(
        FlutterError(
          code: "BACKUP_UNREADABLE", message: "cannot digest the local copy",
          details: nil))
      return
    }
    let upload = PendingUpload(
      taskId: taskId,
      fileURL: fileURL,
      baseURL: baseURL,
      rootId: rootId,
      targetRel: targetRel,
      sha256Hex: digest,
      totalSize: totalSize,
      offset: 0,
      sessionPath: nil,
      cookie: cookie,
      csrf: csrf
    )
    startCreate(upload)
    result(true)
  }

  // MARK: - TUS legs

  /// Leg 1: create the TUS session (a background data task).
  private func startCreate(_ upload: PendingUpload) {
    var request = URLRequest(url: upload.baseURL.appendingPathComponent("/api/v1/uploads/"))
    request.httpMethod = "POST"
    request.setValue("1.0.0", forHTTPHeaderField: "Tus-Resumable")
    request.setValue(String(upload.totalSize), forHTTPHeaderField: "Upload-Length")
    // The three-key metadata shape the Dart leg sends (naslo-yytc): the
    // digest key is mandatory server-side (creation refuses typed
    // without it); values ride base64 like every tus metadata value.
    request.setValue(
      "rootId \(b64(upload.rootId)),path \(b64(upload.targetRel)),sha256 \(b64(upload.sha256Hex))",
      forHTTPHeaderField: "Upload-Metadata")
    request.setValue("application/json", forHTTPHeaderField: "Accept")
    request.setValue(upload.cookie, forHTTPHeaderField: "Cookie")
    request.setValue(upload.csrf, forHTTPHeaderField: "X-CSRF-Token")
    let task = ensureSession().dataTask(with: request)
    pending[task.taskIdentifier] = upload
    task.resume()
  }

  /// Leg 2: the server frontier (HEAD).
  private func startHead(_ upload: PendingUpload, sessionPath: String) {
    var request = URLRequest(url: upload.baseURL.appendingPathComponent(sessionPath))
    request.httpMethod = "HEAD"
    request.setValue("1.0.0", forHTTPHeaderField: "Tus-Resumable")
    request.setValue(upload.cookie, forHTTPHeaderField: "Cookie")
    let task = ensureSession().dataTask(with: request)
    pending[task.taskIdentifier] = upload
    task.resume()
  }

  /// Leg 3: PATCH the remaining slice. The background session streams a
  /// FILE, so the remaining bytes are materialized as a slice file first.
  private func startPatch(_ upload: PendingUpload) {
    guard let sessionPath = upload.sessionPath else {
      report(upload, state: "failed", reason: "the upload has no session")
      return
    }
    guard upload.offset < upload.totalSize else {
      // The frontier is already final: the Dart side's read-back decides
      // the row; the native side never claims the publish itself.
      report(upload, state: "committed")
      return
    }
    let sliceURL = upload.fileURL.appendingPathExtension("slice-\(upload.offset)")
    do {
      if FileManager.default.fileExists(atPath: sliceURL.path) {
        try FileManager.default.removeItem(at: sliceURL)
      }
      try makeSlice(source: upload.fileURL, from: upload.offset, to: sliceURL)
    } catch {
      report(
        upload, state: "failed",
        reason: "slice materialization failed: \(error.localizedDescription)")
      return
    }
    var request = URLRequest(url: upload.baseURL.appendingPathComponent(sessionPath))
    request.httpMethod = "PATCH"
    request.setValue("1.0.0", forHTTPHeaderField: "Tus-Resumable")
    request.setValue("application/offset+octet-stream", forHTTPHeaderField: "Content-Type")
    request.setValue(String(upload.offset), forHTTPHeaderField: "Upload-Offset")
    request.setValue(upload.cookie, forHTTPHeaderField: "Cookie")
    request.setValue(upload.csrf, forHTTPHeaderField: "X-CSRF-Token")
    let task = ensureSession().uploadTask(with: request, fromFile: sliceURL)
    pending[task.taskIdentifier] = upload
    task.resume()
  }

  private func makeSlice(source: URL, from offset: Int64, to destination: URL) throws {
    // Streamed copy in 1 MiB windows (naslo-txeb): the remaining bytes
    // are NEVER held whole — readToEnd() would materialize the entire
    // tail in memory and a large video OOMs the extension budget.
    // readData(ofLength:) keeps the iOS 13 deployment floor.
    let handle = try FileHandle(forReadingFrom: source)
    defer { try? handle.close() }
    try handle.seek(toOffset: UInt64(offset))
    guard FileManager.default.createFile(atPath: destination.path, contents: nil) else {
      throw NSError(
        domain: "naslo.tus", code: 1,
        userInfo: [NSLocalizedDescriptionKey: "cannot create the slice file"])
    }
    let out = try FileHandle(forWritingTo: destination)
    defer { try? out.close() }
    while true {
      let chunk = handle.readData(ofLength: 1 << 20)
      if chunk.isEmpty { break }
      out.write(chunk)
    }
  }

  /// The create-time whole-file SHA-256 as lowercase hex (streamed,
  /// 1 MiB windows — same discipline as makeSlice).
  private func sha256Hex(_ fileURL: URL) throws -> String {
    let handle = try FileHandle(forReadingFrom: fileURL)
    defer { try? handle.close() }
    var hasher = SHA256()
    while true {
      let chunk = handle.readData(ofLength: 1 << 20)
      if chunk.isEmpty { break }
      hasher.update(data: chunk)
    }
    return hasher.map { String(format: "%02x", $0) }.joined()
  }

  private func b64(_ value: String) -> String {
    Data(value.utf8).base64EncodedString()
  }

  /// The REAL background fact for the conditions probe: the pinned session
  /// holds in-flight tasks (the system will continue them in the granted
  /// window). A session that exists with nothing in flight is not a
  /// background claim.
  func hasInFlightTasks() -> Bool {
    let semaphore = DispatchSemaphore(value: 0)
    var inFlight = false
    ensureSession().getAllTasks { tasks in
      inFlight = !tasks.isEmpty
      semaphore.signal()
    }
    _ = semaphore.wait(timeout: .now() + 1.0)
    return inFlight
  }

  private func report(_ upload: PendingUpload, state: String, reason: String? = nil) {
    var args: [String: Any] = ["taskId": upload.taskId, "state": state]
    if let reason = reason {
      args["reason"] = reason
    }
    channel.invokeMethod("taskState", arguments: args)
  }
}

extension TusBackgroundUploader: URLSessionDataDelegate, URLSessionTaskDelegate {
  func urlSession(
    _ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?
  ) {
    guard let upload = pending.removeValue(forKey: task.taskIdentifier) else { return }
    if let error = error {
      // A transport/window failure: the row stays queued in Dart with its
      // server anchors; the next window resumes from the frontier. An
      // OS-reported end is never folded into a publish.
      report(upload, state: "interrupted", reason: error.localizedDescription)
      return
    }
    guard let http = task.response as? HTTPURLResponse else {
      report(upload, state: "interrupted", reason: "no response")
      return
    }
    if http.statusCode == 401 || http.statusCode == 403 {
      // Session revocation / permission change: the run refuses; nothing
      // is retried with a dead identity.
      report(
        upload, state: "failed",
        reason: "the session is not usable (HTTP \(http.statusCode))")
      return
    }
    if http.statusCode >= 400 {
      report(upload, state: "failed", reason: "HTTP \(http.statusCode)")
      return
    }
    if upload.sessionPath == nil {
      // Leg 1 answered: the Location header is the session uid.
      guard let location = http.value(forHTTPHeaderField: "Location"),
        let path = URL(string: location, relativeTo: upload.baseURL)?.path
      else {
        report(upload, state: "failed", reason: "the create answer carried no session")
        return
      }
      startHead(upload, sessionPath: path)
      return
    }
    // Legs 2/3 answered: the response's Upload-Offset is the new frontier.
    if let offset = http.value(forHTTPHeaderField: "Upload-Offset"),
      let value = Int64(offset),
      value > upload.offset
    {
      var advanced = upload
      advanced.offset = value
      startPatch(advanced)
      return
    }
    // No advance (a HEAD on an already-final session): the read-back leg
    // decides; the native side reports the frontier fact.
    report(upload, state: "committed")
  }

  /// The system woke the app for background-session events: the Dart side
  /// must be told so it can reconcile (the store is the fact source).
  func urlSessionDidFinishEvents(forBackgroundURLSession session: URLSession) {
    channel.invokeMethod("sessionEventsFinished", arguments: nil)
  }
}
