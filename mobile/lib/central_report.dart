// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'central_api.dart';

String localTime(Object? raw) {
  final date = raw is DateTime
      ? raw
      : raw is String
      ? DateTime.tryParse(raw)
      : null;
  if (date == null || date.year < 2) return '–';
  final t = date.toLocal();
  String pad(int n) => n.toString().padLeft(2, '0');
  return '${pad(t.day)}.${pad(t.month)}.${t.year} · ${pad(t.hour)}:${pad(t.minute)}:${pad(t.second)}';
}

extension on Json {
  String field(String key, [String fallback = '–']) {
    final value = this[key];
    return value is String && value.trim().isNotEmpty ? value.trim() : fallback;
  }

  Json object(String key) => this[key] is Json ? this[key] as Json : {};
  List<Json> rows(String key) {
    final value = this[key];
    if (!containsKey(key) || value != null && value is! List) {
      throw CentralProblem.response;
    }
    if (value == null) return [];
    final rows = (value as List).whereType<Json>().toList();
    if (rows.length != value.length) throw CentralProblem.response;
    return rows;
  }
}

const _states = {
  'operational': 'In Betrieb',
  'degraded': 'Eingeschränkt',
  'outage': 'Ausfall gemeldet',
  'maintenance': 'Wartung',
  'recovered': 'Wieder in Betrieb',
  'online': 'Online',
  'partial': 'Teilweise',
  'waiting': 'Wartet',
  'missing': 'Fehlt',
  'offline': 'Offline',
  'disabled': 'Aus',
  'error': 'Fehler',
  'connecting': 'Verbindet',
  'demo': 'Demo',
  'low': 'Gering',
  'medium': 'Mittel',
  'high': 'Hoch',
  'critical': 'Kritisch',
  'learning': 'Lernphase',
  'clear': 'Unauffällig',
  'pending': 'In Prüfung',
  'warning': 'Warnung',
  'escalated': 'Eskalation',
};

class ReportItem {
  const ReportItem(
    this.name,
    this.state,
    this.preview, {
    this.code = '',
    this.more = '',
    this.progress,
    this.alert = false,
  });
  final String name, state, code, preview, more;
  final double? progress;
  final bool alert;

  String get detail =>
      [if (preview.isNotEmpty) preview, if (more.isNotEmpty) more].join('\n');
}

typedef ReportMetric = ({String label, int? value});

int? _count(Object? value) => value is int && value >= 0 ? value : null;

int? _pendingProposals(List<Json> hosts) {
  var count = 0;
  for (final host in hosts) {
    final pending = _count(host['pending']);
    if (pending == null) return null;
    count += pending;
  }
  return count;
}

// Keep only the display fields needed on this screen. No raw API snapshot is
// written to the device or shown in the event of an error.
class CentralReport {
  const CentralReport(
    this.summary,
    this.items, {
    this.metrics = const [],
    this.delivery,
  });
  final String? delivery;
  final List<ReportMetric> metrics;
  final String summary;
  final List<ReportItem> items;

  factory CentralReport.from(Area area, Json data) {
    switch (area) {
      case Area.state:
        final hosts = data.rows('hosts');
        final outages = data.rows('outages');
        final inventory = data.object('inventory').object('hosts');
        final config = data.object('config');
        final delivery = config['demo'] == true
            ? 'Demo · Kein Versand'
            : switch (config['delivery_mode']) {
                'app' =>
                  data['local_notifications'] == 'off'
                      ? 'Versand aus'
                      : 'Nur App',
                'fallback' => 'GroupAlarm mit App als Backup',
                'both' => 'App + GroupAlarm',
                'groupalarm' => 'Nur GroupAlarm',
                _ => null,
              };
        final items = <ReportItem>[];
        for (final outage in outages) {
          items.add(
            ReportItem(
              outage.field('host'),
              outage['escalated'] == true ? 'Eskalation' : 'Ausfall',
              "${outage.field('service')} · Seit ${localTime(outage['since'])}",
              code: outage['escalated'] == true ? 'escalated' : 'outage',
              alert: true,
            ),
          );
        }
        for (final host in hosts) {
          final name = host.field('name');
          final status = inventory.object(name).field('status', 'waiting');
          final connection = host.object('connection').field('state');
          final code = ['error', 'connecting'].contains(connection)
              ? connection
              : status;
          final services = host['services'];
          final sources = services is List
              ? services.whereType<String>().join(', ')
              : '';
          items.add(
            ReportItem(
              host.field('display_name', name),
              _states[code] ?? 'Unbekannt',
              [
                if (name != host.field('display_name', name)) name,
                if (sources.isNotEmpty) sources,
              ].join(' · '),
              code: code,
              alert: ['offline', 'error', 'partial'].contains(code),
            ),
          );
        }
        return CentralReport(
          '${hosts.length} Server · ${outages.length} gemeldete Ausfälle',
          items,
          delivery: delivery,
          metrics: [
            (label: 'Server gesamt', value: hosts.length),
            (label: 'Ausfälle', value: outages.length),
          ],
        );
      case Area.incidents:
        if (data['available'] == false) throw CentralProblem.unavailable;
        final events = data.rows('items');
        final rows = <ReportItem>[];
        for (final event in events) {
          final risk = event.field('risk');
          final score = event.object('analysis')['score'];
          final country = event.field('ip_country', '');
          final network = [
            event.field('ip_network', ''),
            if (event['ip_asn'] is int) 'AS${event['ip_asn']}',
            event.field('ip_prefix', ''),
          ].where((part) => part.isNotEmpty).join(' · ');
          final preview = [
            [
              event.field('host'),
              event.field('service'),
            ].where((field) => field != '–').join(' · '),
            localTime(event['at']),
          ].where((field) => field.isNotEmpty && field != '–').join('\n');
          final details = [
            if (score is num) '$score von 100 Risikopunkten',
            if (event.field('ip', '').isNotEmpty) 'Quell-IP · ${event['ip']}',
            if (RegExp(r'^[A-Z]{2}$').hasMatch(country))
              country == 'DE'
                  ? 'IP-Land · Deutschland'
                  : 'IP-Land · $country · Ausland',
            if (event['ip_country_current'] == true)
              'Nachträgliche Zuordnung ohne Neubewertung',
            if (network.isNotEmpty) 'Aktuelles Netz · $network',
            if (event['suppressed'] == true) 'Wiederholung unterdrückt',
          ];
          const receipts = {
            'pending': 'Ungeklärt',
            'accepted': 'Angenommen',
            'preview': 'Vorschau',
            'rejected': 'Abgelehnt',
          };
          for (final entry in const {
            'messenger': 'GroupAlarm · Messenger',
            'alarm': 'GroupAlarm · Alarm',
          }.entries) {
            final status = receipts[event[entry.key]];
            if (status != null) details.add('${entry.value} · $status');
          }
          const localReceipts = {
            'queued': 'Für die App bereitgestellt',
            'failed': 'Bereitstellung fehlgeschlagen',
            'no_devices': 'Kein Gerät verfügbar',
          };
          final local = localReceipts[event['local_alarm']];
          if (local != null) details.add('Lokale Benachrichtigung · $local');
          rows.add(
            ReportItem(
              event.field('reason', event.field('action')),
              _states[risk] ?? 'Unbekannt',
              preview,
              code: risk,
              more: details.join('\n'),
              alert: ['critical', 'high'].contains(risk),
            ),
          );
        }
        return CentralReport(
          "Letzte Warnungen und Vorfälle · Versand offen für ${data['pending'] ?? '–'}",
          rows,
          metrics: [
            (label: 'Einträge', value: events.length),
            (label: 'Versand offen', value: _count(data['pending'])),
          ],
        );
      case Area.learning:
        final hosts = data.rows('hosts');
        return CentralReport(
          "Ereignismodell · ${data.field('model', 'Keines aktiv')}",
          [
            for (final h in hosts)
              ReportItem(
                h.field('name'),
                "${_count(h['days']) ?? '–'}/30 Tage",
                "${_count(h['pending']) ?? '–'} ${h['pending'] == 1 ? 'Vorschlag' : 'Vorschläge'} · ${_count(h['approved']) ?? '–'} bestätigt",
                code: 'learning',
                progress: switch (_count(h['days'])) {
                  final days? => days.clamp(0, 30) / 30,
                  null => null,
                },
              ),
          ],
          metrics: [
            (label: 'Server gesamt', value: hosts.length),
            (label: 'Vorschläge', value: _pendingProposals(hosts)),
          ],
        );
      case Area.spectrum:
        final bands = data.rows('bands');
        final enabled = bands.where((b) => b['enabled'] == true).length;
        final rows = <ReportItem>[];
        const signals = {
          'loss': 'Erwarteter Träger fehlt',
          'rise': 'Ungewöhnlicher Pegelanstieg',
          'busy': 'Anhaltende Belegung',
        };
        for (final band in bands) {
          final reading = band.object('reading');
          final code = band['enabled'] == true
              ? reading.field('status')
              : 'disabled';
          final state = code == 'offline'
              ? 'Messausfall'
              : code == 'disabled'
              ? 'Pausiert'
              : _states[code] ?? 'Unbekannt';
          final hz = reading['frequency_hz'], dbm = reading['peak_dbm'];
          final signal = signals[reading['kind']];
          final active = ['pending', 'warning', 'escalated'].contains(code);
          final details = [
            if (active && signal != null)
              "$signal · ${_count(reading['seconds']) ?? '–'} s",
            if (code == 'learning')
              "Referenz · ${_count(reading['learned']) ?? '–'}/30 Messungen",
            if ((active || code == 'clear') &&
                hz is num &&
                hz > 0 &&
                dbm is num)
              "${(hz / 1e6).toStringAsFixed(5).replaceFirst('.', ',')} MHz · ${dbm.toStringAsFixed(1).replaceFirst('.', ',')} dBm",
            if (code != 'disabled' &&
                reading['reason'] is String &&
                reading['reason'] != '')
              reading.field('reason'),
            if (band['at'] is String && band['at'] != '')
              "Messung · ${localTime(band['at'])}",
            "Warnung ab ${band['warn_seconds'] ?? '–'} s · Alarm ab ${band['alarm_seconds'] ?? '–'} s",
          ];
          rows.add(
            ReportItem(
              band.field('name'),
              state,
              details.first,
              code: code,
              more: details.skip(1).join('\n'),
              alert: ['warning', 'escalated', 'offline'].contains(code),
            ),
          );
        }
        return CentralReport(
          '$enabled aktive Frequenzbänder',
          rows,
          metrics: [
            (label: 'Funkbänder', value: bands.length),
            (label: 'Aktiviert', value: enabled),
          ],
        );
      case Area.providers:
        final providers = data.rows('providers');
        final enabled = providers.where((p) => p['enabled'] == true).toList();
        return CentralReport(
          '${enabled.length} von ${providers.length} Anbietern überwacht',
          [
            for (final p in enabled)
              ReportItem(
                p.field('name'),
                p['failed'] == true
                    ? 'Abruf fehlgeschlagen'
                    : _states[p['status']] ?? 'Unbekannt',
                "Letzte Prüfung · ${localTime(p['checked_at'])}",
                code: p['failed'] == true ? 'error' : p.field('status'),
                alert:
                    p['failed'] == true ||
                    ['degraded', 'outage'].contains(p['status']),
              ),
          ],
          metrics: [
            (label: 'Anbieter gesamt', value: providers.length),
            (label: 'Überwacht', value: enabled.length),
          ],
        );
    }
  }
}
