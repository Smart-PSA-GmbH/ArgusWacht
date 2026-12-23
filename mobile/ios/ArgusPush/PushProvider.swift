// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import NetworkExtension

final class PushProvider: NEAppPushProvider, @unchecked Sendable {
  private let queue = DispatchQueue(label: "de.smartpsa.arguswacht.push")
  private var poll: Task<Void, Never>?
  private var current: AlarmHub?
  private var enabled = false

  override func start() {
    queue.async {
      self.enabled = true
      self.connect()
    }
  }

  override func handleTimerEvent() {
    queue.async { self.connect() }
  }

  private func connect() {
    guard enabled, let hub = try? AlarmStore.profile(), hub.enabled,
          providerConfiguration?["device"] as? String == hub.id,
          (try? AlarmStore.contact(hub).revoked) == false else {
      poll?.cancel()
      poll = nil
      current = nil
      return
    }
    guard hub != current else { return }
    poll?.cancel()
    current = hub
    poll = Task {
      await AlarmReceiver.run(hub)
      self.queue.async {
        if self.current == hub {
          self.current = nil
          self.poll = nil
        }
      }
    }
  }

  override func stop(with reason: NEProviderStopReason, completionHandler: @escaping () -> Void) {
    queue.async {
      self.enabled = false
      let previous = self.poll
      self.current = nil
      self.poll = nil
      previous?.cancel()
      Task {
        await previous?.value
        completionHandler()
      }
    }
  }
}
