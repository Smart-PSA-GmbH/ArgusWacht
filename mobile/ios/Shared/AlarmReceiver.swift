// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import Foundation
import UserNotifications

struct NotificationAccess {
  let allowed: Bool
  let critical: Bool

  static func current() async -> NotificationAccess {
    let settings = await UNUserNotificationCenter.current().notificationSettings()
    let allowed = settings.authorizationStatus == .authorized && settings.alertSetting == .enabled
    #if CRITICAL_ALERTS
    let critical = allowed && settings.criticalAlertSetting == .enabled
    #else
    let critical = false
    #endif
    return NotificationAccess(allowed: allowed, critical: critical)
  }

  func deviceTest(critical: Bool) -> UNNotificationRequest {
    let trigger = UNTimeIntervalNotificationTrigger(timeInterval: 5, repeats: false)
    return request(id: "device-test." + UUID().uuidString,
                   kind: critical ? .criticalTest : .test, trigger: trigger)
  }

  func incoming(id: String, kind: NoticeKind) -> UNNotificationRequest {
    request(id: id, kind: kind, trigger: nil)
  }

  private func request(id: String, kind: NoticeKind,
                       trigger: UNNotificationTrigger?) -> UNNotificationRequest {
    let content = UNMutableNotificationContent()
    #if CRITICAL_ALERTS
    let useCritical = allowed && critical && kind.critical
    #else
    let useCritical = false
    #endif
    switch kind {
    case .test, .criticalTest:
      let source = trigger == nil ? "WLAN-Test der Zentrale" : "Gerätetest"
      content.title = kind == .test ? "TEST · Normale Mitteilung" : "TEST · Kritischer Alarm"
      if kind == .criticalTest && !useCritical {
        content.body = source + " mit Standardton. Kritische Hinweise sind nicht freigegeben."
      } else {
        content.body = source + (useCritical ? " mit kritischem Ton." : " mit Standardton.")
      }
    case .local:
      content.title = "Kritischer IT-Alarm"
      content.body = "Alarm der Zentrale. Details in ArgusWacht."
    case .localNotice:
      content.title = "IT-Hinweis"
      content.body = "Mitteilung der Zentrale. Details in ArgusWacht."
    case .unconfirmed, .rejected:
      content.title = "Kritischer IT-Alarm"
      content.body = kind == .unconfirmed
        ? "Die Annahme durch GroupAlarm ist unklar. Details in ArgusWacht."
        : "GroupAlarm hat den Alarm abgelehnt. Details in ArgusWacht."
    }
    content.sound = .default
    #if CRITICAL_ALERTS
    if useCritical {
      content.sound = .defaultCritical
      content.interruptionLevel = .critical
    }
    #endif
    return UNNotificationRequest(identifier: id, content: content, trigger: trigger)
  }
}

enum AlarmReceiver {
  static func run(_ hub: AlarmHub) async {
    guard hub.enabled else { return }
    let client = AlarmTransport(origin: hub.url, pin: hub.pin)
    defer { client.invalidate() }
    var retry: UInt64 = 1
    while !Task.isCancelled {
      do {
        guard try AlarmStore.profile() == hub, try !AlarmStore.contact(hub).revoked else { return }
        _ = try AlarmStore.recent(hub)
        let alarms = try await client.pending(for: hub)
        try Task.checkCancellation()
        guard try AlarmStore.profile() == hub else { return }
        try AlarmStore.mark(hub, connected: true)
        let permission = await NotificationAccess.current()
        var pending = false
        for alarm in alarms {
          try Task.checkCancellation()
          guard try AlarmStore.profile() == hub else { return }
          guard try await AlarmStore.schedule(alarm, for: hub, permission: permission) else {
            pending = true
            continue
          }
          _ = try await client.request("/v1/received", token: hub.token, body: ["id": alarm.id])
        }
        retry = 1
        if pending { try await Task.sleep(nanoseconds: 10_000_000_000) }
      } catch AlarmError.unauthorized {
        if (try? AlarmStore.profile()) == hub {
          try? AlarmStore.mark(hub, connected: false, revoked: true)
        }
        return
      } catch {
        if Task.isCancelled { return }
        if (try? AlarmStore.profile()) == hub { try? AlarmStore.mark(hub, connected: false) }
        try? await Task.sleep(nanoseconds: retry * 1_000_000_000)
        retry = min(20, retry * 2)
      }
    }
  }
}
