// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import Flutter
import UserNotifications

@MainActor
final class AlarmController {
  private let push = LocalPush()
  private var foreground = true
  private var busy = false
  private var poll: Task<Void, Never>?
  private var polling: AlarmHub?
  private var channel: FlutterMethodChannel?

  func register(on messenger: FlutterBinaryMessenger) {
    let channel = FlutterMethodChannel(name: "com.smartpsa.arguswacht/lan", binaryMessenger: messenger)
    self.channel = channel
    channel.setMethodCallHandler { [weak self] call, reply in
      Task { @MainActor in await self?.handle(call, reply) }
    }
    NotificationCenter.default.addObserver(self, selector: #selector(resume),
                                           name: UIApplication.willEnterForegroundNotification, object: nil)
    NotificationCenter.default.addObserver(self, selector: #selector(suspend),
                                           name: UIApplication.didEnterBackgroundNotification, object: nil)
    resume()
  }

  @objc private func resume() {
    foreground = true
    Task {
      guard !busy, let hub = try? AlarmStore.profile() else { return }
      try? await push.configure(for: hub)
      synchronize(try? AlarmStore.profile())
    }
  }

  @objc private func suspend() {
    foreground = false
    synchronize(nil)
  }

  private func synchronize(_ hub: AlarmHub?) {
    guard let hub, hub.enabled, foreground, !push.active else {
      poll?.cancel()
      poll = nil
      polling = nil
      return
    }
    guard polling != hub else { return }
    poll?.cancel()
    polling = hub
    poll = Task {
      await AlarmReceiver.run(hub)
      if !Task.isCancelled {
        polling = nil
        poll = nil
      }
    }
  }

  private func requestPermission(critical: Bool) async {
    let access = await NotificationAccess.current()
    var options: UNAuthorizationOptions = [.alert, .sound]
    #if CRITICAL_ALERTS
    if critical { options.insert(.criticalAlert) }
    if access.allowed && (!critical || access.critical) { return }
    #else
    if access.allowed { return }
    #endif
    _ = try? await UNUserNotificationCenter.current().requestAuthorization(options: options)
  }

  private func enable(_ hub: AlarmHub) async {
    await requestPermission(critical: true)
    try? await push.configure(for: hub)
    synchronize(hub)
  }

  private func handle(_ call: FlutterMethodCall, _ reply: @escaping FlutterResult) async {
    do {
      if call.method != "status" {
        guard !busy else { throw AlarmError.busy }
        busy = true
        defer { busy = false }
        switch call.method {
        case "scan":
          reply(try await QRScanner.read())
          return
        case "test":
          guard let args = call.arguments as? [String: Bool], let critical = args["critical"] else {
            reply(FlutterError(code: "test", message: "Art des Tests fehlt.", details: nil))
            return
          }
          await requestPermission(critical: critical)
          let access = await NotificationAccess.current()
          guard access.allowed else {
            reply(FlutterError(code: "permission", message: "Mitteilungen für ArgusWacht in den iOS-Einstellungen erlauben.", details: nil))
            return
          }
          do {
            try await UNUserNotificationCenter.current().add(access.deviceTest(critical: critical))
          } catch {
            reply(FlutterError(code: "test", message: "iOS konnte den Test nicht einplanen.", details: nil))
            return
          }
        case "pair":
          guard try AlarmStore.profile() == nil else { throw AlarmError.alreadyPaired }
          guard let args = call.arguments as? [String: String] else { throw AlarmError.invalidPairing }
          let hub = try await AlarmHub.pair(args)
          try AlarmStore.register(hub)
          try AlarmStore.mark(hub, connected: true)
          await enable(hub)
        case "start", "stop":
          guard var hub = try AlarmStore.profile() else { throw AlarmError.unauthorized }
          hub.enabled = call.method == "start"
          try AlarmStore.store(hub)
          if hub.enabled {
            await enable(hub)
          } else {
            synchronize(nil)
            try AlarmStore.mark(hub, connected: false)
            try? await push.configure(for: nil)
          }
        case "forget", "forgetLinked":
          // The main actor owns profile mutations. Never suspend between comparison and removal.
          if call.method == "forgetLinked" {
            guard let args = call.arguments as? [String: String], let id = args["deviceId"],
                  AlarmHub.validLinkedID(id), let current = try AlarmStore.profile(),
                  current.id.utf8.elementsEqual(id.utf8) else {
              reply(try await status(readOnly: true))
              return
            }
          }
          synchronize(nil)
          try AlarmStore.forget()
          try? await push.configure(for: nil)
        default:
          reply(FlutterMethodNotImplemented)
          return
        }
      }
      reply(try await status())
    } catch {
      let message: String
      switch error {
      case QRScanError.permission:
        message = "Kamerazugriff in den iOS-Einstellungen für ArgusWacht erlauben."
      case QRScanError.unavailable:
        message = "Die Kamera ist gerade nicht verfügbar."
      case AlarmError.invalidPairing:
        message = "Kopplungsdaten oder WLAN-Name ungültig."
      case AlarmError.unauthorized:
        message = "Die Zentrale hat die Kopplung für dieses Gerät abgelehnt."
      case AlarmError.alreadyPaired:
        message = "Vor einer neuen Kopplung bitte die bisherige Zentrale entfernen."
      case AlarmError.storage:
        message = "Der geschützte Speicher ist nicht verfügbar."
      case AlarmError.busy:
        message = "Bitte den laufenden Vorgang abwarten."
      default:
        message = "Verbindung fehlgeschlagen. Bitte WLAN und lokalen Netzwerkzugriff prüfen."
      }
      reply(FlutterError(code: "lan", message: message, details: nil))
    }
  }

  private func status(readOnly: Bool = false) async throws -> [String: Any] {
    let access = await NotificationAccess.current()
    var hub = try AlarmStore.profile()
    let contact = try hub.map(AlarmStore.contact) ?? HubContact()
    if !readOnly && contact.revoked {
      try AlarmStore.forget()
      hub = nil
      try? await push.configure(for: nil)
    }
    if !readOnly { synchronize(hub) }
    let enabled = hub?.enabled ?? false
    let events = try hub.map { try AlarmStore.recent($0, readOnly: readOnly) } ?? []
    var result: [String: Any] = [
      "paired": hub != nil,
      "enabled": enabled,
      "connected": enabled && contact.connected,
      "notifications": access.allowed,
      "background": enabled && push.active,
      "critical": access.critical,
      "url": hub?.url ?? "",
      "ssid": hub?.ssid ?? "",
      "lastContact": hub == nil ? 0 : contact.lastContact,
      "alarms": events.map { $0.alarm.fields }
    ]
    if let id = hub?.id, !id.isEmpty { result["deviceId"] = id }
    return result
  }
}
