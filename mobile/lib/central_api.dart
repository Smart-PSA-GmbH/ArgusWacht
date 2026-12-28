// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import 'receiver.dart';

typedef Json = Map<String, dynamic>;

enum Area {
  state('Server'),
  incidents('Vorfälle'),
  learning('Lernen'),
  spectrum('Funkspektrum'),
  providers('Anbieter');

  const Area(this.label);
  final String label;
}

enum CentralProblem implements Exception {
  certificate(
    'Das Zertifikat passt nicht zum QR-Code oder ist abgelaufen. Prüfe die Zentrale vor einer neuen Anmeldung.',
  ),
  denied(
    'Dieser Anmeldecode ist ungültig, abgelaufen oder bereits verwendet. Erstelle einen neuen Code in der Zentrale.',
  ),
  revoked(
    'Der persönliche Zugang ist abgelaufen oder wurde entzogen. Melde dich mit einem neuen QR-Code an.',
  ),
  network(
    'Zentrale nicht erreichbar. Prüfe den Zugang zum internen Netz und versuche es erneut.',
  ),
  storage(
    'Der geschützte Gerätespeicher ist nicht verfügbar. Entsperre das Gerät und versuche es erneut.',
  ),
  unavailable(
    'Dieser Bereich ist nicht verfügbar. Prüfe die Berechtigungen und den Stand der Zentrale.',
  ),
  response('Die Antwort der Zentrale konnte nicht gelesen werden.');

  const CentralProblem(this.message);
  final String message;
}

bool _private(InternetAddress address) {
  final b = address.rawAddress;
  if (b.length == 16) return b[0] & 0xfe == 0xfc;
  return b[0] == 10 ||
      b[0] == 172 && b[1] >= 16 && b[1] <= 31 ||
      b[0] == 192 && b[1] == 168;
}

final class Station {
  const Station._(this.origin, this.pin);
  final Uri origin;
  final String pin;

  static Station? _parse(Object? url, Object? pin) {
    if (url is! String ||
        pin is! String ||
        !RegExp(r'^[A-Fa-f0-9]{64}$').hasMatch(pin)) {
      return null;
    }
    final match = RegExp(
      r'^https://([a-zA-Z0-9.-]+|\[[0-9a-fA-F:]+\])(?::([1-9][0-9]{0,4}))?/?$',
    ).firstMatch(url);
    if (match == null || int.parse(match[2] ?? '443') > 65535) return null;
    final uri = Uri.tryParse(url);
    if (uri == null || uri.host.isEmpty || uri.host.length > 253) return null;
    final host = uri.host;
    final ip = InternetAddress.tryParse(host);
    if (ip != null) {
      if (!_private(ip) ||
          ip.type == InternetAddressType.IPv4 &&
              ip.rawAddress.join('.') != match[1]) {
        return null;
      }
    } else {
      final label = RegExp(r'^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$');
      if (host == 'localhost' ||
          host.endsWith('.localhost') ||
          !RegExp(r'[a-z]').hasMatch(host.split('.').last) ||
          !host.split('.').every(label.hasMatch)) {
        return null;
      }
    }
    return Station._(Uri.parse(uri.origin), pin.toLowerCase());
  }
}

final class PersonalInvitation {
  const PersonalInvitation._(this.station, this._code);
  final Station station;
  final String _code;

  static PersonalInvitation? parse(String? raw) {
    if (raw == null || raw.length > 512) return null;
    try {
      final keys = <String>{};
      final data = jsonDecode(
        raw,
        reviver: (key, value) {
          if (key != null && (key is! String || !keys.add(key))) {
            throw const FormatException();
          }
          return value;
        },
      );
      if (data is! Json ||
          data.length != 4 ||
          data['v'] is! int ||
          data['v'] != 2) {
        return null;
      }
      final station = Station._parse(data['url'], data['pin']);
      final code = data['code'];
      if (station == null ||
          code is! String ||
          !RegExp(r'^[a-zA-Z0-9_-]{43}$').hasMatch(code)) {
        return null;
      }
      return PersonalInvitation._(station, code);
    } on FormatException {
      return null;
    }
  }
}

final _deviceFormat = RegExp(r'^[A-Z2-7]{26}$');

enum AlarmStatus { ready, disabled, unavailable, forbidden, full, paired }

/// Returned only to the foreground pairing operation. Never store this ticket.
final class AlarmTicket {
  const AlarmTicket._(this.status, this.deviceId, this.invitation);

  final AlarmStatus status;
  final String deviceId;
  final Invitation? invitation;

  factory AlarmTicket.from(Json data) {
    final id = data['device_id'];
    final status = AlarmStatus.values
        .where((value) => value.name == data['status'])
        .firstOrNull;
    if (id is! String || !_deviceFormat.hasMatch(id) || status == null) {
      throw CentralProblem.response;
    }
    if (status != AlarmStatus.ready) {
      if (data.containsKey('alarm')) throw CentralProblem.response;
      return AlarmTicket._(status, id, null);
    }
    final alarm = data['alarm'];
    if (alarm is! Json) throw CentralProblem.response;
    final invitation = Invitation.parse(jsonEncode(alarm));
    if (invitation == null) throw CentralProblem.response;
    return AlarmTicket._(status, id, invitation);
  }
}

final class PersonalLogin {
  PersonalLogin._(
    this.station,
    this.username,
    this.role,
    this.expires,
    this._token,
    this._deviceId,
  );
  final Station station;
  final String username, role;
  final DateTime expires;
  final String _token;
  String? _deviceId;
  String? get deviceId => _deviceId;
  bool get expired => !expires.isAfter(DateTime.now());

  factory PersonalLogin._decode(Station station, Json data) {
    final token = data['token'], user = data['user'], time = data['expires_at'];
    final expires = time is String ? DateTime.tryParse(time) : null;
    final id = data['device_id'];
    if (id != null && (id is! String || !_deviceFormat.hasMatch(id))) {
      throw CentralProblem.response;
    }
    if (token is! String ||
        !RegExp(r'^[A-Za-z0-9._~-]{32,512}$').hasMatch(token) ||
        user is! Json ||
        user['username'] is! String ||
        (user['username'] as String).trim().isEmpty ||
        !const ['owner', 'admin', 'viewer'].contains(user['role']) ||
        expires == null ||
        !expires.isUtc) {
      throw CentralProblem.response;
    }
    return PersonalLogin._(
      station,
      user['username'],
      user['role'],
      expires,
      token,
      id as String?,
    );
  }

  String _encode() => jsonEncode({
    'url': station.origin.origin,
    'pin': station.pin,
    'user': {'username': username, 'role': role},
    'expires_at': expires.toIso8601String(),
    'token': _token,
    if (_deviceId != null) 'device_id': _deviceId,
  });
}

class CentralApi {
  const CentralApi();
  static const _vault = MethodChannel('com.smartpsa.arguswacht/personal');

  Future<PersonalLogin?> restore() async {
    try {
      final raw = await _vault.invokeMethod<String>('read');
      if (raw == null) return null;
      final data = jsonDecode(raw) as Json;
      final station = Station._parse(data['url'], data['pin']);
      if (station == null) throw CentralProblem.storage;
      return PersonalLogin._decode(station, data);
    } catch (_) {
      throw CentralProblem.storage;
    }
  }

  Future<void> clear() async {
    try {
      await _vault.invokeMethod<void>('clear');
    } catch (_) {
      throw CentralProblem.storage;
    }
  }

  Future<PersonalLogin> claim(
    PersonalInvitation invitation,
    String name,
  ) async {
    final home = invitation.station;
    final data = await _request(
      home,
      'app/claim',
      body: {'code': invitation._code, 'name': name.trim()},
    );
    final login = PersonalLogin._decode(home, data);
    if (login.expired) throw CentralProblem.revoked;
    try {
      await _vault.invokeMethod<void>('write', login._encode());
    } catch (_) {
      try {
        await _revoke(login);
      } catch (_) {}
      throw CentralProblem.storage;
    }
    return login;
  }

  Future<Json> read(PersonalLogin login, Area area) =>
      _request(login.station, area.name, token: login._token);

  Future<AlarmTicket> alarm(PersonalLogin login) async {
    final ticket = AlarmTicket.from(
      await _request(login.station, 'app/alarm', token: login._token, body: {}),
    );
    if (login.deviceId == null) {
      // Older app versions stored the personal login without the device ID.
      // Bind it to this session before the native receiver can claim a ticket.
      try {
        await _vault.invokeMethod<void>('link', {
          'token': login._token,
          'deviceId': ticket.deviceId,
        });
      } catch (_) {
        throw CentralProblem.storage;
      }
      login._deviceId = ticket.deviceId;
    }
    if (ticket.deviceId != login.deviceId ||
        ticket.status == AlarmStatus.ready && login.role == 'viewer') {
      throw CentralProblem.response;
    }
    return ticket;
  }

  Future<void> _revoke(PersonalLogin login) async {
    await _request(login.station, 'app/logout', token: login._token, body: {});
  }

  Future<void> logout(PersonalLogin login) async {
    try {
      await _revoke(login);
    } on CentralProblem catch (e) {
      if (e != CentralProblem.revoked) rethrow;
    }
    await clear();
  }

  // Resolve once and connect only to one of the checked LAN addresses. Passing
  // InternetAddress to Socket.connect prevents a second DNS lookup.
  @protected
  Future<Socket> connect(InternetAddress address, int port) =>
      Socket.connect(address, port, timeout: const Duration(seconds: 5));

  @protected
  SecurityContext get securityContext => SecurityContext.defaultContext;

  Future<ConnectionTask<Socket>> _connect(Station home) async {
    final uri = home.origin;
    final addresses = await InternetAddress.lookup(uri.host)
        .timeout(const Duration(seconds: 4));
    final address = addresses.where(_private).firstOrNull;
    if (address == null) throw CentralProblem.network;
    Socket? active;
    bool cancelled = false;
    bool matches(X509Certificate certificate) {
      final now = DateTime.now();
      return now.isAfter(certificate.startValidity) &&
          now.isBefore(certificate.endValidity) &&
          sha256.convert(certificate.der).toString() == home.pin;
    }

    Future<SecureSocket> open() async {
      final plain = await connect(address, uri.port);
      active = plain;
      try {
        if (cancelled) throw CentralProblem.network;
        final socket = await SecureSocket.secure(
          plain,
          host: uri.host,
          context: securityContext,
          onBadCertificate: matches,
        );
        active = socket;
        // A system-trusted certificate skips onBadCertificate. Check the
        // actual connection again before HttpClient can send even a header.
        final cert = socket.peerCertificate;
        if (cancelled || cert == null || !matches(cert)) {
          throw CentralProblem.certificate;
        }
        return socket;
      } catch (_) {
        active?.destroy();
        rethrow;
      }
    }

    return ConnectionTask.fromSocket(open(), () {
      cancelled = true;
      active?.destroy();
    });
  }

  Future<Json> _request(
    Station home,
    String path, {
    String? token,
    Json? body,
  }) async {
    final target = home.origin.replace(path: '/api/v1/$path');
    final client = HttpClient()
      ..findProxy = (_) {
        return 'DIRECT';
      }
      ..connectionFactory = (uri, proxy, port) {
        if (uri.origin != home.origin.origin || proxy != null || port != null) {
          throw CentralProblem.network;
        }
        return _connect(home);
      };
    Future<Json> send() async {
      final request = await client.openUrl(
        body == null ? 'GET' : 'POST',
        target,
      );
      request.followRedirects = false;
      request.persistentConnection = false;
      request.headers.set('X-Monitor', '1');
      request.headers.set(HttpHeaders.acceptHeader, 'application/json');
      if (token != null) {
        request.headers.set(HttpHeaders.authorizationHeader, 'Bearer $token');
      }
      if (body != null) {
        request.headers.contentType = ContentType.json;
        request.add(utf8.encode(jsonEncode(body)));
      }
      final response = await request.close();
      final status = response.statusCode;
      if (token != null && status == 401) throw CentralProblem.revoked;
      if (token == null && status >= 400 && status < 500) {
        throw CentralProblem.denied;
      }
      if (path == 'app/logout' && (status == 200 || status == 204)) return {};
      if (status != 200 && !(path == 'app/claim' && status == 201)) {
        throw CentralProblem.unavailable;
      }
      final bytes = BytesBuilder(copy: false);
      await for (final part in response) {
        if (bytes.length + part.length > 4 * 1024 * 1024) {
          throw CentralProblem.response;
        }
        bytes.add(part);
      }
      final result = jsonDecode(utf8.decode(bytes.takeBytes()));
      if (result is! Json) throw CentralProblem.response;
      return result;
    }

    try {
      return await send().timeout(const Duration(seconds: 16));
    } on CentralProblem {
      rethrow;
    } on TlsException {
      throw CentralProblem.certificate;
    } on FormatException {
      throw CentralProblem.response;
    } catch (_) {
      throw CentralProblem.network;
    } finally {
      client.close(force: true);
    }
  }
}
