// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:convert';

import 'package:arguswacht/receiver.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  final pin = 'ab' * 32;
  final code = 'xY0-' * 10 + 'a_b';
  final valid = {
    'v': 1,
    'url': 'https://192.168.10.3:9643',
    'pin': pin,
    'code': code,
  };
  Invitation? parse(Map<String, Object?> overrides) =>
      Invitation.parse(jsonEncode({...valid, ...overrides}));

  test(
    'QR accepts canonical private IPv4 endpoints and forwards the claim',
    () {
      for (final host in [
        '10.0.0.1',
        '10.255.255.254',
        '172.16.0.1',
        '172.31.255.254',
        '192.168.10.200',
      ]) {
        final url = 'https://$host:9643';
        final invite = parse({'url': url})!;
        expect(invite.url, url);
        expect(invite.pin, pin);
        expect(invite.claim('Wache'), {
          'url': url,
          'pin': pin,
          'ssid': 'Wache',
          'code': code,
        });
        expect(invite.toString(), isNot(contains(code)));
      }
    },
  );

  test(
    'QR rejects non-private or non-canonical addresses and URL additions',
    () {
      for (final url in [
        'https://127.0.0.1:9643',
        'https://169.254.1.1:9643',
        'https://172.15.255.255:9643',
        'https://172.32.0.1:9643',
        'https://192.169.1.10:9643',
        'https://203.0.113.1:9643',
        'https://[::1]:9643',
        'https://station.local:9643',
        'https://10.1.2.256:9643',
        'https://10.001.2.3:9643',
        'https://10.1.2.${'9' * 60}:9643',
        'http://10.0.0.1:9643',
        'https://10.0.0.1:443',
        'https://10.0.0.1:9643/',
        'https://10.0.0.1:9643?debug=1',
        'https://10.0.0.1:9643#abc',
        'https://user@10.0.0.1:9643',
        'https://10.0.0.1@other.example:9643',
      ]) {
        expect(parse({'url': url}), isNull, reason: url);
      }
    },
  );

  test(
    'QR rejects malformed payloads, unexpected fields and incorrect types',
    () {
      for (final raw in [
        null,
        '',
        'not-json',
        '[1]',
        'null',
        '{}',
        jsonEncode({...valid}..remove('code')),
        jsonEncode(valid) + ' ' * 512,
      ]) {
        expect(Invitation.parse(raw), isNull);
      }
      for (final invalid in <Map<String, Object?>>[
        {'v': 2},
        {'v': 1.0},
        {'v': '1'},
        {'url': null},
        {'pin': 42},
        {'code': false},
        {'token': 'must never be supplied via QR'},
      ]) {
        expect(parse(invalid), isNull);
      }
    },
  );

  test(
    'QR requires a lowercase 32-byte pin and a 43-character base64url code',
    () {
      for (final value in [pin.toUpperCase(), 'a' * 63, 'a' * 65, 'g' * 64]) {
        expect(parse({'pin': value}), isNull);
      }
      for (final value in [
        'x' * 42,
        'x' * 44,
        ...['+', '/', '=', ' ', '\n'].map((char) => 'x' * 42 + char),
      ]) {
        expect(parse({'code': value}), isNull);
      }
    },
  );
}
