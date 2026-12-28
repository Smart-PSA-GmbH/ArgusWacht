// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:async';
import 'dart:convert';

import 'package:arguswacht/main.dart';
import 'package:arguswacht/receiver.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

const url = 'https://192.168.178.100:9643';
final pin = 'ab' * 32;
final code = 'q' * 43;
final invitation = jsonEncode({'v': 1, 'url': url, 'pin': pin, 'code': code});
final alarm = {
  'id': 'a' * 24,
  'title': 'Server weiterhin nicht erreichbar',
  'host': 'station',
  'service': 'server',
  'time': '2026-12-23T12:15:12.123456789Z',
  'status': 'unconfirmed',
};

class FakeReceiver extends Receiver {
  FakeReceiver({this.paired = false, this.alarms = const []});

  String? scanned = invitation;
  bool paired;
  String deviceId = "";
  bool enabled = true;
  bool online = true;
  bool allowed = true;
  bool? normalAllowed, criticalAllowed;
  List<Map<String, String>> alarms;
  final actions = <String>[];
  Map<String, Object>? claim;
  bool? critical;
  Completer<ReceiverStatus>? pendingStatus;

  @override
  Future<String?> scan() async => scanned;

  ReceiverStatus get snapshot => ReceiverStatus({
    'paired': paired,
    'deviceId': deviceId,
    'enabled': paired && enabled,
    'connected': paired && enabled && online,
    'notifications': allowed,
    if (normalAllowed != null) 'normalNotifications': normalAllowed,
    if (criticalAllowed != null) 'criticalNotifications': criticalAllowed,
    'background': enabled,
    'critical': true,
    'url': paired ? url : '',
    'alarms': alarms,
    'token': 'sensitive-device-token',
  });

  @override
  Future<ReceiverStatus> call(
    String method, [
    Map<String, Object>? args,
  ]) async {
    if (method == 'status') {
      return pendingStatus?.future ?? Future.value(snapshot);
    }
    actions.add(method);
    switch (method) {
      case 'test':
        critical = args!['critical'] as bool;
      case 'pair':
        claim = args;
        paired = enabled = true;
      case 'stop':
        enabled = false;
      case 'start':
        enabled = true;
      case 'forget':
        paired = enabled = false;
        alarms = [];
      default:
        throw StateError('Unexpected receiver operation');
    }
    return snapshot;
  }
}

Future<void> mount(
  WidgetTester tester,
  FakeReceiver receiver, {
  Size size = const Size(412, 1500),
}) async {
  tester.view.devicePixelRatio = 1;
  tester.view.physicalSize = size;
  addTearDown(tester.view.resetDevicePixelRatio);
  addTearDown(tester.view.resetPhysicalSize);
  await tester.pumpWidget(ArgusWacht(receiver: receiver));
  await tester.pumpAndSettle();
}

Future<void> press(WidgetTester tester, String label) async {
  final button = find.text(label);
  if (button.evaluate().isEmpty) {
    await tester.scrollUntilVisible(
      button,
      190,
      scrollable: find.byType(Scrollable).first,
    );
  }
  await tester.ensureVisible(button);
  await tester.pumpAndSettle();
  await tester.tap(button);
  await tester.pumpAndSettle();
}

void secretsHidden() {
  for (final secret in [code, 'sensitive-device-token']) {
    expect(
      find.textContaining(secret, findRichText: true, skipOffstage: false),
      findsNothing,
    );
    expect(
      find.bySemanticsLabel(RegExp(secret), skipOffstage: false),
      findsNothing,
    );
  }
}

void main() {
  const vault = MethodChannel('com.smartpsa.arguswacht/personal');
  setUp(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(vault, (call) async {
          if (call.method == 'read') return null;
          fail('Unexpected vault command');
        });
  });
  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(vault, null);
  });
  testWidgets(
    'device sound test works without credentials, honors cancel and the chosen priority',
    (tester) async {
      final receiver = FakeReceiver();
      await mount(tester, receiver);
      await press(tester, 'Mitteilungen testen');
      await press(tester, 'Abbrechen');
      expect(receiver.actions, isEmpty);
      for (final critical in [true, false]) {
        await press(tester, 'Mitteilungen testen');
        await press(tester, critical ? 'Kritisch testen' : 'Normal testen');
        expect(receiver.critical, critical);
        expect(find.text('Test eingeplant'), findsOneWidget);
        await tester.pump(const Duration(seconds: 6));
        await tester.pumpAndSettle();
      }
      expect(receiver.actions, ['test', 'test']);
      expect(receiver.paired, isFalse);
    },
  );
  testWidgets('LAN probe is never reported as a GroupAlarm failure', (
    tester,
  ) async {
    final receiver = FakeReceiver(
      paired: true,
      alarms: [
        {...alarm, 'title': 'PROBEALARM', 'status': 'test_critical'},
      ],
    );
    await mount(tester, receiver);
    expect(find.text('PROBEALARM'), findsOneWidget);
    expect(
      find.textContaining('Test der lokalen Benachrichtigung'),
      findsOneWidget,
    );
    expect(
      find.textContaining('Annahme durch GroupAlarm unklar'),
      findsNothing,
    );
  });

  testWidgets(
    'real local notices and alarms never imply a GroupAlarm failure',
    (tester) async {
      final receiver = FakeReceiver(
        paired: true,
        alarms: [
          {...alarm, 'status': 'local'},
          {
            ...alarm,
            'id': 'b' * 24,
            'status': 'local_notice',
            'title': 'Neue Anmeldung',
          },
        ],
      );
      await mount(tester, receiver);
      final tiles = find.byType(AlarmTile);
      expect(tiles, findsNWidgets(2));
      expect(
        find.descendant(
          of: tiles.first,
          matching: find.text('Kritischer IT-Alarm der Zentrale.'),
        ),
        findsOneWidget,
      );
      expect(
        find.descendant(
          of: tiles.last,
          matching: find.text('IT-Hinweis der Zentrale.'),
        ),
        findsOneWidget,
      );
      expect(
        find.descendant(of: tiles, matching: find.textContaining('GroupAlarm')),
        findsNothing,
      );
      expect(
        find.descendant(of: tiles, matching: find.textContaining('Test')),
        findsNothing,
      );
    },
  );

  testWidgets(
    'a blocked notification channel leaves the other channel connected',
    (tester) async {
      final receiver = FakeReceiver(paired: true)..normalAllowed = false;
      await mount(tester, receiver);
      expect(find.text('Zentrale verbunden'), findsOneWidget);
      expect(
        find.textContaining('„Normale IT-Hinweise“ ist in Android gesperrt'),
        findsOneWidget,
      );
      receiver.normalAllowed = true;
      receiver.criticalAllowed = false;
      await tester.pump(const Duration(seconds: 2));
      await tester.pump();
      expect(find.text('Zentrale verbunden'), findsOneWidget);
      expect(
        find.textContaining('„Kritische IT-Alarme“ ist in Android gesperrt'),
        findsOneWidget,
      );
      expect(receiver.actions, isEmpty);
    },
  );

  testWidgets('camera cancellation and invalid QR never pair the device', (
    tester,
  ) async {
    final receiver = FakeReceiver()..scanned = null;
    await mount(tester, receiver);
    await press(tester, 'QR-Code scannen');
    expect(find.text('Zentrale bestätigen'), findsNothing);
    receiver.scanned = invitation.replaceFirst(
      '192.168.178.100',
      '203.0.113.7',
    );
    await press(tester, 'QR-Code scannen');
    expect(find.textContaining('Ungültiger QR-Code.'), findsOneWidget);
    expect(receiver.actions, isEmpty);
    secretsHidden();
  });

  testWidgets(
    'small phone shows confirmation without claim and then live connection',
    (tester) async {
      final receiver = FakeReceiver();
      await mount(tester, receiver, size: const Size(320, 568));
      await press(tester, 'QR-Code scannen');
      expect(find.text('Zentrale bestätigen'), findsOneWidget);
      expect(find.text(url), findsOneWidget);
      expect(find.text(pin), findsOneWidget);
      expect(receiver.actions, isEmpty);
      secretsHidden();
      await press(tester, 'Abbrechen');
      expect(receiver.actions, isEmpty);
      await press(tester, 'QR-Code scannen');
      await press(tester, 'Mit Zentrale koppeln');
      expect(receiver.actions, ['pair']);
      expect(receiver.claim, {
        'url': url,
        'pin': pin,
        'code': code,
        'ssid': '',
      });
      expect(find.text('Zentrale verbunden').hitTestable(), findsOneWidget);
      expect(find.text(pin), findsNothing);
      secretsHidden();
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'rejected and unconfirmed alarms carry the correct separate warnings',
    (tester) async {
      final receiver = FakeReceiver(
        paired: true,
        alarms: [
          {
            ...alarm,
            'id': 'b' * 24,
            'title': 'Dienst weiterhin inaktiv',
            'service': 'ssh',
            'status': 'rejected',
          },
          alarm,
        ],
      );
      await mount(tester, receiver);
      final tiles = find.byType(AlarmTile);
      expect(tiles, findsNWidgets(2));
      expect(
        find.descendant(of: tiles.first, matching: find.text('station · ssh')),
        findsOneWidget,
      );
      expect(
        find.descendant(
          of: tiles.first,
          matching: find.text('GroupAlarm hat den Alarm abgelehnt.'),
        ),
        findsOneWidget,
      );
      expect(
        find.descendant(
          of: tiles.last,
          matching: find.textContaining('Annahme durch GroupAlarm unklar.'),
        ),
        findsOneWidget,
      );
      expect(
        find.descendant(
          of: tiles.last,
          matching: find.text('Vorgang ${alarm['id']}'),
        ),
        findsOneWidget,
      );
      secretsHidden();
    },
  );

  testWidgets(
    'disconnection and blocked notification permission alone never create an alarm',
    (tester) async {
      final receiver = FakeReceiver(paired: true)..online = false;
      await mount(tester, receiver);
      expect(find.text('Keine Verbindung'), findsOneWidget);
      expect(
        find.text('Keine lokalen Benachrichtigungen empfangen.'),
        findsOneWidget,
      );
      receiver.online = true;
      receiver.allowed = false;
      await tester.pump(const Duration(seconds: 2));
      await tester.pump();
      expect(find.text('Mitteilungen gesperrt'), findsOneWidget);
      expect(find.byType(AlarmTile), findsNothing);
      expect(receiver.actions, isEmpty);
    },
  );

  testWidgets(
    'guest does not see another personal receiver or its alarm history',
    (tester) async {
      final receiver = FakeReceiver(paired: true, alarms: [alarm])
        ..deviceId = 'A' * 26;
      await mount(tester, receiver);
      expect(find.textContaining('anderen Anmeldung'), findsOneWidget);
      expect(find.byType(AlarmTile), findsNothing);
      expect(find.text(url), findsNothing);
      expect(find.text('QR-Code scannen'), findsOneWidget);
      expect(receiver.actions, isEmpty);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets('revoking the pairing removes recent alarms from the screen', (
    tester,
  ) async {
    final receiver = FakeReceiver(paired: true, alarms: [alarm]);
    await mount(tester, receiver);
    expect(find.byType(AlarmTile), findsOneWidget);
    receiver.paired = false;
    await tester.pump(const Duration(seconds: 2));
    await tester.pumpAndSettle();
    expect(find.byType(AlarmTile), findsNothing);
    expect(find.text(url), findsNothing);
    expect(find.text('QR-Code scannen'), findsOneWidget);
    expect(receiver.actions, isEmpty);
  });

  testWidgets(
    'pause beats stale status, resume works, forgetting requires confirmation',
    (tester) async {
      final receiver = FakeReceiver(paired: true, alarms: [alarm]);
      await mount(tester, receiver);
      final old = receiver.snapshot;
      final stale = Completer<ReceiverStatus>();
      receiver.pendingStatus = stale;
      await tester.pump(const Duration(seconds: 2));
      await press(tester, 'Empfang pausieren');
      receiver.pendingStatus = null;
      stale.complete(old);
      await tester.pumpAndSettle();
      expect(find.text('Empfang pausiert'), findsOneWidget);
      await press(tester, 'Empfang starten');
      expect(find.text('Zentrale verbunden'), findsOneWidget);
      await press(tester, 'Kopplung löschen');
      expect(find.text('Kopplung löschen?'), findsOneWidget);
      await press(tester, 'Abbrechen');
      expect(receiver.actions, ['stop', 'start']);
      await press(tester, 'Kopplung löschen');
      await tester.tap(
        find.descendant(
          of: find.byType(AlertDialog),
          matching: find.text('Kopplung löschen'),
        ),
      );
      await tester.pumpAndSettle();
      expect(receiver.actions, ['stop', 'start', 'forget']);
      expect(find.byType(AlarmTile), findsNothing);
      expect(find.text(url), findsNothing);
      expect(find.text('QR-Code scannen'), findsOneWidget);
      secretsHidden();
    },
  );
}
