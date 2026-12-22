import UIKit
import MobileCoreServices

/// Handoff only: no credentials, host routing, or network operations here.
/// Open Naslo after saving, authenticate, and choose the target folder there.
final class ShareViewController: UIViewController {
  private let status = UILabel()
  private let save = UIButton(type: .system)

  override func viewDidLoad() {
    super.viewDidLoad()
    view.backgroundColor = .systemBackground
    status.text = "Save a local copy, then open Naslo to choose a NAS folder."
    status.numberOfLines = 0
    save.setTitle("Save for Naslo", for: .normal)
    save.addTarget(self, action: #selector(importFile), for: .touchUpInside)
    let cancel = UIButton(type: .system)
    cancel.setTitle("Cancel", for: .normal)
    cancel.addTarget(self, action: #selector(cancelShare), for: .touchUpInside)
    let stack = UIStackView(arrangedSubviews: [status, save, cancel])
    stack.axis = .vertical
    stack.spacing = 16
    stack.translatesAutoresizingMaskIntoConstraints = false
    view.addSubview(stack)
    NSLayoutConstraint.activate([
      stack.leadingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.leadingAnchor, constant: 24),
      stack.trailingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.trailingAnchor, constant: -24),
      stack.centerYAnchor.constraint(equalTo: view.centerYAnchor),
    ])
  }

  @objc private func cancelShare() {
    extensionContext?.completeRequest(returningItems: nil)
  }

  @objc private func importFile() {
    let providers = (extensionContext?.inputItems as? [NSExtensionItem] ?? [])
      .flatMap { $0.attachments ?? [] }
    guard providers.count == 1, let provider = providers.first else {
      status.text = "Share exactly one file."
      return
    }
    let type = provider.registeredTypeIdentifiers.first {
      UTTypeConformsTo($0 as CFString, kUTTypeData) || UTTypeConformsTo($0 as CFString, kUTTypeImage)
    }
    guard let type = type else { status.text = "No readable file attachment."; return }
    save.isEnabled = false
    provider.loadFileRepresentation(forTypeIdentifier: type) { source, error in
      do {
        if let error = error { throw error }
        guard let source = source,
          let group = FileManager.default.containerURL(
            forSecurityApplicationGroupIdentifier: "group.dev.naslo.nasloMobile") else {
          throw NSError(domain: "Files", code: 1,
            userInfo: [NSLocalizedDescriptionKey: "Readable file or App Group unavailable."])
        }
        let inbox = group.appendingPathComponent("incoming", isDirectory: true)
        try FileManager.default.createDirectory(at: inbox, withIntermediateDirectories: true)
        let id = UUID().uuidString
        let staging = inbox.appendingPathComponent(id + ".staging", isDirectory: true)
        try FileManager.default.createDirectory(at: staging, withIntermediateDirectories: true)
        do {
          try FileManager.default.copyItem(at: source, to: staging.appendingPathComponent("payload"))
          let manifest = try JSONSerialization.data(withJSONObject: ["displayName": source.lastPathComponent])
          let path = staging.appendingPathComponent("manifest.json")
          try manifest.write(to: path, options: .atomic)
          guard try Data(contentsOf: path) == manifest else {
            throw NSError(domain: "Files", code: 2,
              userInfo: [NSLocalizedDescriptionKey: "Share handoff could not be observed."])
          }
          let ready = inbox.appendingPathComponent(id + ".ready", isDirectory: true)
          try FileManager.default.moveItem(at: staging, to: ready)
          guard FileManager.default.fileExists(atPath: ready.appendingPathComponent("payload").path) else {
            throw NSError(domain: "Files", code: 2,
              userInfo: [NSLocalizedDescriptionKey: "Share copy unavailable after handoff."])
          }
        } catch {
          try? FileManager.default.removeItem(at: staging)
          throw error
        }
        DispatchQueue.main.async {
          self.status.text = "Saved locally. Open Naslo to authenticate and select a destination."
          self.extensionContext?.completeRequest(returningItems: nil)
        }
      } catch {
        DispatchQueue.main.async {
          self.status.text = error.localizedDescription
          self.save.isEnabled = true
        }
      }
    }
  }
}
