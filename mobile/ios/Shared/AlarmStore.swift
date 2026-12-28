// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import Foundation
import Security
import UserNotifications

struct AlarmReceipt: Codable {
  let alarm: LANAlarm
  let received: Date
  var scheduled: Bool
}

struct HubContact: Codable {
  var lastContact: Int64 = 0
  var reachable = false
  var revoked = false

  var connected: Bool {
    let elapsed = Self.milliseconds - lastContact
    return reachable && (0..<45_000).contains(elapsed)
  }

  static var milliseconds: Int64 { Int64(Date().timeIntervalSince1970 * 1000) }
}

// Credentials and delivery state are shared only by the app and its signed
// local push extension. Entries never synchronize through iCloud Keychain.
enum AlarmStore {
  private static let service = "de.smartpsa.arguswacht.lan"
  private static let devices = service + ".device"
  private static let messages = service + ".messages"
  private static let claims = service + ".claims"

  private static func query(_ service: String, _ key: String? = nil) -> [CFString: Any] {
    var values: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: service]
    if let key { values[kSecAttrAccount] = key }
    #if LOCAL_PUSH
    values[kSecAttrAccessGroup] = Bundle.main.object(forInfoDictionaryKey: "AlarmAccessGroup") as? String
    #endif
    return values
  }

  private static func read<T: Decodable>(_ service: String, _ key: String) throws -> T? {
    var values = query(service, key)
    values[kSecReturnData] = true
    var item: CFTypeRef?
    let result = SecItemCopyMatching(values as CFDictionary, &item)
    if result == errSecItemNotFound { return nil }
    guard result == errSecSuccess, let data = item as? Data else { throw AlarmError.storage }
    return try JSONDecoder().decode(T.self, from: data)
  }

  @discardableResult
  private static func write<T: Encodable>(_ value: T, _ service: String, _ key: String,
                                          insertOnly: Bool = false) throws -> Bool {
    let base = query(service, key)
    var values = base
    let data = try JSONEncoder().encode(value)
    values[kSecAttrAccessible] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
    values[kSecValueData] = data
    let result = SecItemAdd(values as CFDictionary, nil)
    if result == errSecDuplicateItem {
      if insertOnly { return false }
      guard SecItemUpdate(base as CFDictionary, [kSecValueData: data] as CFDictionary) == errSecSuccess
      else { throw AlarmError.storage }
    } else if result != errSecSuccess { throw AlarmError.storage }
    return true
  }

  private static func erase(_ service: String, _ key: String? = nil) throws {
    let result = SecItemDelete(query(service, key) as CFDictionary)
    if result != errSecSuccess && result != errSecItemNotFound { throw AlarmError.storage }
  }

  static func profile() throws -> AlarmHub? { try read(devices, "current") }

  static func register(_ hub: AlarmHub) throws {
    guard try write(hub, devices, "current", insertOnly: true) else { throw AlarmError.alreadyPaired }
  }

  static func store(_ hub: AlarmHub) throws { try write(hub, devices, "current") }

  static func forget() throws {
    try erase(devices)
    try erase(messages)
    try erase(claims)
    let center = UNUserNotificationCenter.current()
    center.removeAllDeliveredNotifications()
    center.removeAllPendingNotificationRequests()
  }

  static func contact(_ hub: AlarmHub) throws -> HubContact {
    try read(devices, "status." + hub.id) ?? HubContact()
  }

  static func mark(_ hub: AlarmHub, connected: Bool, revoked: Bool = false) throws {
    var current = try contact(hub)
    current.reachable = connected
    if connected { current.lastContact = HubContact.milliseconds }
    current.revoked = current.revoked || revoked
    try write(current, devices, "status." + hub.id)
  }

  static func recent(_ hub: AlarmHub, readOnly: Bool = false) throws -> [AlarmReceipt] {
    var values = query(messages)
    values[kSecMatchLimit] = kSecMatchLimitAll
    values[kSecReturnData] = true
    values[kSecReturnAttributes] = true
    var result: CFTypeRef?
    let status = SecItemCopyMatching(values as CFDictionary, &result)
    if status == errSecItemNotFound { return [] }
    guard status == errSecSuccess, let items = result as? [[CFString: Any]] else {
      throw AlarmError.storage
    }
    let entries = try items.compactMap { item -> (String, AlarmReceipt)? in
      guard let data = item[kSecValueData] as? Data, let key = item[kSecAttrAccount] as? String else {
        return nil
      }
      return (key, try JSONDecoder().decode(AlarmReceipt.self, from: data))
    }.sorted { $0.1.received > $1.1.received }
    var kept: [AlarmReceipt] = []
    let now = Date()
    for (key, receipt) in entries where key.hasPrefix(hub.id + ".") {
      if (0..<900).contains(now.timeIntervalSince(receipt.received)), kept.count < 20 {
        kept.append(receipt)
      } else if !readOnly {
        try erase(messages, key)
        try erase(claims, key)
        UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: [key])
      }
    }
    return kept
  }

  // A brief overlap of app and provider must not ring twice. A keychain
  // insertion is atomic across processes. An interrupted claim can expire.
  static func schedule(_ alarm: LANAlarm, for hub: AlarmHub, permission: NotificationAccess) async throws -> Bool {
    let key = hub.id + "." + alarm.id
    var receipt = AlarmReceipt(alarm: alarm, received: Date(), scheduled: false)
    try write(receipt, messages, key, insertOnly: true)
    if let existing: AlarmReceipt = try read(messages, key) { receipt = existing }
    if receipt.scheduled { return true }
    guard permission.allowed else { return false }
    if let previous: Date = try read(claims, key), Date().timeIntervalSince(previous) > 60 {
      try erase(claims, key)
    }
    guard try write(Date(), claims, key, insertOnly: true) else { return false }
    defer { try? erase(claims, key) }
    if let existing: AlarmReceipt = try read(messages, key), existing.scheduled { return true }
    try Task.checkCancellation()
    guard try profile() == hub else { return false }
    guard let kind = NoticeKind(rawValue: alarm.status) else { throw AlarmError.transport }
    let request = permission.incoming(id: key, kind: kind)
    try await UNUserNotificationCenter.current().add(request)
    guard try profile() == hub else {
      UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: [key])
      return false
    }
    receipt.scheduled = true
    try write(receipt, messages, key)
    return true
  }
}
