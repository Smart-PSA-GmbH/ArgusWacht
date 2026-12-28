// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:convert';
import 'dart:io';

import 'package:arguswacht/central_api.dart';
import 'package:arguswacht/receiver.dart';
import 'package:crypto/crypto.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

final code = 's' * 43;
final token = 't' * 43;
const origin = 'https://192.168.9.9:8787';

Map<String, Object> qr({String url = origin, String? pin}) => {
  'v': 2,
  'url': url,
  'pin': pin ?? 'ab' * 32,
  'code': code,
};

class _LoopbackClient extends CentralApi {
  _LoopbackClient(this.port, this.securityContext);
  final int port;
  @override
  final SecurityContext securityContext;
  @override
  Future<Socket> connect(InternetAddress address, int port) {
    expect(address.address, '192.168.9.9');
    expect(port, 8787);
    return Socket.connect(InternetAddress.loopbackIPv4, this.port);
  }
}

class _RealHttp extends HttpOverrides {}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  test('the personal QR cannot be used directly as an alarm ticket', () {
    for (final url in [
      origin,
      'https://10.23.1.9',
      'https://172.31.0.7:443',
      'https://zentrale',
      'https://zentrale.werk.local:8787',
      'https://[fd01::ac]:8787',
    ]) {
      final raw = jsonEncode(qr(url: url));
      expect(PersonalInvitation.parse(raw), isNotNull, reason: url);
      expect(Invitation.parse(raw), isNull);
    }
    for (final url in [
      'http://10.0.0.4',
      'https://10.0.0.004',
      'https://127.0.0.1',
      'https://localhost',
      'https://[::1]',
      'https://172.32.0.1',
      'https://1.2.3.4',
      'https://x@10.0.0.4',
      'https://x:0',
      'https://x:65536',
      'https://abc/#',
      'https://-srv',
      'https://srv..intra',
      'https://srv/path',
      'https://srv?next=1',
      'https://192.168.1.1:8787@a',
    ]) {
      expect(
        PersonalInvitation.parse(jsonEncode(qr(url: url))),
        isNull,
        reason: url,
      );
    }
    for (final data in [
      {'v': 1},
      {'v': 2.0},
      {'pin': 'x' * 64},
      {'code': 'x' * 44},
      {'extra': 0},
    ]) {
      expect(PersonalInvitation.parse(jsonEncode({...qr(), ...data})), isNull);
    }
    expect(
      PersonalInvitation.parse(jsonEncode(qr()).replaceFirst('{', '{"v":1,')),
      isNull,
    );
    expect(PersonalInvitation.parse('x' * 513), isNull);
  });

  final deviceId = 'A' * 26;
  final alarm = {
    'v': 1,
    'url': 'https://192.168.0.1:9643',
    'pin': '3b' * 32,
    'code': 'k' * 43,
  };
  test(
    'alarm tickets require a valid identity and a strict private v1 invitation',
    () {
      final ready = {'status': 'ready', 'device_id': deviceId, 'alarm': alarm};
      expect(AlarmTicket.from(ready).invitation?.url, alarm['url']);
      for (final fields in [
        {'status': 'disabled'},
        {'status': 'bogus'},
        {'device_id': 'old'},
        {'alarm': null},
        {
          'alarm': {...alarm, 'url': 'https://8.8.8.8:9643'},
        },
        {
          'alarm': {...alarm, 'v': 2},
        },
        {
          'alarm': {...alarm, 'token': 'unexpected'},
        },
      ]) {
        expect(
          () => AlarmTicket.from({...ready, ...fields}),
          throwsA(CentralProblem.response),
        );
      }
      for (final status in [
        'disabled',
        'unavailable',
        'forbidden',
        'full',
        'paired',
      ]) {
        expect(
          AlarmTicket.from({'status': status, 'device_id': deviceId})
              .invitation,
          isNull,
        );
      }
    },
  );

  test('trusted and self-signed TLS, no secret before pin, redirects denied, logout and 401', () async {
    const vault = MethodChannel('com.smartpsa.arguswacht/personal');
    String? stored;
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(vault, (call) async {
      switch (call.method) {
        case 'read':
          return stored;
        case 'write':
          stored = call.arguments as String;
        case 'clear':
          stored = null;
        default:
          fail('Unknown method');
      }
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(vault, null));
    final dir = await Directory('build').createTemp('tls-test-');
    addTearDown(() => dir.delete(recursive: true));
    final key = '${dir.path}/key.pem', cert = '${dir.path}/cert.pem';
    final generated = await Process.run('openssl', [
      'req',
      '-x509',
      '-newkey',
      'rsa:2048',
      '-sha256',
      '-nodes',
      '-days',
      '1',
      '-subj',
      '/CN=192.168.9.9',
      '-addext',
      'subjectAltName=IP:192.168.9.9',
      '-keyout',
      key,
      '-out',
      cert,
    ]);
    expect(
      generated.exitCode,
      0,
      reason: 'OpenSSL with req -addext is required',
    );
    final der = await Process.run('openssl', [
      'x509',
      '-in',
      cert,
      '-outform',
      'DER',
    ], stdoutEncoding: null);
    final pin = sha256.convert(der.stdout as List<int>).toString();
    final server = await HttpServer.bindSecure(
      InternetAddress.loopbackIPv4,
      0,
      SecurityContext()
        ..useCertificateChain(cert)
        ..usePrivateKey(key),
    );
    addTearDown(() => server.close(force: true));
    final requests = <String>[];
    var status = 200;
    server.listen((request) async {
      final path = request.uri.path;
      requests.add(path);
      final body = await utf8.decoder.bind(request).join();
      expect(request.headers.value('x-monitor'), '1');
      final auth = request.headers.value('authorization');
      final res = request.response;
      res.statusCode = status;
      if (path == '/api/v1/app/claim') {
        expect(request.method, 'POST');
        expect(auth, isNull);
        expect(jsonDecode(body), {'name': 'Testgerät', 'code': code});
        res.write(
          jsonEncode({
            'user': {'username': 'demo', 'role': 'admin'},
            'device_id': deviceId,
            'token': token,
            'expires_at': DateTime.now()
                .toUtc()
                .add(const Duration(days: 30))
                .toIso8601String(),
          }),
        );
      } else {
        expect(auth, 'Bearer $token');
        if (path == '/api/v1/app/alarm') {
          expect(request.method, 'POST');
          expect(jsonDecode(body), isEmpty);
          res.write(
            jsonEncode({
              'status': 'ready',
              'device_id': deviceId,
              'alarm': alarm,
            }),
          );
        } else if (path == '/api/v1/app/logout') {
          expect(request.method, 'POST');
          expect(jsonDecode(body), isEmpty);
          res.statusCode = 204;
        } else {
          expect(request.method, 'GET');
          if (status == 302) {
            res.headers.set('location', '$origin/api/v1/other');
          }
          res.write(jsonEncode({'ok': true}));
        }
      }
      await res.close();
    }, onError: (_) {});
    final invite = PersonalInvitation.parse(jsonEncode(qr(pin: pin)))!;
    final wrong = PersonalInvitation.parse(jsonEncode(qr()))!;
    final trusted = SecurityContext()..setTrustedCertificates(cert);
    final untrusted = SecurityContext();
    await HttpOverrides.runWithHttpOverrides(() async {
      final api = _LoopbackClient(server.port, trusted);
      await expectLater(
        api.claim(wrong, 'Testgerät'),
        throwsA(CentralProblem.certificate),
      );
      expect(requests, isEmpty);
      final login = await api.claim(invite, 'Testgerät');
      expect(login.username, 'demo');
      expect(stored, isNot(contains(code)));
      final restored = (await api.restore())!;
      expect(restored.deviceId, deviceId);
      final ticket = await api.alarm(restored);
      expect(ticket.invitation?.url, alarm['url']);
      expect(stored, isNot(contains('k' * 43)));
      expect(await api.read(restored, Area.state), {'ok': true});
      status = 302;
      await expectLater(
        api.read(login, Area.incidents),
        throwsA(CentralProblem.unavailable),
      );
      expect(requests, hasLength(4));
      status = 401;
      await expectLater(
        api.read(login, Area.learning),
        throwsA(CentralProblem.revoked),
      );
      status = 200;
      await api.logout(login);
      expect(stored, isNull);
      final other = _LoopbackClient(server.port, untrusted);
      await expectLater(
        other.claim(wrong, 'Testgerät'),
        throwsA(CentralProblem.certificate),
      );
      expect(requests, hasLength(6));
      await other.claim(invite, 'Testgerät');
      expect(requests, hasLength(7));
    }, _RealHttp());
  });
}
