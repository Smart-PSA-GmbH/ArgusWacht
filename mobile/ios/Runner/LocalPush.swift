// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import NetworkExtension

@MainActor
final class LocalPush {
  #if LOCAL_PUSH
  private let provider = "de.smartpsa.arguswacht.ArgusPush"
  private var manager: NEAppPushManager?

  var active: Bool { manager?.isActive == true && manager?.isEnabled == true }

  func configure(for hub: AlarmHub?) async throws {
    let saved = try await NEAppPushManager.loadAllFromPreferences()
    let existing = saved.first { $0.providerBundleIdentifier == provider }
    guard let hub, hub.enabled, !hub.ssid.isEmpty else {
      manager = nil
      try await existing?.removeFromPreferences()
      return
    }
    let item = existing ?? NEAppPushManager()
    if !item.isEnabled || item.matchSSIDs != [hub.ssid] ||
        item.providerConfiguration["device"] as? String != hub.id {
      item.providerBundleIdentifier = provider
      item.providerConfiguration = ["device": hub.id]
      item.localizedDescription = "ArgusWacht"
      item.matchSSIDs = [hub.ssid]
      item.isEnabled = true
      try await item.saveToPreferences()
      try await item.loadFromPreferences()
    }
    manager = item
  }
  #else
  var active: Bool { false }

  func configure(for hub: AlarmHub?) async throws {}
  #endif
}
