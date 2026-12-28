// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'central_api.dart';
import 'design.dart';
import 'receiver.dart';
import 'scan.dart';
import 'station_art.dart';

class ReceiverView extends StatefulWidget {
  const ReceiverView(
    this.receiver, {
    super.key,
    this.onInvitation,
    this.deviceId,
    this.onStatus,
    this.setup,
    this.sessionProblem,
  });
  final Receiver receiver;
  final Future<void> Function(PersonalInvitation)? onInvitation;
  final String? deviceId;
  final ValueChanged<ReceiverStatus>? onStatus;
  final Widget? setup;
  final Widget? sessionProblem;

  @override
  State<ReceiverView> createState() => _ReceiverViewState();
}

class _ReceiverViewState extends State<ReceiverView>
    with WidgetsBindingObserver {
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
        widget.onStatus?.call(snapshot);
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
        widget.onStatus?.call(snapshot);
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
      final personal = PersonalInvitation.parse(raw);
      if (personal != null) {
        setState(() => busy = false);
        await widget.onInvitation!(personal);
        return;
      }
      invitation = Invitation.parse(raw);
      if (invitation == null || status?.paired == true) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(
            content: Text(
              'Ungültiger QR-Code. Öffne dein Benutzerkonto in der Zentrale und wähle unter „App verbinden“ den Punkt „QR-Code anzeigen“.',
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
      useSafeArea: true,
      builder: (_) => ConfirmStation(confirmed),
    );
    if (ssid != null && mounted) await perform('pair', confirmed.claim(ssid));
  }

  Future<void> forget() async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        scrollable: true,
        title: const Text('Kopplung löschen?'),
        content: const Text(
          'Die App löscht nur die lokale Alarmkopplung und die gespeicherten Meldungen. Entziehe dem Gerät zusätzlich in der Zentrale den Alarmzugang. Eine persönliche Anmeldung bleibt erhalten.',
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
    final guest = widget.onInvitation != null;
    final loading = current == null && error == null;
    final linked =
        widget.deviceId != null && widget.deviceId == current?.deviceId;
    final testButton = TextButton.icon(
      onPressed: busy || soundTest != null ? null : testSound,
      icon: const Icon(Icons.notifications_active_outlined, size: 20),
      label: Text(
        soundTest == null ? 'Mitteilungen testen' : 'Test eingeplant',
      ),
    );
    final scanButton = FilledButton.icon(
      onPressed: busy ? null : scan,
      icon: const Icon(Icons.qr_code_scanner_rounded),
      label: const Text('QR-Code scannen'),
    );
    return RefreshIndicator(
      onRefresh: refresh,
      child: ListView(
        key: ValueKey(current?.paired),
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 20, 16, 24),
        children: [
          if (busy || loading) const LinearProgressIndicator(),
          if (widget.sessionProblem != null) ...[
            widget.sessionProblem!,
            const SizedBox(height: 12),
          ],
          if (error != null) ...[
            Notice(error!, tone: Tone.danger),
            TextButton(
              onPressed: refresh,
              child: const Text('Erneut versuchen'),
            ),
          ],
          if (current != null && current.linkedElsewhere(widget.deviceId)) ...[
            const Notice(
              'Dieser Empfänger gehört zu einer anderen Anmeldung. Die gespeicherten Meldungen bleiben verborgen. Prüfe den Zugang in der Zentrale.',
            ),
            if (guest) ...[const SizedBox(height: 14), scanButton],
            TextButton(
              onPressed: busy ? null : forget,
              child: const Text(
                'Kopplung löschen',
                style: TextStyle(color: red),
              ),
            ),
          ] else if (!loading && guest && current?.paired != true) ...[
            _Welcome(scan: scanButton),
            const SizedBox(height: 6),
            testButton,
          ] else if (current != null && error == null) ...[
            const PageHeading(
              'Lokaler Empfang',
              subtitle: 'Benachrichtigungen auf diesem Gerät',
            ),
            const SizedBox(height: 18),
            if (current.paired) ...[
              _ConnectionCard(current),
              for (final warning in _warnings(current)) ...[
                const SizedBox(height: 10),
                Notice(warning),
              ],
              const SizedBox(height: 24),
              const SectionLabel('Meldungen', hint: 'Letzte 15 Minuten'),
              const SizedBox(height: 10),
              if (current.alarms.isEmpty)
                const Surface(
                  child: Row(
                    children: [
                      StatusIcon(
                        Icons.notifications_none_rounded,
                        tone: Tone.neutral,
                      ),
                      SizedBox(width: 12),
                      Expanded(
                        child: Text(
                          'Keine lokalen Benachrichtigungen empfangen.',
                          style: TextStyle(color: muted),
                        ),
                      ),
                    ],
                  ),
                )
              else
                for (final alarm in current.alarms) AlarmTile(alarm),
              const SizedBox(height: 20),
              if (current.enabled)
                OutlinedButton.icon(
                  onPressed: busy ? null : () => perform('stop'),
                  icon: const Icon(Icons.pause_circle_outline_rounded),
                  label: const Text('Empfang pausieren'),
                )
              else
                FilledButton.icon(
                  onPressed: busy ? null : () => perform('start'),
                  icon: const Icon(Icons.play_circle_outline_rounded),
                  label: const Text('Empfang starten'),
                ),
              testButton,
              const SizedBox(height: 8),
              const _Help(
                label: 'Wann meldet sich die App?',
                text:
                    'Das Gerät muss die Zentrale im lokalen Netz erreichen. Unter „Benachrichtigung“ legt ihr den Versandweg fest. Als Backup übernimmt die App, wenn ein benötigter GroupAlarm-Flow fehlt oder die Annahme ausbleibt. Bei „Nur GroupAlarm“ gibt es keine automatischen App-Meldungen.',
              ),
              if (linked)
                const Padding(
                  padding: EdgeInsets.only(top: 12),
                  child: Text(
                    'Beim Abmelden von der Zentrale endet auch dieser Alarmempfang.',
                    style: TextStyle(color: muted),
                  ),
                ),
              if (guest) ...[
                const SizedBox(height: 20),
                const Text(
                  'Melde dich für die persönliche Übersicht an. Die bestehende Alarmkopplung bleibt erhalten.',
                  style: TextStyle(color: muted),
                ),
                const SizedBox(height: 12),
                scanButton,
              ],
              if (!linked)
                TextButton(
                  onPressed: busy ? null : forget,
                  child: const Text(
                    'Kopplung löschen',
                    style: TextStyle(color: red),
                  ),
                ),
            ] else ...[
              if (widget.setup != null) widget.setup!,
              const SizedBox(height: 8),
              testButton,
            ],
          ],
        ],
      ),
    );
  }
}

Iterable<String> _warnings(ReceiverStatus current) sync* {
  if (!current.notifications) {
    yield 'Mitteilungen sind blockiert. Erlaube Benachrichtigungen für ArgusWacht in den Systemeinstellungen.';
  }
  if (!current.enabled) return;
  if (!current.background) {
    yield Platform.isIOS
        ? 'Empfang nur bei geöffneter App. Für den Hintergrund sind die Apple-Freigabe für Local Push und das hinterlegte WLAN erforderlich.'
        : 'Der Empfangsdienst läuft nicht. Starte den Empfang erneut.';
  }
  if (!current.notifications) return;
  if (!current.normalNotifications) {
    yield 'Der Kanal „Normale IT-Hinweise“ ist in Android gesperrt.';
  }
  if (!current.criticalNotifications) {
    yield 'Der Kanal „Kritische IT-Alarme“ ist in Android gesperrt.';
  } else if (!current.critical) {
    yield Platform.isIOS
        ? 'Standardton aktiv. Kritische Hinweise trotz Stummschaltung benötigen eine zusätzliche Freigabe.'
        : 'Ton und Wichtigkeit des Alarmkanals in den Systemeinstellungen prüfen.';
  }
}

class _Welcome extends StatelessWidget {
  const _Welcome({required this.scan});
  final Widget scan;
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 430),
          child: const RepaintBoundary(child: StationArt()),
        ),
      ),
      const SizedBox(height: 16),
      Text(
        'Zentrale verbinden',
        textAlign: TextAlign.center,
        style: Theme.of(context).textTheme.headlineSmall,
      ),
      const SizedBox(height: 10),
      const Padding(
        padding: EdgeInsets.symmetric(horizontal: 10),
        child: Text(
          'Verbinde dich mit dem WLAN deiner Wache und scanne den persönlichen QR-Code aus deinem Benutzerkonto.',
          textAlign: TextAlign.center,
          style: TextStyle(color: muted, fontSize: 15, height: 1.45),
        ),
      ),
      const SizedBox(height: 24),
      scan,
      const SizedBox(height: 16),
      const _Help(
        label: 'Wo finde ich den QR-Code?',
        text:
            'Öffne in der Webzentrale dein Benutzerkonto. Wähle „App verbinden“ und dann „QR-Code anzeigen“. Der Code meldet dich an und richtet bei Freigabe auch den lokalen Alarmempfang ein.',
      ),
    ],
  );
}

class _Help extends StatelessWidget {
  const _Help({required this.label, required this.text});
  final String label, text;
  @override
  Widget build(BuildContext context) => Surface(
    padding: EdgeInsets.zero,
    child: ExpansionTile(
      shape: const Border(),
      collapsedShape: const Border(),
      tilePadding: const EdgeInsets.symmetric(horizontal: 14),
      title: Text(
        label,
        style: const TextStyle(
          fontWeight: FontWeight.w600,
          fontSize: 14,
          color: ink,
        ),
      ),
      childrenPadding: const EdgeInsets.fromLTRB(14, 0, 14, 16),
      children: [Text(text, style: const TextStyle(color: muted))],
    ),
  );
}

String _stamp(DateTime date) {
  String d(int n) => n.toString().padLeft(2, '0');
  return '${d(date.day)}.${d(date.month)}. · ${d(date.hour)}:${d(date.minute)}:${d(date.second)}';
}

class _ConnectionCard extends StatelessWidget {
  const _ConnectionCard(this.state);
  final ReceiverStatus state;
  @override
  Widget build(BuildContext context) {
    final (label, icon, tone) = !state.notifications
        ? (
            'Mitteilungen gesperrt',
            Icons.notifications_off_outlined,
            Tone.danger,
          )
        : !state.enabled
        ? ('Empfang pausiert', Icons.pause_circle_outline_rounded, Tone.neutral)
        : state.connected
        ? ('Zentrale verbunden', Icons.wifi_rounded, Tone.good)
        : ('Keine Verbindung', Icons.wifi_off_rounded, Tone.warning);
    return Surface(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              StatusIcon(icon, tone: tone),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      label,
                      style: TextStyle(
                        fontSize: 17,
                        fontWeight: FontWeight.w700,
                        color: tone.color,
                      ),
                    ),
                    if (state.url.isNotEmpty)
                      Text(
                        state.url,
                        style: Theme.of(context).textTheme.bodySmall,
                      ),
                  ],
                ),
              ),
            ],
          ),
          if (state.ssid.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 12),
              child: Text('WLAN · ${state.ssid}'),
            ),
          const Divider(height: 26),
          Text(
            state.lastContact == 0
                ? 'Warte auf den ersten Kontakt'
                : 'Letzter Kontakt · ${_stamp(DateTime.fromMillisecondsSinceEpoch(state.lastContact))}',
            style: Theme.of(context).textTheme.bodySmall,
          ),
          if (state.enabled && !state.connected)
            const Text(
              'WLAN und Freigabe in der Zentrale prüfen.',
              style: TextStyle(color: muted),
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
  Widget build(BuildContext context) {
    final (label, tone) = switch (alarm.kind) {
      LocalAlarmKind.test => ('Test', Tone.neutral),
      LocalAlarmKind.criticalTest => ('Kritischer Test', Tone.warning),
      LocalAlarmKind.localNotice => ('Hinweis', Tone.info),
      _ => ('Kritisch', Tone.danger),
    };
    return Padding(
      padding: const EdgeInsets.only(bottom: 10),
      child: Surface(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Wrap(
              alignment: WrapAlignment.spaceBetween,
              crossAxisAlignment: WrapCrossAlignment.center,
              spacing: 8,
              runSpacing: 6,
              children: [
                StatusBadge(label, tone: tone),
                Text(
                  _stamp(alarm.time),
                  style: Theme.of(context).textTheme.bodySmall,
                ),
              ],
            ),
            const SizedBox(height: 12),
            Text(alarm.title, style: Theme.of(context).textTheme.titleMedium),
            const SizedBox(height: 3),
            Text(
              '${alarm.host} · ${alarm.service}',
              style: const TextStyle(color: muted),
            ),
            const SizedBox(height: 10),
            Text(switch (alarm.kind) {
              LocalAlarmKind.local => 'Kritischer IT-Alarm der Zentrale.',
              LocalAlarmKind.localNotice => 'IT-Hinweis der Zentrale.',
              LocalAlarmKind.rejected => 'GroupAlarm hat den Alarm abgelehnt.',
              LocalAlarmKind.unconfirmed =>
                'Annahme durch GroupAlarm unklar. Eine doppelte Meldung ist möglich.',
              LocalAlarmKind.test || LocalAlarmKind.criticalTest =>
                'Test der lokalen Benachrichtigung. Kein Einsatz und kein Versand über GroupAlarm.',
            }, style: Theme.of(context).textTheme.bodySmall),
            const SizedBox(height: 5),
            SelectableText(
              'Vorgang ${alarm.id}',
              style: const TextStyle(color: muted, fontSize: 12),
            ),
          ],
        ),
      ),
    );
  }
}
