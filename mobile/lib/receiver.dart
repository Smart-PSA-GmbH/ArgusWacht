// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:convert';

import 'package:flutter/services.dart';

/// The alarm ticket comes from the authenticated API or an older standalone
/// QR. Only the native receiver holds the resulting alarm credential.
final class Invitation {
  const Invitation._(this.url, this.pin, this._code);
  final String url;
  final String pin;
  final String _code;

  static Invitation? parse(String? raw) {
    if (raw == null || raw.length > 512) return null;
    try {
      final data = jsonDecode(raw);
      if (data is! Map<String, dynamic> ||
          data.length != 4 ||
          data['v'] != 1 ||
          data['v'] is! int) {
        return null;
      }
      final url = data['url'], pin = data['pin'], code = data['code'];
      if (url is! String ||
          pin is! String ||
          code is! String ||
          !RegExp(r'^[a-f0-9]{64}$').hasMatch(pin) ||
          !RegExp(r'^[A-Za-z0-9_-]{43}$').hasMatch(code)) {
        return null;
      }
      final match = RegExp(
        r'^https://([0-9]+\.[0-9]+\.[0-9]+\.[0-9]+):9643$',
      ).firstMatch(url);
      if (match == null) return null;
      final parts = match.group(1)!.split('.').map(int.parse).toList();
      if (parts.any((p) => p > 255) ||
          match.group(1) != parts.join('.') ||
          !(parts[0] == 10 ||
              parts[0] == 172 && parts[1] >= 16 && parts[1] <= 31 ||
              parts[0] == 192 && parts[1] == 168)) {
        return null;
      }
      return Invitation._(url, pin, code);
    } on FormatException {
      return null;
    }
  }

  Map<String, String> claim(String ssid) => {
    'url': url,
    'pin': pin,
    'code': _code,
    'ssid': ssid,
  };
}

enum LocalAlarmKind {
  local,
  localNotice,
  rejected,
  unconfirmed,
  test,
  criticalTest;

  static LocalAlarmKind parse(Object? status) => switch (status) {
    'local' => LocalAlarmKind.local,
    'local_notice' => LocalAlarmKind.localNotice,
    'rejected' => LocalAlarmKind.rejected,
    'unconfirmed' => LocalAlarmKind.unconfirmed,
    'test' => LocalAlarmKind.test,
    'test_critical' => LocalAlarmKind.criticalTest,
    _ => throw const FormatException('Unbekannter Alarmstatus'),
  };
}

class LocalAlarm {
  LocalAlarm(Map data)
    : id = data['id'] as String,
      title = data['title'] as String,
      host = data['host'] as String,
      service = data['service'] as String,
      time = DateTime.parse(data['time'] as String).toLocal(),
      kind = LocalAlarmKind.parse(data['status']);
  final String id, title, host, service;
  final DateTime time;
  final LocalAlarmKind kind;
}

class ReceiverStatus {
  ReceiverStatus(Map data)
    : paired = data['paired'] == true,
      enabled = data['enabled'] == true,
      connected = data['connected'] == true,
      notifications = data['notifications'] == true,
      normalNotifications =
          (data['normalNotifications'] ?? data['notifications']) == true,
      criticalNotifications =
          (data['criticalNotifications'] ?? data['notifications']) == true,
      background = data['background'] == true,
      critical = data['critical'] == true,
      deviceId = data['deviceId'] as String? ?? '',
      url = data['url'] as String? ?? '',
      ssid = data['ssid'] as String? ?? '',
      lastContact = data['lastContact'] as int? ?? 0,
      alarms = (data['alarms'] as List? ?? [])
          .whereType<Map>()
          .map(LocalAlarm.new)
          .toList();
  final bool paired, enabled, connected, notifications, background, critical;
  final bool normalNotifications, criticalNotifications;
  final String deviceId, url, ssid;
  final int lastContact;
  final List<LocalAlarm> alarms;

  // Older independent receivers have a 22-character ID or no ID at all.
  bool linkedElsewhere(String? personalId) =>
      paired && deviceId.length == 26 && deviceId != personalId;
}

class Receiver {
  const Receiver();
  static const channel = MethodChannel('com.smartpsa.arguswacht/lan');

  Future<String?> scan() => channel.invokeMethod<String>('scan');

  Future<ReceiverStatus> call(
    String method, [
    Map<String, Object>? args,
  ]) async {
    final values = await channel.invokeMapMethod<String, dynamic>(method, args);
    if (values == null) throw const FormatException();
    return ReceiverStatus(values);
  }
}
