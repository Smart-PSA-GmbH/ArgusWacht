// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import AVFoundation
import UIKit

enum QRScanError: Error { case permission, unavailable }

private final class Camera: @unchecked Sendable {
  let session = AVCaptureSession()
  private let queue = DispatchQueue(label: "de.smartpsa.arguswacht.camera")

  func start(delegate: AVCaptureMetadataOutputObjectsDelegate, failure: @escaping () -> Void) {
    queue.async {
      guard let device = AVCaptureDevice.default(.builtInWideAngleCamera, for: .video, position: .back),
            let input = try? AVCaptureDeviceInput(device: device),
            self.session.canAddInput(input) else {
        DispatchQueue.main.async(execute: failure)
        return
      }
      self.session.addInput(input)
      let output = AVCaptureMetadataOutput()
      guard self.session.canAddOutput(output) else {
        DispatchQueue.main.async(execute: failure)
        return
      }
      self.session.addOutput(output)
      guard output.availableMetadataObjectTypes.contains(.qr) else {
        DispatchQueue.main.async(execute: failure)
        return
      }
      output.setMetadataObjectsDelegate(delegate, queue: .main)
      output.metadataObjectTypes = [.qr]
      self.session.startRunning()
      if !self.session.isRunning { DispatchQueue.main.async(execute: failure) }
    }
  }

  func stop() { queue.async { self.session.stopRunning() } }
}

final class QRScanner: UIViewController, AVCaptureMetadataOutputObjectsDelegate {
  private let camera = Camera()
  private lazy var preview = AVCaptureVideoPreviewLayer(session: camera.session)
  private var result: CheckedContinuation<String?, Error>?
  private var started = false

  static func read() async throws -> String? {
    let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
      .first { $0.activationState == .foregroundActive }
    guard await AVCaptureDevice.requestAccess(for: .video) else { throw QRScanError.permission }
    guard let scene, scene.activationState != .background, let root = scene.keyWindow?.rootViewController,
          root.presentedViewController == nil else {
      throw QRScanError.unavailable
    }
    return try await withCheckedThrowingContinuation { continuation in
      let scanner = QRScanner()
      scanner.modalPresentationStyle = .fullScreen
      scanner.result = continuation
      root.present(scanner, animated: true)
    }
  }

  override var preferredStatusBarStyle: UIStatusBarStyle { .lightContent }

  override func viewDidLoad() {
    super.viewDidLoad()
    let navy = UIColor(red: 16 / 255, green: 41 / 255, blue: 67 / 255, alpha: 1)
    view.backgroundColor = navy
    preview.videoGravity = .resizeAspectFill
    view.layer.addSublayer(preview)
    let target = UIView()
    target.layer.borderWidth = 3
    target.layer.borderColor = UIColor(red: 229 / 255, green: 69 / 255, blue: 56 / 255, alpha: 1).cgColor
    target.layer.cornerRadius = 20
    let help = UILabel()
    help.text = "QR-Code der ArgusWacht-Zentrale scannen"
    help.textColor = .white
    help.font = .preferredFont(forTextStyle: .headline)
    help.textAlignment = .center
    help.numberOfLines = 0
    help.backgroundColor = navy.withAlphaComponent(0.9)
    let cancel = UIButton(type: .system)
    cancel.setTitle("Abbrechen", for: .normal)
    cancel.setTitleColor(.white, for: .normal)
    cancel.titleLabel?.font = .preferredFont(forTextStyle: .headline)
    cancel.backgroundColor = navy.withAlphaComponent(0.9)
    cancel.layer.cornerRadius = 12
    cancel.addTarget(self, action: #selector(cancelled), for: .touchUpInside)
    for item in [target, help, cancel] {
      item.translatesAutoresizingMaskIntoConstraints = false
      view.addSubview(item)
    }
    let safe = view.safeAreaLayoutGuide
    let width = target.widthAnchor.constraint(equalTo: safe.widthAnchor, multiplier: 0.75)
    width.priority = .defaultHigh
    NSLayoutConstraint.activate([
      target.centerXAnchor.constraint(equalTo: safe.centerXAnchor),
      target.centerYAnchor.constraint(equalTo: safe.centerYAnchor),
      target.widthAnchor.constraint(equalTo: target.heightAnchor),
      target.heightAnchor.constraint(lessThanOrEqualTo: safe.heightAnchor, multiplier: 0.6),
      width,
      help.topAnchor.constraint(equalTo: safe.topAnchor),
      help.leadingAnchor.constraint(equalTo: safe.leadingAnchor),
      help.trailingAnchor.constraint(equalTo: safe.trailingAnchor),
      help.heightAnchor.constraint(greaterThanOrEqualToConstant: 56),
      cancel.centerXAnchor.constraint(equalTo: safe.centerXAnchor),
      cancel.bottomAnchor.constraint(equalTo: safe.bottomAnchor, constant: -12),
      cancel.widthAnchor.constraint(greaterThanOrEqualToConstant: 160),
      cancel.heightAnchor.constraint(greaterThanOrEqualToConstant: 48)
    ])
  }

  override func viewDidAppear(_ animated: Bool) {
    super.viewDidAppear(animated)
    guard !started else { return }
    started = true
    camera.start(delegate: self) { [weak self] in self?.finish(.failure(QRScanError.unavailable)) }
  }

  override func viewDidLayoutSubviews() {
    super.viewDidLayoutSubviews()
    preview.frame = view.bounds
    if let orientation = view.window?.windowScene?.interfaceOrientation,
       let video = AVCaptureVideoOrientation(rawValue: orientation.rawValue) {
      preview.connection?.videoOrientation = video
    }
  }

  @objc private func cancelled() { finish(.success(nil)) }

  private func finish(_ value: Result<String?, Error>) {
    guard let current = result else { return }
    result = nil
    camera.stop()
    dismiss(animated: true) { current.resume(with: value) }
  }

  func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput objects: [AVMetadataObject],
                      from connection: AVCaptureConnection) {
    for case let code as AVMetadataMachineReadableCodeObject in objects where code.type == .qr {
      if let value = code.stringValue {
        finish(.success(value))
        return
      }
    }
  }
}
