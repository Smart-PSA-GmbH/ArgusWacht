// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:convert';
import 'dart:io';
import 'package:flutter/material.dart';

import 'central_api.dart';
import 'design.dart';
import 'receiver.dart';

class ConfirmStation extends StatefulWidget {
  const ConfirmStation(this.invitation, {super.key});
  final Invitation invitation;
  @override
  State<ConfirmStation> createState() => _ConfirmStationState();
}

class _ConfirmStationState extends State<ConfirmStation> {
  final wifi = TextEditingController();
  String? error;
  @override
  void dispose() {
    wifi.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final invite = widget.invitation;
    return SafeArea(
      child: SingleChildScrollView(
        padding: EdgeInsets.fromLTRB(
          24,
          16,
          24,
          24 + MediaQuery.viewInsetsOf(context).bottom,
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              'Zentrale bestätigen',
              style: Theme.of(context).textTheme.headlineSmall,
            ),
            const SizedBox(height: 12),
            _StationIdentity(address: invite.url, pin: invite.pin),
            if (Platform.isIOS) ...[
              const SizedBox(height: 20),
              TextField(
                controller: wifi,
                autocorrect: false,
                enableSuggestions: false,
                decoration: InputDecoration(
                  labelText: 'Name des WLANs (SSID)',
                  border: const OutlineInputBorder(),
                  errorText: error,
                  helperText:
                      'Für den Empfang im Hintergrund mit Apple-Freigabe. Im Vordergrund optional.',
                  helperMaxLines: 4,
                ),
              ),
            ],
            const SizedBox(height: 20),
            FilledButton(
              onPressed: () {
                if (utf8.encode(wifi.text).length > 32) {
                  setState(() => error = 'WLAN-Name ist zu lang.');
                  return;
                }
                Navigator.pop(context, wifi.text);
              },
              child: const Text('Mit Zentrale koppeln'),
            ),
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('Abbrechen'),
            ),
          ],
        ),
      ),
    );
  }
}

typedef LoginInput = ({String name, String ssid});

class ConfirmLogin extends StatefulWidget {
  const ConfirmLogin(this.station);
  final Station? station;
  @override
  State<ConfirmLogin> createState() => _ConfirmLoginState();
}

class _ConfirmLoginState extends State<ConfirmLogin> {
  final name = TextEditingController(
    text: Platform.isIOS ? 'iPhone' : 'Android',
  );
  final wifi = TextEditingController();
  String? wifiError;
  @override
  void dispose() {
    wifi.dispose();
    name.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => SafeArea(
    child: SingleChildScrollView(
      padding: EdgeInsets.fromLTRB(
        20,
        8,
        20,
        20 + MediaQuery.viewInsetsOf(context).bottom,
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            widget.station == null
                ? 'Alarmempfang einrichten'
                : 'Persönlich anmelden',
            style: Theme.of(context).textTheme.headlineSmall,
          ),
          const SizedBox(height: 12),
          if (widget.station case final station?) ...[
            _StationIdentity(address: station.origin.origin, pin: station.pin),
            const SizedBox(height: 18),
            TextField(
              controller: name,
              maxLength: 64,
              autocorrect: false,
              enableSuggestions: false,
              onChanged: (_) => setState(() {}),
              decoration: const InputDecoration(
                labelText: 'Gerätename',
                border: OutlineInputBorder(),
              ),
            ),
          ],
          const Text(
            'Erlaube Mitteilungen für den lokalen Alarmempfang. Eine bestehende Kopplung bleibt erhalten.',
          ),
          const SizedBox(height: 12),
          if (Platform.isIOS)
            TextField(
              controller: wifi,
              autocorrect: false,
              enableSuggestions: false,
              decoration: InputDecoration(
                labelText: 'Name des WLANs (SSID)',
                border: const OutlineInputBorder(),
                helperText:
                    'Für Local Push im Hintergrund. Im Vordergrund optional.',
                helperMaxLines: 3,
                errorText: wifiError,
              ),
            ),
          const SizedBox(height: 12),
          FilledButton(
            onPressed: name.text.trim().isEmpty
                ? null
                : () {
                    if (utf8.encode(wifi.text).length > 32) {
                      setState(() => wifiError = 'WLAN-Name ist zu lang.');
                      return;
                    }
                    Navigator.pop(context, (
                      name: name.text.trim(),
                      ssid: wifi.text,
                    ));
                  },
            child: Text(
              widget.station == null ? 'Alarmempfang starten' : 'Anmelden',
            ),
          ),
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('Abbrechen'),
          ),
        ],
      ),
    ),
  );
}

class _StationIdentity extends StatelessWidget {
  const _StationIdentity({required this.address, required this.pin});
  final String address, pin;

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      const Text(
        'Vergleiche Adresse und Fingerabdruck mit der Anzeige in deiner Webzentrale. Verwende nur deinen eigenen QR-Code.',
        style: TextStyle(color: muted),
      ),
      const SizedBox(height: 14),
      Surface(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                const Icon(Icons.lock_outline_rounded, color: blue, size: 20),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    address,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
              ],
            ),
            const Divider(height: 24),
            const Text(
              'Zertifikat · SHA-256',
              style: TextStyle(
                color: muted,
                fontSize: 13,
                fontWeight: FontWeight.w600,
              ),
            ),
            const SizedBox(height: 6),
            Text(
              pin,
              style: const TextStyle(
                fontFamily: 'monospace',
                fontSize: 13,
                height: 1.55,
                color: ink,
              ),
            ),
          ],
        ),
      ),
    ],
  );
}
