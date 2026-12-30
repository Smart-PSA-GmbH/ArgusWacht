// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:convert';

import 'package:arguswacht/central_api.dart';
import 'package:arguswacht/central_page.dart';
import 'package:arguswacht/central_report.dart';
import 'package:arguswacht/main.dart';
import 'package:arguswacht/receiver.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

final qr = {
  'v': 2,
  'url': 'https://werk.local:8787',
  'pin': '42' * 32,
  'code': 'x' * 43,
};
final deviceId = 'M' * 26;
final alarmCode = 'q' * 43;
final credential = jsonEncode({
  'device_id': deviceId,
  'url': qr['url'],
  'pin': qr['pin'],
  'token': 'z' * 43,
  'user': {'username': 'schicht', 'role': 'viewer'},
  'expires_at': DateTime.now()
      .toUtc()
      .add(const Duration(days: 30))
      .toIso8601String(),
});

class _Receiver extends Receiver {
  final calls = <String>[];
  String? pairedId;
  Map<String, Object>? pairArguments;
  bool deny = false;
  @override
  Future<String?> scan() async => jsonEncode(qr);
  @override
  Future<ReceiverStatus> call(
    String method, [
    Map<String, Object>? args,
  ]) async {
    calls.add(method);
    if (method == 'pair') {
      expect(pairedId, isNull);
      pairArguments = args;
      if (deny) throw PlatformException(code: 'notifications');
      pairedId = args!['deviceId'] as String;
    } else if (method == 'forgetLinked' && args?['deviceId'] == pairedId) {
      pairedId = null;
    }
    return ReceiverStatus({
      'paired': pairedId != null,
      'deviceId': pairedId,
      'enabled': true,
      'notifications': true,
    });
  }
}

class _Api extends CentralApi {
  String? saved;
  bool revoked = false;
  bool unreachable = false;
  int claims = 0;
  int logouts = 0;
  int alarmRequests = 0;
  String alarmStatus = 'forbidden';
  bool admin = false;
  @override
  Future<AlarmTicket> alarm(PersonalLogin login) async {
    alarmRequests++;
    if (revoked) throw CentralProblem.revoked;
    if (unreachable) throw CentralProblem.network;
    return AlarmTicket.from({
      'device_id': deviceId,
      'status': alarmStatus,
      if (alarmStatus == 'ready')
        'alarm': {
          'v': 1,
          'url': 'https://192.168.3.10:9643',
          'pin': '3a' * 32,
          'code': alarmCode,
        },
    });
  }

  final reads = <Area>[];
  @override
  Future<PersonalLogin> claim(
    PersonalInvitation invitation,
    String name,
  ) async {
    claims++;
    saved = admin ? credential.replaceFirst('viewer', 'admin') : credential;
    return (await restore())!;
  }

  @override
  Future<void> logout(PersonalLogin login) async {
    logouts++;
    if (unreachable) throw CentralProblem.network;
    await clear();
  }

  @override
  Future<Json> read(PersonalLogin login, Area area) async {
    reads.add(area);
    if (revoked) throw CentralProblem.revoked;
    if (unreachable) throw CentralProblem.network;
    return switch (area) {
      Area.state => {
        'config': {'delivery_mode': 'fallback'},
        'hosts': [
          {
            'name': 'werk-1',
            'services': ['SSH'],
          },
        ],
        'outages': null,
        'inventory': {
          'hosts': {
            'werk-1': {'status': 'online'},
          },
        },
      },
      Area.incidents => {
        'available': true,
        'items': [
          {
            'host': 'werk-1',
            'reason': 'Mehrere Fehlversuche',
            'ip_country': 'NL',
            'ip_asn': 64500,
            'ip_network': 'Beispielnetz',
            'analysis': {'score': 95},
            'risk': 'critical',
          },
        ],
      },
      Area.learning => {
        'hosts': [
          {'name': 'werk-1', 'days': 17, 'pending': 4, 'approved': 1},
        ],
        'model': 'Standortmodell',
      },
      Area.spectrum => {
        'bands': [
          {
            'name': 'TETRA',
            'reading': {'kind': 'loss', 'status': 'warning', 'seconds': 72},
            'enabled': true,
          },
        ],
      },
      Area.providers => {
        'providers': [
          {'name': 'Anbieter A', 'enabled': true, 'status': 'operational'},
        ],
      },
    };
  }
}

Future<void> _press(WidgetTester tester, String text) async {
  final button = find.text(text);
  if (button.evaluate().isEmpty) {
    await tester.scrollUntilVisible(
      button,
      170,
      scrollable: find.byType(Scrollable).first,
    );
  }
  await tester.ensureVisible(button);
  await tester.pumpAndSettle();
  await tester.tap(button);
  await tester.pumpAndSettle();
}

void main() {
  test(
    'incident report separates app provisioning from GroupAlarm receipts',
    () {
      for (final entry in const {
        'queued': 'Für die App bereitgestellt',
        'failed': 'Bereitstellung fehlgeschlagen',
        'no_devices': 'Kein Gerät verfügbar',
      }.entries) {
        final report = CentralReport.from(Area.incidents, {
          'available': true,
          'items': [
            {
              'reason': 'Ereignis',
              'messenger': 'accepted',
              'alarm': 'preview',
              'local_alarm': entry.key,
            },
          ],
        });
        final text = report.items.single.detail;
        expect(text, contains('GroupAlarm · Messenger · Angenommen'));
        expect(text, contains('GroupAlarm · Alarm · Vorschau'));
        expect(text, contains('Lokale Benachrichtigung · ${entry.value}'));
      }
    },
  );

  late _Api api;
  late _Receiver receiver;
  const vault = MethodChannel('com.smartpsa.arguswacht/personal');
  setUp(() {
    api = _Api();
    receiver = _Receiver();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(vault, (call) async {
          if (call.method == 'read') return api.saved;
          if (call.method == 'clear') {
            api.saved = null;
            return null;
          }
          fail('Unexpected vault command');
        });
  });
  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(vault, null);
  });
  testWidgets(
    'cancelling the single QR sign-in leaves the alarm receiver untouched',
    (tester) async {
      await tester.pumpWidget(ArgusWacht(receiver: receiver));
      await tester.pumpAndSettle();
      await _press(tester, 'QR-Code scannen');
      expect(find.text('Persönlich anmelden'), findsOneWidget);
      expect(find.textContaining('x' * 43), findsNothing);
      await _press(tester, 'Abbrechen');
      expect(api.saved, isNull);
      expect(receiver.calls, everyElement('status'));
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );
  Future<void> startLogin(WidgetTester tester) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(420, 1450);
    addTearDown(tester.view.resetDevicePixelRatio);
    addTearDown(tester.view.resetPhysicalSize);
    api.admin = true;
    api.alarmStatus = 'ready';
    await tester.pumpWidget(
      MaterialApp(
        home: CentralPage(
          receiver,
          api: api,
          invitation: PersonalInvitation.parse(jsonEncode(qr)),
        ),
      ),
    );
    await tester.pumpAndSettle();
  }

  testWidgets(
    'one confirmation provisions a linked receiver and logout removes it',
    (tester) async {
      await startLogin(tester);
      await _press(tester, 'Anmelden');
      expect(api.claims, 1);
      expect(api.alarmRequests, 1);
      expect(receiver.pairArguments, {
        'url': 'https://192.168.3.10:9643',
        'pin': '3a' * 32,
        'code': alarmCode,
        'ssid': '',
        'deviceId': deviceId,
      });
      expect(find.textContaining(alarmCode), findsNothing);
      expect(api.saved, isNot(contains(alarmCode)));
      expect(find.textContaining('Alarmempfang gekoppelt'), findsOneWidget);
      await _press(tester, 'Mehr');
      await _press(tester, 'Abmelden');
      expect(receiver.pairedId, isNull);
      expect(receiver.calls, contains('forgetLinked'));
    },
  );

  testWidgets('standalone pairing is neither replaced nor removed on logout', (
    tester,
  ) async {
    receiver.pairedId = 'older-receiver';
    await startLogin(tester);
    await _press(tester, 'Anmelden');
    expect(api.alarmRequests, 0);
    expect(receiver.pairArguments, isNull);
    expect(find.textContaining('eigenständige Alarmkopplung'), findsOneWidget);
    await _press(tester, 'Mehr');
    await _press(tester, 'Abmelden');
    expect(receiver.pairedId, 'older-receiver');
    expect(receiver.calls, isNot(contains('forget')));
  });

  testWidgets(
    'disabled service and denied notifications allow retry without scanning',
    (tester) async {
      await startLogin(tester);
      api.alarmStatus = 'disabled';
      await _press(tester, 'Anmelden');
      expect(find.textContaining('ausgeschaltet'), findsOneWidget);
      expect(find.text('werk-1'), findsOneWidget);
      api.alarmStatus = 'ready';
      receiver.deny = true;
      await _press(tester, 'Alarmempfang einrichten');
      expect(find.textContaining('Mitteilungsrechte'), findsOneWidget);
      receiver.deny = false;
      await _press(tester, 'Alarmempfang einrichten');
      expect(receiver.pairedId, deviceId);
      expect(api.claims, 1);
      expect(api.alarmRequests, 3);
      api.revoked = true;
      await tester.tap(find.byTooltip('Aktualisieren'));
      await tester.pumpAndSettle();
      expect(receiver.pairedId, isNull);
      expect(api.saved, isNull);
    },
  );

  testWidgets('explicit claim, all five views, update and logout', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(320, 600);
    addTearDown(tester.view.resetDevicePixelRatio);
    addTearDown(tester.view.resetPhysicalSize);
    await tester.pumpWidget(
      MaterialApp(
        home: CentralPage(
          receiver,
          api: api,
          invitation: PersonalInvitation.parse(jsonEncode(qr)),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(api.claims, 0);
    expect(find.text('https://werk.local:8787'), findsOneWidget);
    await _press(tester, 'Anmelden');
    expect(api.claims, 1);
    expect(find.text('Übersicht'), findsOneWidget);
    expect(find.text('Abmelden'), findsNothing);
    tester.view.physicalSize = const Size(320, 1300);
    await tester.pumpAndSettle();
    expect(find.text('werk-1'), findsOneWidget);
    expect(find.textContaining('z' * 43), findsNothing);
    await _press(tester, 'Vorfälle');
    expect(find.text('Mehrere Fehlversuche'), findsOneWidget);
    expect(find.textContaining('95 von 100 Risikopunkten'), findsNothing);
    await _press(tester, 'Mehrere Fehlversuche');
    expect(find.textContaining('95 von 100 Risikopunkten'), findsOneWidget);
    expect(find.textContaining('IP-Land · NL · Ausland'), findsOneWidget);
    expect(find.textContaining('Beispielnetz · AS64500'), findsOneWidget);
    await _press(tester, 'Mehr');
    expect(find.text('schicht · Nur lesen'), findsOneWidget);
    expect(find.text('Abmelden'), findsOneWidget);
    await _press(tester, 'Lernen');
    expect(find.text('17/30 Tage'), findsOneWidget);
    await _press(tester, 'Funk');
    expect(find.text('Funkspektrum'), findsOneWidget);
    expect(find.textContaining('Träger fehlt · 72 s'), findsOneWidget);
    await _press(tester, 'Mehr');
    await _press(tester, 'Anbieter');
    expect(find.text('Anbieter A'), findsOneWidget);
    expect(api.reads, Area.values);
    await tester.tap(find.byTooltip('Aktualisieren'));
    await tester.pumpAndSettle();
    expect(api.reads.length, 6);
    await _press(tester, 'Mehr');
    await _press(tester, 'Abmelden');
    expect(api.logouts, 1);
    expect(api.saved, isNull);
    expect(find.text('Zur Startseite'), findsOneWidget);
    expect(api.alarmRequests, 1);
    expect(receiver.calls, isNot(contains('pair')));
  });
  testWidgets(
    'a saved session opens the overview and local reception needs no extra report',
    (tester) async {
      api.saved = credential;
      await tester.pumpWidget(
        MaterialApp(home: CentralPage(receiver, api: api)),
      );
      await tester.pumpAndSettle();
      expect(find.text('Übersicht'), findsOneWidget);
      expect(find.text('GroupAlarm mit App als Backup'), findsOneWidget);
      await _press(tester, 'Empfang');
      expect(find.text('Lokaler Empfang'), findsOneWidget);
      expect(find.text('Alarmempfang einrichten'), findsNothing);
      expect(find.text('Mitteilungen testen'), findsOneWidget);
      await _press(tester, 'Mehr');
      expect(find.text('schicht · Nur lesen'), findsOneWidget);
      expect(api.reads, [Area.state]);
      expect(api.claims, 0);
      expect(api.logouts, 0);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'offline keeps the login, revoked clears all visible data and the secure entry',
    (tester) async {
      api.saved = credential;
      await tester.pumpWidget(
        MaterialApp(home: CentralPage(receiver, api: api)),
      );
      await tester.pumpAndSettle();
      expect(find.text('werk-1'), findsOneWidget);
      api.unreachable = true;
      await tester.tap(find.byTooltip('Aktualisieren'));
      await tester.pumpAndSettle();
      expect(api.saved, isNotNull);
      expect(find.text('werk-1'), findsNothing);
      api.revoked = true;
      await _press(tester, 'Erneut versuchen');
      expect(api.saved, isNull);
      expect(find.textContaining('schicht'), findsNothing);
      expect(find.text(CentralProblem.revoked.message), findsOneWidget);
      expect(find.text('Zur Startseite'), findsOneWidget);
    },
  );
  testWidgets(
    'failed remote logout requires confirmation before local deletion',
    (tester) async {
      api.saved = credential;
      await tester.pumpWidget(
        MaterialApp(home: CentralPage(receiver, api: api)),
      );
      await tester.pumpAndSettle();
      api.unreachable = true;
      await _press(tester, 'Mehr');
      await _press(tester, 'Abmelden');
      expect(api.saved, isNotNull);
      await _press(tester, 'Zugang lokal entfernen');
      expect(api.saved, isNotNull);
      await _press(tester, 'Lokal löschen');
      expect(api.saved, isNull);
    },
  );
}
