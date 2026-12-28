// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'package:flutter/material.dart';

import 'central_page.dart';
import 'design.dart';
import 'receiver.dart';

export 'receiver_view.dart' show AlarmTile;

void main() => runApp(const ArgusWacht());

class ArgusWacht extends StatelessWidget {
  const ArgusWacht({super.key, this.receiver = const Receiver()});
  final Receiver receiver;

  @override
  Widget build(BuildContext context) => MaterialApp(
    title: 'ArgusWacht',
    debugShowCheckedModeBanner: false,
    theme: argusTheme(),
    home: CentralPage(receiver),
  );
}
