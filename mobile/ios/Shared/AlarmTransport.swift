// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import CryptoKit
import Foundation
import Security

enum AlarmError: Error {
  case invalidPairing, unauthorized, transport, storage, alreadyPaired, busy
}

struct AlarmHub: Codable, Equatable {
  let url: String
  let pin: String
  let ssid: String
  let id: String
  let token: String
  var enabled: Bool

  static func validOrigin(_ url: String) -> Bool {
    guard let parts = URLComponents(string: url), let host = parts.host,
          url == "https://\(host):9643" else { return false }
    let bytes = host.split(separator: ".", omittingEmptySubsequences: false).compactMap { UInt8($0) }
    guard bytes.count == 4, bytes.map(String.init).joined(separator: ".") == host else { return false }
    return bytes[0] == 10 || (bytes[0] == 172 && (16...31).contains(bytes[1]))
      || (bytes[0] == 192 && bytes[1] == 168)
  }

  static func validSecret(_ value: String) -> Bool {
    value.utf8.count == 43 && value.range(of: "[^A-Za-z0-9_-]", options: .regularExpression) == nil
  }

  static func validLinkedID(_ value: String) -> Bool {
    value.utf8.count == 26 && value.range(of: "[^A-Z2-7]", options: .regularExpression) == nil
  }

  static func pair(_ args: [String: String]) async throws -> AlarmHub {
    let ssid = args["ssid"] ?? ""
    let expectedID = args["deviceId"]
    if let expectedID, !validLinkedID(expectedID) { throw AlarmError.invalidPairing }
    guard let origin = args["url"], validOrigin(origin), let pin = args["pin"],
          pin.utf8.count == 64, pin.range(of: "[^a-f0-9]", options: .regularExpression) == nil,
          let code = args["code"], validSecret(code), ssid.utf8.count <= 32 else {
      throw AlarmError.invalidPairing
    }
    let client = AlarmTransport(origin: origin, pin: pin)
    defer { client.invalidate() }
    let data = try await client.request("/v1/pair", body: ["code": code])
    struct Pairing: Decodable { let id: String, token: String }
    let response = try JSONDecoder().decode(Pairing.self, from: data)
    guard validSecret(response.token) else { throw AlarmError.invalidPairing }
    if let expectedID {
      guard response.id.utf8.elementsEqual(expectedID.utf8) else { throw AlarmError.invalidPairing }
    } else {
      guard response.id.utf8.count == 22,
            response.id.range(of: "[^A-Za-z0-9_-]", options: .regularExpression) == nil
      else { throw AlarmError.invalidPairing }
    }
    return AlarmHub(url: origin, pin: pin, ssid: ssid, id: response.id,
                    token: response.token, enabled: true)
  }
}

enum NoticeKind: String {
  case local, localNotice = "local_notice", rejected, unconfirmed, test, criticalTest = "test_critical"

  var critical: Bool {
    switch self {
    case .localNotice, .test: return false
    case .local, .rejected, .unconfirmed, .criticalTest: return true
    }
  }
}

struct LANAlarm: Codable {
  let id: String
  let title: String
  let host: String
  let service: String
  let time: String
  let status: String

  var valid: Bool {
    id.utf8.count == 24 && id.range(of: "[^a-f0-9]", options: .regularExpression) == nil
      && NoticeKind(rawValue: status) != nil
      && !title.isEmpty && [host, title, time, service].allSatisfy { $0.utf8.count <= 512 }
      && validTimestamp
  }

  private var validTimestamp: Bool {
    let formatter = ISO8601DateFormatter()
    if time.contains(".") { formatter.formatOptions.insert(.withFractionalSeconds) }
    return formatter.date(from: time) != nil
  }

  var fields: [String: String] {
    ["id": id, "title": title, "host": host, "service": service, "time": time, "status": status]
  }
}

private final class HubTrust: NSObject, URLSessionTaskDelegate {
  let origin: String
  let pin: String

  init(origin: String, pin: String) {
    self.origin = origin
    self.pin = pin
  }

  func urlSession(_ session: URLSession, didReceive challenge: URLAuthenticationChallenge,
                  completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
    let space = challenge.protectionSpace
    guard space.authenticationMethod == NSURLAuthenticationMethodServerTrust,
          "https://\(space.host):\(space.port)" == origin,
          let trust = space.serverTrust,
          let chain = SecTrustCopyCertificateChain(trust) as? [SecCertificate],
          let leaf = chain.first,
          Self.fingerprint(leaf) == pin,
          SecTrustSetNetworkFetchAllowed(trust, false) == errSecSuccess,
          SecTrustSetAnchorCertificates(trust, [leaf] as CFArray) == errSecSuccess,
          SecTrustSetAnchorCertificatesOnly(trust, true) == errSecSuccess,
          SecTrustEvaluateWithError(trust, nil) else {
      completionHandler(.cancelAuthenticationChallenge, nil)
      return
    }
    completionHandler(.useCredential, URLCredential(trust: trust))
  }

  static func fingerprint(_ certificate: SecCertificate) -> String {
    SHA256.hash(data: SecCertificateCopyData(certificate) as Data)
      .map { String(format: "%02x", $0) }.joined()
  }

  func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                  newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
    completionHandler(nil)
  }
}

final class AlarmTransport {
  private let session: URLSession
  private let origin: String

  init(origin: String, pin: String) {
    self.origin = origin
    let config = URLSessionConfiguration.ephemeral
    config.urlCache = nil
    config.urlCredentialStorage = nil
    config.httpCookieStorage = nil
    config.allowsCellularAccess = false
    config.connectionProxyDictionary = [:]
    config.timeoutIntervalForRequest = 35
    config.timeoutIntervalForResource = 40
    session = URLSession(configuration: config, delegate: HubTrust(origin: origin, pin: pin),
                         delegateQueue: nil)
  }

  func invalidate() { session.invalidateAndCancel() }

  func request(_ path: String, token: String? = nil, body: [String: String]? = nil) async throws -> Data {
    guard AlarmHub.validOrigin(origin), let url = URL(string: origin + path) else {
      throw AlarmError.invalidPairing
    }
    var request = URLRequest(url: url)
    if let token {
      request.setValue("Bearer " + token, forHTTPHeaderField: "Authorization")
    }
    if let body {
      request.httpMethod = "POST"
      request.timeoutInterval = 12
      request.setValue("application/json", forHTTPHeaderField: "Content-Type")
      request.httpBody = try JSONEncoder().encode(body)
    }
    let (data, response) = try await session.data(for: request)
    guard let response = response as? HTTPURLResponse, response.url == url else {
      throw AlarmError.transport
    }
    if response.statusCode == 401 { throw AlarmError.unauthorized }
    guard response.statusCode == (path == "/v1/received" ? 204 : 200),
          data.count <= 128 * 1024 else { throw AlarmError.transport }
    return data
  }

  func pending(for hub: AlarmHub) async throws -> [LANAlarm] {
    struct Batch: Decodable { let alarms: [LANAlarm] }
    let data = try await request("/v1/alarms?wait=25", token: hub.token)
    let alarms = try JSONDecoder().decode(Batch.self, from: data).alarms
    guard alarms.count <= 20, alarms.allSatisfy(\.valid) else { throw AlarmError.transport }
    return alarms
  }
}
