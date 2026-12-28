// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import Security
import UserNotifications
import XCTest
@testable import Runner

final class RunnerTests: XCTestCase {
  func testOnlyCanonicalLANAddressesAreAccepted() {
    for host in ["10.0.0.8", "192.168.0.10", "172.16.0.45", "172.31.255.250"] {
      XCTAssertTrue(AlarmHub.validOrigin("https://\(host):9643"))
    }
    for host in ["127.0.0.1", "172.15.0.8", "172.32.0.8", "0.0.0.0", "10.0.0.256",
                 "010.0.0.8", "user@10.0.0.1", "10.0.0.1.example.org", "[::1]", "169.254.1.1"] {
      XCTAssertFalse(AlarmHub.validOrigin("https://\(host):9643"))
    }
    for origin in ["http://10.0.0.1:9643", "https://10.0.0.1", "https://10.0.0.1:9644",
                   "https://10.0.0.1:9643/", "https://10.0.0.1:9643?x"] {
      XCTAssertFalse(AlarmHub.validOrigin(origin))
    }
  }

  func testQRSecretAndResponseDoNotLeakIntoAlarmData() {
    let code = String(repeating: "A", count: 42)
    XCTAssertTrue(AlarmHub.validSecret(code + "_"))
    for value in [code, code + "/", code + "=", code + "\n", code + "__"] {
      XCTAssertFalse(AlarmHub.validSecret(value))
    }
    let item = alarm()
    XCTAssertTrue(item.valid)
    XCTAssertTrue(alarm(time: "2026-12-23T12:23:00.123456789Z", status: "rejected").valid)
    XCTAssertEqual(Set(item.fields.keys), ["id", "title", "host", "service", "time", "status"])
    XCTAssertFalse(alarm(status: "accepted").valid)
    XCTAssertFalse(alarm(time: "invalid").valid)
    XCTAssertFalse(alarm(id: "unexpected").valid)
  }

  func testStatusExpiresAfterTwoPollingIntervals() {
    let now = HubContact.milliseconds
    XCTAssertTrue(HubContact(lastContact: now, reachable: true).connected)
    XCTAssertFalse(HubContact(lastContact: now - 50_000, reachable: true).connected)
    XCTAssertFalse(HubContact(lastContact: now, reachable: false).connected)
  }

  func testLocalNotificationsWaitFiveSecondsAndDoNotRepeat() throws {
    let access = NotificationAccess(allowed: true, critical: true)
    let normal = access.deviceTest(critical: false)
    let critical = access.deviceTest(critical: true)
    XCTAssertNotEqual(normal.identifier, critical.identifier)
    for request in [normal, critical] {
      let delay = try XCTUnwrap(request.trigger as? UNTimeIntervalNotificationTrigger)
      XCTAssertEqual(delay.timeInterval, 5)
      XCTAssertFalse(delay.repeats)
      XCTAssertTrue(request.content.title.hasPrefix("TEST"))
      XCTAssertTrue(request.content.body.contains("Gerätetest"))
      XCTAssertFalse(request.content.body.contains("GroupAlarm"))
      XCTAssertNotNil(request.content.sound)
    }
    XCTAssertEqual(normal.content.interruptionLevel, .active)
    XCTAssertTrue(normal.content.body.contains("Standardton"))
    #if CRITICAL_ALERTS
    XCTAssertEqual(critical.content.interruptionLevel, .critical)
    #endif
  }

  func testCriticalTestFallsBackToStandardSoundWithoutPermission() {
    let access = NotificationAccess(allowed: true, critical: false)
    let requests = [
      access.deviceTest(critical: true),
      access.incoming(id: "sample", kind: .criticalTest)
    ]
    for request in requests {
      XCTAssertEqual(request.content.interruptionLevel, .active)
      XCTAssertTrue(request.content.body.contains("Standardton"))
      XCTAssertTrue(request.content.body.contains("nicht freigegeben"))
    }
  }

  func testLANProbesAreImmediateAndDistinctFromIncidents() {
    let access = NotificationAccess(allowed: true, critical: true)
    for kind in [NoticeKind.test, .criticalTest] {
      let record = alarm(status: kind.rawValue)
      XCTAssertTrue(record.valid)
      XCTAssertEqual(record.fields["status"], kind.rawValue)
      let request = access.incoming(id: record.id, kind: kind)
      XCTAssertNil(request.trigger)
      XCTAssertTrue(request.content.title.hasPrefix("TEST"))
      XCTAssertTrue(request.content.body.contains("WLAN-Test"))
      XCTAssertFalse(request.content.body.contains("GroupAlarm"))
      if kind == .test { XCTAssertEqual(request.content.interruptionLevel, .active) }
      #if CRITICAL_ALERTS
      if kind == .criticalTest { XCTAssertEqual(request.content.interruptionLevel, .critical) }
      #endif
    }
    for kind in [NoticeKind.local, .localNotice] {
      let record = alarm(status: kind.rawValue)
      XCTAssertTrue(record.valid)
      XCTAssertEqual(kind.critical, kind == .local)
      let request = access.incoming(id: record.id, kind: kind)
      XCTAssertNil(request.trigger)
      XCTAssertFalse(request.content.title.hasPrefix("TEST"))
      XCTAssertTrue(request.content.body.contains("Zentrale"))
      XCTAssertFalse(request.content.body.contains("GroupAlarm"))
      XCTAssertNotNil(request.content.sound)
      if kind == .localNotice { XCTAssertEqual(request.content.interruptionLevel, .active) }
      #if CRITICAL_ALERTS
      if kind == .local { XCTAssertEqual(request.content.interruptionLevel, .critical) }
      #endif
    }
    for kind in [NoticeKind.rejected, .unconfirmed] {
      let request = access.incoming(id: "alarm", kind: kind)
      XCTAssertNil(request.trigger)
      XCTAssertFalse(request.content.title.hasPrefix("TEST"))
      XCTAssertTrue(request.content.body.contains("GroupAlarm"))
    }
    XCTAssertFalse(alarm(status: "test_unknown").valid)
  }

  #if targetEnvironment(simulator) && !LOCAL_PUSH
  func testNoNotificationPermissionMeansNoReceiptAcknowledgement() async throws {
    let hub = AlarmHub(url: "https://10.0.0.8:9643", pin: String(repeating: "b", count: 64),
                       ssid: "test", id: UUID().uuidString, token: String(repeating: "A", count: 43),
                       enabled: true)
    let item = alarm()
    defer {
      let key: [CFString: Any] = [
        kSecClass: kSecClassGenericPassword,
        kSecAttrService: "de.smartpsa.arguswacht.lan.messages",
        kSecAttrAccount: hub.id + "." + item.id
      ]
      SecItemDelete(key as CFDictionary)
    }
    let access = NotificationAccess(allowed: false, critical: false)
    for _ in 1...2 {
      let scheduled = try await AlarmStore.schedule(item, for: hub, permission: access)
      XCTAssertFalse(scheduled)
    }
    let recent = try AlarmStore.recent(hub)
    XCTAssertEqual(recent.count, 1)
    XCTAssertEqual(recent.first?.alarm.id, item.id)
    XCTAssertEqual(recent.first?.scheduled, false)
  }
  #endif

  private func alarm(id: String = "0123456789abcdef01234567", time: String = "2026-12-23T12:23:00Z",
                     status: String = "unconfirmed") -> LANAlarm {
    LANAlarm(id: id, title: "Test", host: "station", service: "ssh", time: time, status: status)
  }
}
