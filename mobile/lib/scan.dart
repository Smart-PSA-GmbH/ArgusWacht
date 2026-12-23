// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:convert';
import 'dart:io';
import 'package:flutter/material.dart';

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
      child: Padding(
        padding: EdgeInsets.fromLTRB(
          24,
          16,
          24,
          24 + MediaQuery.viewInsetsOf(context).bottom,
        ),
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(
                'Zentrale bestätigen',
                style: Theme.of(context).textTheme.headlineSmall,
              ),
              const SizedBox(height: 12),
              Text(
                invite.url,
                style: const TextStyle(
                  fontWeight: FontWeight.w700,
                  fontSize: 17,
                ),
              ),
              const SizedBox(height: 8),
              const Text(
                'Kopple nur Geräte mit der eigenen Zentrale. Prüfe, ob die Adresse mit der Weboberfläche übereinstimmt.',
              ),
              const SizedBox(height: 12),
              const Text(
                'Zertifikat · SHA-256',
                style: TextStyle(fontWeight: FontWeight.w600),
              ),
              Text(
                invite.pin,
                style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
              ),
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
      ),
    );
  }
}
