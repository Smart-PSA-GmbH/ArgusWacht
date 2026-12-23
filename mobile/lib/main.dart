// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:async';
import 'dart:io';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'receiver.dart';
import 'scan.dart';

const navy = Color(0xff102943);
const muted = Color(0xff526879);
const red = Color(0xffbf3229);
const pale = Color(0xfff0f4f8);

void main() => runApp(const ArgusWacht());

class ArgusWacht extends StatelessWidget {
  const ArgusWacht({super.key, this.receiver = const Receiver()});
  final Receiver receiver;
  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'ArgusWacht',
      debugShowCheckedModeBanner: false,
      theme: ThemeData(
        scaffoldBackgroundColor: pale,
        colorScheme: ColorScheme.fromSeed(
          seedColor: navy,
          primary: navy,
          surface: Colors.white,
        ),
        appBarTheme: const AppBarTheme(
          backgroundColor: pale,
          foregroundColor: navy,
          centerTitle: false,
        ),
        filledButtonTheme: FilledButtonThemeData(
          style: FilledButton.styleFrom(
            minimumSize: const Size(0, 54),
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(14),
            ),
            textStyle: const TextStyle(
              fontWeight: FontWeight.w700,
              fontSize: 16,
            ),
          ),
        ),
        textTheme: ThemeData.light().textTheme.apply(
          bodyColor: navy,
          displayColor: navy,
        ),
      ),
      home: AlarmHome(receiver),
    );
  }
}

class AlarmHome extends StatefulWidget {
  const AlarmHome(this.receiver, {super.key});
  final Receiver receiver;
  @override
  State<AlarmHome> createState() => _AlarmHomeState();
}

class _AlarmHomeState extends State<AlarmHome> with WidgetsBindingObserver {
  ReceiverStatus? status;
  String? error;
  bool busy = false;
  bool reading = false;
  Timer? soundTest;
  int operation = 0;
  Timer? timer;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    resume();
  }

  void resume() {
    timer?.cancel();
    refresh();
    timer = Timer.periodic(const Duration(seconds: 2), (_) => refresh());
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      resume();
    } else {
      timer?.cancel();
    }
  }

  @override
  void dispose() {
    soundTest?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    timer?.cancel();
    super.dispose();
  }

  Future<void> refresh() async {
    if (busy || reading) return;
    reading = true;
    final start = operation;
    try {
      final snapshot = await widget.receiver.call('status');
      if (mounted && operation == start) {
        setState(() {
          status = snapshot;
          error = null;
        });
      }
    } catch (_) {
      if (mounted && operation == start) {
        setState(
          () => error =
              'Empfangsstatus nicht verfügbar. Verbindung und App-Berechtigungen prüfen.',
        );
      }
    } finally {
      reading = false;
    }
  }

  Future<void> perform(String method, [Map<String, Object>? args]) async {
    if (busy) return;
    operation++;
    setState(() => busy = true);
    try {
      final snapshot = await widget.receiver.call(method, args);
      if (mounted) {
        if (method == 'test') {
          final requested = args?['critical'] == true;
          final info = !requested
              ? 'Normale Testmitteilung in 5 Sekunden.'
              : snapshot.critical
              ? 'Kritischer Test in 5 Sekunden. Du kannst dein Gerät jetzt sperren.'
              : Platform.isIOS
              ? 'Kritische Hinweise sind nicht freigegeben. In 5 Sekunden kommt ein normaler Test.'
              : 'Test in 5 Sekunden. Der Alarmkanal ist leise oder hat eine niedrige Priorität.';
          ScaffoldMessenger.of(context)
            ..hideCurrentSnackBar()
            ..showSnackBar(
              SnackBar(
                content: Text(info),
                duration: const Duration(seconds: 5),
              ),
            );
          soundTest = Timer(const Duration(seconds: 5), () {
            if (mounted) setState(() => soundTest = null);
          });
        }
        setState(() {
          status = snapshot;
          error = null;
        });
      }
    } catch (e) {
      if (!mounted) return;
      final hint = e is PlatformException ? e.message : null;
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(
          SnackBar(
            content: Text(
              hint ??
                  'Vorgang fehlgeschlagen. Prüfe die WLAN-Verbindung und versuche es erneut.',
            ),
          ),
        );
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> testSound() async {
    if (busy || soundTest != null) return;
    final critical = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Mitteilungen testen'),
        scrollable: true,
        content: const Text(
          'Dieses Gerät zeigt in 5 Sekunden eine Probe an. Der kritische Alarm kann laut sein. Du kannst den Bildschirm vorher sperren. Die Zentrale und GroupAlarm werden nicht kontaktiert.',
        ),
        actions: [
          FilledButton.icon(
            style: FilledButton.styleFrom(backgroundColor: red),
            onPressed: () => Navigator.pop(ctx, true),
            icon: const Icon(Icons.notification_important_outlined),
            label: const Text('Kritisch testen'),
          ),
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Normal testen'),
          ),
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Abbrechen'),
          ),
        ],
      ),
    );
    if (mounted && critical != null) {
      await perform('test', {'critical': critical});
    }
  }

  Future<void> scan() async {
    if (busy) return;
    setState(() => busy = true);
    Invitation? invitation;
    try {
      final raw = await widget.receiver.scan();
      if (!mounted || raw == null) return;
      invitation = Invitation.parse(raw);
      if (invitation == null) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(
            content: Text(
              'Ungültiger QR-Code. Scanne den Code aus dem Bereich GroupAlarm der ArgusWacht-Zentrale.',
            ),
          ),
        );
        return;
      }
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text(
              (e is PlatformException ? e.message : null) ??
                  'Kamera nicht verfügbar. Bitte prüfe die Berechtigungen.',
            ),
          ),
        );
      }
      return;
    } finally {
      if (mounted) setState(() => busy = false);
    }
    if (!mounted) return;
    final confirmed = invitation;
    final ssid = await showModalBottomSheet<String>(
      context: context,
      showDragHandle: true,
      isScrollControlled: true,
      builder: (_) => ConfirmStation(confirmed),
    );
    if (ssid != null && mounted) await perform('pair', confirmed.claim(ssid));
  }

  Future<void> forget() async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Kopplung löschen?'),
        content: const Text(
          'Die App löscht den Zugang und die lokalen Alarme. Entziehe dem Gerät zusätzlich in der Zentrale den Zugang. Zur erneuten Kopplung brauchst du einen neuen QR-Code.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Abbrechen'),
          ),
          TextButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Kopplung löschen', style: TextStyle(color: red)),
          ),
        ],
      ),
    );
    if (mounted && ok == true) await perform('forget');
  }

  @override
  Widget build(BuildContext context) {
    final current = status;
    return Scaffold(
      appBar: AppBar(
        titleSpacing: 22,
        actions: [
          IconButton(
            tooltip: 'Mitteilungen testen',
            onPressed: busy || soundTest != null ? null : testSound,
            icon: const Icon(Icons.notifications_active_outlined),
          ),
        ],
        title: const Row(
          children: [
            CustomPaint(size: Size(30, 34), painter: ArgusMark()),
            SizedBox(width: 8),
            Flexible(
              child: FittedBox(
                fit: BoxFit.scaleDown,
                child: Text(
                  'ArgusWacht',
                  style: TextStyle(
                    fontWeight: FontWeight.w800,
                    letterSpacing: -0.8,
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
      body: SafeArea(
        child: Align(
          alignment: Alignment.topCenter,
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 580),
            child: ListView(
              key: ValueKey(current?.paired),
              padding: const EdgeInsets.fromLTRB(20, 12, 20, 20),
              children: [
                if (busy || current == null && error == null)
                  const LinearProgressIndicator(),
                if (error != null) ...[
                  Notice(error!),
                  OutlinedButton(
                    onPressed: refresh,
                    child: const Text('Erneut versuchen'),
                  ),
                ] else if (current != null)
                  if (!current.paired) ...[
                    const Introduction(),
                    const SizedBox(height: 18),
                    FilledButton.icon(
                      onPressed: busy ? null : scan,
                      icon: const Icon(Icons.qr_code_scanner),
                      label: const Text('QR-Code scannen'),
                    ),
                    const SizedBox(height: 16),
                    const Text(
                      'Der QR-Code ist zwei Minuten gültig. Für die Kopplung ist kein Adminpasswort nötig.',
                      style: TextStyle(color: muted, height: 1.45),
                    ),
                  ] else ...[
                    ConnectionCard(current),
                    if (current.enabled && !current.notifications)
                      const Notice(
                        'Mitteilungen sind blockiert. Erlaube Benachrichtigungen für ArgusWacht in den Systemeinstellungen.',
                      ),
                    if (current.enabled &&
                        Platform.isIOS &&
                        !current.background)
                      const Notice(
                        'Empfang nur bei geöffneter App. Für den Hintergrund sind die Apple-Freigabe für Local Push und das hinterlegte WLAN erforderlich.',
                      ),
                    if (current.enabled &&
                        !Platform.isIOS &&
                        !current.background)
                      const Notice(
                        'Der Empfangsdienst läuft nicht. Starte den Empfang erneut.',
                      ),
                    if (current.enabled &&
                        current.notifications &&
                        !current.critical)
                      Notice(
                        Platform.isIOS
                            ? 'Standardton aktiv. Kritische Hinweise trotz Stummschaltung benötigen eine zusätzliche Freigabe.'
                            : 'Ton und Wichtigkeit des Alarmkanals in den Systemeinstellungen prüfen.',
                      ),
                    const SizedBox(height: 24),
                    const Text(
                      'Lokale Alarme',
                      style: TextStyle(
                        fontSize: 21,
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                    const Text(
                      'Letzte 15 Minuten',
                      style: TextStyle(color: muted),
                    ),
                    const SizedBox(height: 12),
                    if (current.alarms.isEmpty)
                      const Panel(
                        child: Row(
                          children: [
                            Icon(
                              Icons.notifications_none_rounded,
                              color: muted,
                            ),
                            SizedBox(width: 12),
                            Expanded(
                              child: Text('Keine lokalen Alarme empfangen.'),
                            ),
                          ],
                        ),
                      )
                    else
                      for (final alarm in current.alarms) AlarmTile(alarm),
                    const SizedBox(height: 18),
                    const Text(
                      'Die App empfängt nur kritische Alarme, für die der GroupAlarm-HTTP-Endpunkt keine Annahme bestätigt hat. Ein Internetausfall allein löst keinen Alarm aus.',
                      style: TextStyle(color: muted, height: 1.45),
                    ),
                    const SizedBox(height: 16),
                    FilledButton.icon(
                      onPressed: busy
                          ? null
                          : () => perform(current.enabled ? 'stop' : 'start'),
                      icon: Icon(
                        current.enabled
                            ? Icons.pause_circle_outline
                            : Icons.play_circle_outline,
                      ),
                      label: Text(
                        current.enabled
                            ? 'Empfang pausieren'
                            : 'Empfang starten',
                      ),
                    ),
                    const SizedBox(height: 6),
                    TextButton(
                      onPressed: busy ? null : forget,
                      child: const Text(
                        'Kopplung löschen',
                        style: TextStyle(color: red),
                      ),
                    ),
                  ],
                const SizedBox(height: 14),
                OutlinedButton.icon(
                  onPressed: busy || soundTest != null ? null : testSound,
                  icon: const Icon(Icons.notifications_active_outlined),
                  label: Text(
                    soundTest == null
                        ? 'Mitteilungen testen'
                        : 'Test eingeplant',
                  ),
                ),
                const Padding(
                  padding: EdgeInsets.only(top: 30),
                  child: Text(
                    '© 2026 Smart PSA GmbH',
                    textAlign: TextAlign.center,
                    style: TextStyle(fontSize: 12, color: muted),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class Panel extends StatelessWidget {
  const Panel({super.key, required this.child, this.color = Colors.white});
  final Widget child;
  final Color color;
  @override
  Widget build(BuildContext context) => Container(
    decoration: BoxDecoration(
      color: color,
      borderRadius: BorderRadius.circular(20),
    ),
    padding: const EdgeInsets.all(20),
    child: child,
  );
}

class Introduction extends StatelessWidget {
  const Introduction({super.key});
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      const Panel(
        color: navy,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Icon(
              Icons.wifi_tethering_rounded,
              size: 40,
              color: Color(0xff80e1d0),
            ),
            SizedBox(height: 26),
            Text(
              'Alarmempfang im WLAN',
              style: TextStyle(
                color: Colors.white,
                fontSize: 28,
                fontWeight: FontWeight.w800,
                letterSpacing: -0.8,
                height: 1.14,
              ),
            ),
            SizedBox(height: 10),
            Text(
              'Bleibt die Bestätigung von GroupAlarm aus, sendet die Zentrale kritische Alarme direkt an dein Gerät.',
              style: TextStyle(
                color: Color(0xffd0e0ec),
                fontSize: 16,
                height: 1.4,
              ),
            ),
          ],
        ),
      ),
      const SizedBox(height: 22),
      const Text(
        'Mit der Zentrale koppeln',
        style: TextStyle(fontWeight: FontWeight.w800, fontSize: 20),
      ),
      const SizedBox(height: 12),
      const Panel(
        child: Column(
          children: [
            StepLine('1', 'Verbinde dein Gerät mit dem WLAN der Wache.'),
            SizedBox(height: 16),
            StepLine(
              '2',
              'Öffne in der Zentrale unter GroupAlarm die lokale Alarmierung per App.',
            ),
            SizedBox(height: 16),
            StepLine(
              '3',
              'Erstelle dort einen QR-Code für dieses Gerät und scanne ihn hier.',
            ),
          ],
        ),
      ),
    ],
  );
}

class StepLine extends StatelessWidget {
  const StepLine(this.number, this.label, {super.key});
  final String number, label;
  @override
  Widget build(BuildContext context) => Row(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      CircleAvatar(
        radius: 14,
        backgroundColor: pale,
        foregroundColor: navy,
        child: Text(
          number,
          style: const TextStyle(fontSize: 14, fontWeight: FontWeight.bold),
        ),
      ),
      const SizedBox(width: 12),
      Expanded(
        child: Text(label, style: const TextStyle(height: 1.4, fontSize: 15)),
      ),
    ],
  );
}

class Notice extends StatelessWidget {
  const Notice(this.text, {super.key});
  final String text;
  @override
  Widget build(BuildContext context) => Container(
    margin: const EdgeInsets.only(top: 12),
    padding: const EdgeInsets.all(14),
    decoration: BoxDecoration(
      color: const Color(0xfffff1d8),
      borderRadius: BorderRadius.circular(12),
    ),
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const Icon(Icons.info_outline, color: Color(0xff754307), size: 20),
        const SizedBox(width: 10),
        Expanded(
          child: Text(
            text,
            style: const TextStyle(color: Color(0xff68420b), height: 1.38),
          ),
        ),
      ],
    ),
  );
}

String stamp(DateTime date) {
  String d(int n) => n.toString().padLeft(2, '0');
  return '${d(date.day)}.${d(date.month)}. · ${d(date.hour)}:${d(date.minute)}:${d(date.second)}';
}

class ConnectionCard extends StatelessWidget {
  const ConnectionCard(this.state, {super.key});
  final ReceiverStatus state;
  @override
  Widget build(BuildContext context) {
    final label = !state.enabled
        ? 'Empfang pausiert'
        : !state.notifications
        ? 'Mitteilungen gesperrt'
        : state.connected
        ? 'Zentrale verbunden'
        : 'Keine Verbindung';
    final live = state.enabled && state.connected && state.notifications;
    return Panel(
      color: navy,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(
                live ? Icons.wifi_rounded : Icons.wifi_off_rounded,
                color: live ? const Color(0xff80e1d0) : const Color(0xffffc480),
                size: 28,
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Text(
                  label,
                  style: const TextStyle(
                    color: Colors.white,
                    fontWeight: FontWeight.w800,
                    fontSize: 22,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          Text(
            state.url,
            style: const TextStyle(
              color: Colors.white,
              fontWeight: FontWeight.w600,
              fontSize: 16,
            ),
          ),
          if (state.ssid.isNotEmpty)
            Text(
              'WLAN · ${state.ssid}',
              style: const TextStyle(color: Colors.white),
            ),
          const SizedBox(height: 6),
          Text(
            state.lastContact == 0
                ? 'Warte auf den ersten Kontakt'
                : 'Letzter Kontakt · ${stamp(DateTime.fromMillisecondsSinceEpoch(state.lastContact))}',
            style: const TextStyle(color: Color(0xffc7dae7), fontSize: 13),
          ),
          if (state.enabled && !state.connected)
            const Padding(
              padding: EdgeInsets.only(top: 10),
              child: Text(
                'WLAN und Freigabe in der Zentrale prüfen.',
                style: TextStyle(color: Colors.white),
              ),
            ),
        ],
      ),
    );
  }
}

class AlarmTile extends StatelessWidget {
  const AlarmTile(this.alarm, {super.key});
  final LocalAlarm alarm;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(bottom: 10),
    child: Panel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              const Icon(Icons.notification_important, color: red),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  stamp(alarm.time),
                  style: const TextStyle(
                    color: red,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Text(
            alarm.title,
            style: const TextStyle(fontSize: 20, fontWeight: FontWeight.w800),
          ),
          Text(
            '${alarm.host} · ${alarm.service}',
            style: const TextStyle(fontSize: 16),
          ),
          const Divider(height: 24),
          Text(
            alarm.test
                ? 'Test der lokalen Benachrichtigung. Kein Einsatz und kein Versand über GroupAlarm.'
                : alarm.rejected
                ? 'GroupAlarm hat den Alarm abgelehnt.'
                : 'Annahme durch GroupAlarm unklar. Eine doppelte Meldung ist möglich.',
            style: const TextStyle(color: muted, height: 1.35),
          ),
          const SizedBox(height: 6),
          SelectableText(
            'Vorgang ${alarm.id}',
            style: const TextStyle(color: muted, fontSize: 12),
          ),
        ],
      ),
    ),
  );
}

class ArgusMark extends CustomPainter {
  const ArgusMark();

  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.width / 60, size.height / 70);
    canvas.translate(-18, -13);
    final ink = Paint()..color = navy;
    final light = Paint()..color = Colors.white;
    final outline = Path()
      ..moveTo(48, 13)
      ..lineTo(78, 24)
      ..lineTo(78, 44)
      ..quadraticBezierTo(78, 69, 48, 83)
      ..quadraticBezierTo(18, 69, 18, 44)
      ..lineTo(18, 24)
      ..close();
    canvas.drawPath(outline, ink);
    final eye = Path()
      ..moveTo(27, 45)
      ..quadraticBezierTo(48, 20, 69, 45)
      ..quadraticBezierTo(48, 70, 27, 45)
      ..close();
    canvas.drawPath(eye, light);
    canvas.drawCircle(
      const Offset(48, 45),
      10,
      Paint()..color = const Color(0xffe54538),
    );
    canvas.drawCircle(const Offset(48, 45), 5, ink);
    canvas.drawCircle(const Offset(51, 42), 2, light);
  }

  @override
  bool shouldRepaint(ArgusMark oldDelegate) => false;
}
