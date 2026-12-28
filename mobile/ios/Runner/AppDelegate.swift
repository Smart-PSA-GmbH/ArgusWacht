// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import Flutter
import Security
import UIKit
import UserNotifications

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate {
  private let alarms = AlarmController()

  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    UNUserNotificationCenter.current().delegate = self
    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)
    let messenger = engineBridge.applicationRegistrar.messenger()
    alarms.register(on: messenger)
    let channel = FlutterMethodChannel(name: "com.smartpsa.arguswacht/personal", binaryMessenger: messenger)
    channel.setMethodCallHandler { call, result in
      do {
        result(try PersonalVault.access(call))
      } catch {
        result(FlutterError(code: "storage", message: "Persönlicher Zugang nicht verfügbar.", details: nil))
      }
    }
  }

  override func userNotificationCenter(
    _ center: UNUserNotificationCenter,
    willPresent notification: UNNotification,
    withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
  ) {
    completionHandler([.banner, .list, .sound])
  }
}

// This login belongs only to the main app. Do not share it with the local push extension.
private enum PersonalVault {
  static func access(_ call: FlutterMethodCall) throws -> String? {
    var item: [CFString: Any] = [
      kSecClass: kSecClassGenericPassword,
      kSecAttrService: "de.smartpsa.arguswacht.personal",
      kSecAttrAccount: "current",
      kSecAttrSynchronizable: false
    ]
    switch call.method {
    case "read", "link":
      var query = item
      query[kSecReturnData] = true
      var raw: CFTypeRef?
      let status = SecItemCopyMatching(query as CFDictionary, &raw)
      if status == errSecItemNotFound && call.method == "read" { return nil }
      guard status == errSecSuccess, let bytes = raw as? Data else { throw AlarmError.storage }
      if call.method == "read" {
        guard let value = String(data: bytes, encoding: .utf8) else { throw AlarmError.storage }
        return value
      }
      guard let args = call.arguments as? [String: String],
            let token = args["token"], !token.isEmpty, let id = args["deviceId"],
            AlarmHub.validLinkedID(id),
            var snapshot = try JSONSerialization.jsonObject(with: bytes) as? [String: Any],
            let currentToken = snapshot["token"] as? String,
            currentToken.utf8.elementsEqual(token.utf8) else { throw AlarmError.storage }
      if let existing = snapshot["device_id"] {
        guard let value = existing as? String, value.utf8.elementsEqual(id.utf8) else {
          throw AlarmError.storage
        }
        return nil
      }
      snapshot["device_id"] = id
      let updated = try JSONSerialization.data(withJSONObject: snapshot)
      guard updated.count <= 8192,
            SecItemUpdate(item as CFDictionary, [kSecValueData: updated] as CFDictionary) == errSecSuccess
      else { throw AlarmError.storage }
    case "write":
      guard let value = call.arguments as? String,
            (1...8192).contains(value.utf8.count) else { throw AlarmError.storage }
      item[kSecAttrAccessible] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
      item[kSecValueData] = Data(value.utf8)
      guard SecItemAdd(item as CFDictionary, nil) == errSecSuccess else { throw AlarmError.storage }
    case "clear":
      let status = SecItemDelete(item as CFDictionary)
      if status != errSecSuccess && status != errSecItemNotFound { throw AlarmError.storage }
    default:
      throw AlarmError.storage
    }
    return nil
  }
}
