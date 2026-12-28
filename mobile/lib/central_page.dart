// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';

import 'central_api.dart';
import 'central_report.dart';
import 'design.dart';
import 'receiver.dart';
import 'receiver_view.dart';
import 'report_view.dart';
import 'scan.dart';

enum _Panel { report, receiver, menu }

class CentralPage extends StatefulWidget {
  const CentralPage(
    this.receiver, {
    super.key,
    this.invitation,
    this.api = const CentralApi(),
  });
  final Receiver receiver;
  final PersonalInvitation? invitation;
  final CentralApi api;

  @override
  State<CentralPage> createState() => _CentralPageState();
}

class _CentralPageState extends State<CentralPage> with WidgetsBindingObserver {
  PersonalLogin? _login;
  CentralReport? _report;
  Area _area = Area.state;
  _Panel _panel = _Panel.report;
  bool _signedOut = false;
  String? _error;
  DateTime? _time;
  bool _busy = true;
  bool _blocked = false;
  bool _forget = false;
  String? _cleanupId;
  Timer? _expiry;
  String? _alarmNotice;
  bool _paired = false;
  bool _linked = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _restore(widget.invitation);
    });
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _expiry?.cancel();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    final user = _login;
    if (state != AppLifecycleState.resumed || user == null || _busy) return;
    if (user.expired) {
      _end(revoked: true);
    } else if (_panel == _Panel.report && !_blocked && !_forget) {
      _load();
    } else if (_panel == _Panel.menu) {
      _refreshMenu(user);
    }
  }

  Future<void> _refreshMenu(PersonalLogin user) async {
    try {
      final current = await widget.receiver.call('status');
      if (mounted && _login == user && _panel == _Panel.menu && !_busy) {
        setState(() => _receiverState(user, current));
      }
    } catch (_) {
      // Keep the logout warning when the receiver cannot be queried.
    }
  }

  void _start() {
    setState(() {
      _busy = true;
      _error = null;
      _report = null;
      _time = null;
      _forget = false;
    });
  }

  void _failure(Object e) {
    if (!mounted) return;
    setState(() {
      _busy = false;
      _error = e is CentralProblem ? e.message : CentralProblem.network.message;
      _blocked = e == CentralProblem.storage;
    });
  }

  Future<void> _restore([PersonalInvitation? pending]) async {
    _start();
    try {
      final user = await widget.api.restore();
      if (!mounted) return;
      setState(() {
        _login = user;
        _blocked = false;
        _busy = false;
      });
      if (user != null) {
        _cleanupId = null;
        if (pending != null) {
          ScaffoldMessenger.of(context).showSnackBar(
            const SnackBar(
              content: Text(
                'Bereits angemeldet. Melde dich vor einem Kontowechsel ab.',
              ),
            ),
          );
        }
        await _load();
      } else if (pending != null) {
        await _claim(pending);
      }
    } catch (e) {
      _failure(e);
    }
  }

  Future<void> _claim(PersonalInvitation invitation) async {
    final input = await showModalBottomSheet<LoginInput>(
      context: context,
      showDragHandle: true,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (_) => ConfirmLogin(invitation.station),
    );
    if (!mounted || input == null) return;
    _start();
    try {
      final user = await widget.api.claim(invitation, input.name);
      if (!mounted) return;
      setState(() => _login = user);
      await _setupAlarm(input.ssid);
    } catch (e) {
      _failure(e);
    }
  }

  Future<void> _retryAlarm() async {
    String ssid = '';
    if (Platform.isIOS) {
      final input = await showModalBottomSheet<LoginInput>(
        context: context,
        showDragHandle: true,
        isScrollControlled: true,
        useSafeArea: true,
        builder: (_) => const ConfirmLogin(null),
      );
      if (!mounted || input == null || _login == null || _busy) return;
      ssid = input.ssid;
    }
    await _setupAlarm(ssid);
  }

  void _receiverState(PersonalLogin user, ReceiverStatus current) {
    final wasPaired = _paired;
    _paired = current.paired;
    _linked =
        _paired && user.deviceId != null && current.deviceId == user.deviceId;
    if (_paired) {
      _alarmNotice = current.linkedElsewhere(user.deviceId)
          ? 'Der lokale Empfänger gehört zu einer anderen Anmeldung. Prüfe die Kopplung unter „Empfang“.'
          : !_linked
          ? 'Eine eigenständige Alarmkopplung ist bereits eingerichtet. Sie bleibt unverändert.'
          : !current.enabled
          ? 'Der lokale Alarmempfang ist pausiert. Unter „Empfang“ kannst du ihn fortsetzen.'
          : !current.notifications
          ? 'Alarmempfang gekoppelt. Erlaube Mitteilungen in den Systemeinstellungen.'
          : !current.connected
          ? 'Alarmempfang gekoppelt. Zurzeit besteht keine Verbindung zum lokalen Alarmdienst.'
          : !current.normalNotifications || !current.criticalNotifications
          ? 'Alarmempfang gekoppelt. Prüfe die gesperrten Mitteilungen unter „Empfang“.'
          : null;
    } else if (wasPaired) {
      _alarmNotice = null;
    }
  }

  Future<void> _setupAlarm(String ssid) async {
    final user = _login;
    if (user == null) return;
    _start();
    _expiry?.cancel();
    try {
      if (user.expired) throw CentralProblem.revoked;
      final current = await widget.receiver.call('status');
      if (!mounted) return;
      _receiverState(user, current);
      // A standalone alarm receiver must never be replaced by an app login.
      if (!_paired) {
        final ticket = await widget.api.alarm(user);
        if (!mounted) return;
        if (user.expired) throw CentralProblem.revoked;
        if (ticket.status == AlarmStatus.ready) {
          final paired = await widget.receiver.call('pair', {
            ...ticket.invitation!.claim(ssid),
            'deviceId': ticket.deviceId,
          });
          _receiverState(user, paired);
          if (!paired.paired) {
            _alarmNotice = 'Die Kopplung konnte nicht bestätigt werden.';
          }
        } else {
          _alarmNotice = switch (ticket.status) {
            AlarmStatus.disabled =>
              'Der Empfang ist in der Zentrale ausgeschaltet. Aktiviere ihn unter „Benachrichtigung → Lokale Alarmierung per App“.',
            AlarmStatus.forbidden =>
              'Für den lokalen Alarmempfang braucht dein Konto Administratorrechte.',
            AlarmStatus.full =>
              'Die maximale Anzahl von Alarmempfängern ist erreicht.',
            AlarmStatus.paired =>
              'Die Zentrale kennt dieses Gerät bereits. Entferne unter „Benachrichtigung → Lokale Alarmierung per App“ den Alarmempfänger „app-${ticket.deviceId.substring(0, 10).toLowerCase()}“ und richte den Empfang hier erneut ein.',
            AlarmStatus.unavailable || AlarmStatus.ready =>
              'Der lokale Alarmdienst ist gerade nicht verfügbar.',
          };
        }
      }
    } on CentralProblem catch (e) {
      if (e == CentralProblem.revoked) {
        await _end(revoked: true);
        return;
      }
      _alarmNotice = 'Alarmempfang nicht eingerichtet. ${e.message}';
    } catch (_) {
      _alarmNotice =
          'Alarmempfang nicht eingerichtet. Prüfe WLAN und Mitteilungsrechte und versuche es erneut.';
    }
    if (mounted) await _load();
  }

  Future<void> _load([Area? area]) async {
    final user = _login;
    if (user == null) return;
    _start();
    _expiry?.cancel();
    if (area != null) setState(() => _area = area);
    try {
      if (user.expired) throw CentralProblem.revoked;
      final snapshot = await widget.api.read(user, _area);
      if (!mounted) return;
      if (user.expired) throw CentralProblem.revoked;
      final report = CentralReport.from(_area, snapshot);
      try {
        _receiverState(user, await widget.receiver.call('status'));
      } catch (_) {
        _alarmNotice = 'Der lokale Empfangsstatus ist nicht verfügbar.';
      }
      if (!mounted) return;
      setState(() {
        _report = report;
        _time = DateTime.now();
        _busy = false;
      });
    } catch (e) {
      if (e == CentralProblem.revoked) {
        await _end(revoked: true);
      } else {
        _failure(e);
      }
    } finally {
      if (mounted && _login != null) {
        _expiry = Timer(user.expires.difference(DateTime.now()), () {
          if (mounted && !_busy) _end(revoked: true);
        });
      }
    }
  }

  Future<void> _end({bool revoked = false, bool local = false}) async {
    if (!mounted) return;
    _start();
    try {
      _cleanupId = _login?.deviceId ?? _cleanupId;
      final id = _cleanupId;
      if (revoked || local) {
        await widget.api.clear();
      } else {
        await widget.api.logout(_login!);
      }
      String? cleanup;
      if (id != null) {
        try {
          // Native code compares the ID again while holding the receiver lock.
          await widget.receiver.call('forgetLinked', {'deviceId': id});
        } catch (_) {
          cleanup =
              'Prüfe unter „Empfang“, ob der zugehörige Alarmempfang beendet wurde.';
        }
      }
      if (!mounted) return;
      _expiry?.cancel();
      setState(() {
        _alarmNotice = null;
        _cleanupId = null;
        _paired = _linked = false;
        _area = Area.state;
        _panel = _Panel.report;
        _signedOut = true;
        _login = null;
        _blocked = false;
        _busy = false;
        if (revoked) _error = CentralProblem.revoked.message;
        if (cleanup != null) {
          _error = [_error, cleanup].whereType<String>().join(' ');
        }
      });
    } catch (e) {
      if (!mounted) return;
      _failure(e);
      setState(() {
        if (_blocked) {
          _login = null;
        } else {
          _forget = true;
          _error =
              'Abmeldung nicht bestätigt. Bitte erneut versuchen oder den Zugang in der Zentrale widerrufen.';
        }
      });
    }
  }

  Future<void> _remove() async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        scrollable: true,
        title: const Text('Nur auf diesem Gerät löschen?'),
        content: const Text(
          'Der Zugang kann in der Zentrale noch gültig sein. Widerrufe ihn dort zusätzlich. Auch die mit dieser Anmeldung verknüpfte Alarmkopplung wird lokal entfernt. Eigenständige Kopplungen bleiben erhalten.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Abbrechen'),
          ),
          TextButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Lokal löschen'),
          ),
        ],
      ),
    );
    if (ok == true && mounted) await _end(local: true);
  }

  bool get _inMore => _area == Area.learning || _area == Area.providers;

  int get _index => switch (_panel) {
    _Panel.receiver => 3,
    _Panel.menu => 4,
    _Panel.report => switch (_area) {
      Area.state => 0,
      Area.incidents => 1,
      Area.spectrum => 2,
      Area.learning || Area.providers => 4,
    },
  };

  void _goTo(int index) {
    if (_busy || _blocked || _login == null) return;
    if (index == _index && !(_panel == _Panel.report && _inMore)) return;
    if (index < 3) {
      _openReport(const [Area.state, Area.incidents, Area.spectrum][index]);
      return;
    }
    setState(() {
      _panel = index == 3 ? _Panel.receiver : _Panel.menu;
      _report = null;
      _time = null;
      if (!_forget) _error = null;
    });
    if (_panel == _Panel.menu) _refreshMenu(_login!);
  }

  void _openReport(Area area) {
    if (_busy || _blocked || _login == null) return;
    setState(() => _panel = _Panel.report);
    _load(area);
  }

  Widget _navigation() => DecoratedBox(
    decoration: const BoxDecoration(
      border: Border(top: BorderSide(color: line)),
    ),
    child: NavigationBar(
      selectedIndex: _index,
      onDestinationSelected: _busy || _blocked ? null : _goTo,
      destinations: const [
        NavigationDestination(
          icon: Icon(Icons.dns_outlined),
          selectedIcon: Icon(Icons.dns_rounded),
          label: 'Server',
        ),
        NavigationDestination(
          icon: Icon(Icons.shield_outlined),
          selectedIcon: Icon(Icons.shield_rounded),
          label: 'Vorfälle',
        ),
        NavigationDestination(icon: Icon(Icons.sensors_rounded), label: 'Funk'),
        NavigationDestination(
          icon: Icon(Icons.notifications_none_rounded),
          selectedIcon: Icon(Icons.notifications_rounded),
          label: 'Empfang',
        ),
        NavigationDestination(
          icon: Icon(Icons.more_horiz_rounded),
          label: 'Mehr',
        ),
      ],
    ),
  );

  Widget _problem() => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Notice(_error!, tone: Tone.danger),
      if (_blocked || _login != null && !_forget) ...[
        const SizedBox(height: 12),
        OutlinedButton.icon(
          onPressed: _busy ? null : () => _blocked ? _restore() : _load(),
          icon: const Icon(Icons.refresh_rounded),
          label: const Text('Erneut versuchen'),
        ),
      ],
      if (_forget || _blocked)
        TextButton(
          onPressed: _busy ? null : _remove,
          child: const Text('Zugang lokal entfernen'),
        ),
    ],
  );

  Widget _setup(PersonalLogin user, {bool receiver = false}) {
    final delivery = _report?.delivery;
    if (!receiver &&
        _alarmNotice == null &&
        (_linked || user.role == 'viewer')) {
      return Surface(
        padding: EdgeInsets.zero,
        child: ListTile(
          leading: const StatusIcon(Icons.notifications_outlined),
          title: Text(
            delivery ?? 'Alarmempfang gekoppelt',
            style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700),
          ),
          subtitle: delivery == null
              ? null
              : Text(
                  _linked
                      ? 'Alarmempfang gekoppelt'
                      : 'Versandweg der Zentrale',
                ),
          trailing: const Icon(Icons.chevron_right_rounded),
          onTap: () => _goTo(3),
        ),
      );
    }
    final viewer = user.role == 'viewer';
    final message = receiver && _paired ? null : _alarmNotice;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (!receiver && delivery != null) ...[
          SectionLabel('Benachrichtigung', hint: delivery),
          const SizedBox(height: 8),
        ],
        Notice(
          message ??
              (viewer
                  ? 'Mit Leserechten kannst du alle Berichte ansehen. Für den lokalen Alarmempfang sind Administratorrechte erforderlich.'
                  : 'Dieses Gerät empfängt noch keine lokalen Alarme.'),
          tone: _paired && !_linked || viewer ? Tone.info : Tone.warning,
        ),
        if ((receiver || !_paired) && !viewer) ...[
          const SizedBox(height: 10),
          OutlinedButton.icon(
            onPressed: _busy ? null : _retryAlarm,
            icon: const Icon(Icons.notifications_active_outlined),
            label: const Text('Alarmempfang einrichten'),
          ),
        ],
      ],
    );
  }

  Widget _guest() {
    if (_busy) return const Center(child: CircularProgressIndicator());
    if (_signedOut || _error != null && !_blocked) {
      return ListView(
        padding: const EdgeInsets.all(20),
        children: [
          PageHeading(_signedOut ? 'Abgemeldet' : 'Anmeldung fehlgeschlagen'),
          const SizedBox(height: 16),
          if (_error != null)
            _problem()
          else
            const Text(
              'Du bist nicht mehr mit deinem Benutzerkonto angemeldet.',
            ),
          const SizedBox(height: 16),
          FilledButton(
            onPressed: () => setState(() {
              _signedOut = false;
              _error = null;
            }),
            child: const Text('Zur Startseite'),
          ),
        ],
      );
    }
    return ReceiverView(
      widget.receiver,
      onInvitation: _restore,
      sessionProblem: _error != null ? _problem() : null,
    );
  }

  Widget _menu(PersonalLogin user) {
    const roles = {
      'viewer': 'Nur lesen',
      'admin': 'Administrator',
      'owner': 'Owner',
    };
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 20, 16, 24),
      children: [
        const PageHeading('Mehr'),
        const SizedBox(height: 18),
        Surface(
          padding: EdgeInsets.zero,
          child: Column(
            children: [
              for (final area in [Area.learning, Area.providers]) ...[
                if (area == Area.providers) const Divider(indent: 66),
                ListTile(
                  contentPadding: const EdgeInsets.symmetric(
                    horizontal: 14,
                    vertical: 5,
                  ),
                  leading: StatusIcon(
                    area == Area.learning
                        ? Icons.psychology_outlined
                        : Icons.cloud_outlined,
                  ),
                  title: Text(
                    area.label,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                  subtitle: Text(
                    area == Area.learning
                        ? 'Lokale Verhaltensanalyse'
                        : 'Status externer Dienste',
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                  trailing: const Icon(
                    Icons.chevron_right_rounded,
                    color: muted,
                  ),
                  onTap: _busy ? null : () => _openReport(area),
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: 24),
        const SectionLabel('Mein Konto'),
        const SizedBox(height: 10),
        Surface(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  const StatusIcon(Icons.person_outline_rounded),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          '${user.username} · ${roles[user.role]}',
                          style: Theme.of(context).textTheme.titleMedium,
                        ),
                        Text(
                          user.station.origin.authority,
                          style: Theme.of(context).textTheme.bodySmall,
                        ),
                      ],
                    ),
                  ),
                ],
              ),
              const Divider(height: 28),
              Text(
                'Gültig bis ${localTime(user.expires)}',
                style: Theme.of(context).textTheme.bodySmall,
              ),
              if (_linked)
                const Padding(
                  padding: EdgeInsets.only(top: 10),
                  child: Text(
                    'Abmelden beendet auch den verknüpften Alarmempfang.',
                    style: TextStyle(color: muted),
                  ),
                ),
              const SizedBox(height: 14),
              OutlinedButton.icon(
                onPressed: _busy ? null : () => _end(),
                label: const Text('Abmelden'),
                icon: const Icon(Icons.logout_rounded),
                style: OutlinedButton.styleFrom(foregroundColor: red),
              ),
            ],
          ),
        ),
        if (_error != null) ...[const SizedBox(height: 12), _problem()],
        if (_busy) const LinearProgressIndicator(),
        const SizedBox(height: 24),
        const Text(
          '© 2026 Smart PSA GmbH',
          textAlign: TextAlign.center,
          style: TextStyle(color: muted, fontSize: 12),
        ),
      ],
    );
  }

  Widget _dashboard(PersonalLogin user) {
    final report = _report;
    final title = switch (_area) {
      Area.state => 'Übersicht',
      Area.incidents => 'Sicherheitsvorfälle',
      Area.spectrum => 'Funkspektrum',
      Area.learning => 'Lernen',
      Area.providers => 'Anbieterstatus',
    };
    return RefreshIndicator(
      onRefresh: () async {
        if (!_busy && !_blocked) await _load();
      },
      child: ListView(
        key: ValueKey(_area),
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 20, 16, 24),
        children: [
          if (_inMore)
            Align(
              alignment: Alignment.centerLeft,
              child: TextButton.icon(
                icon: const Icon(Icons.arrow_back_rounded),
                onPressed: _busy ? null : () => _goTo(4),
                label: const Text('Zurück zum Menü'),
              ),
            ),
          PageHeading(
            title,
            subtitle: [
              user.station.origin.host,
              if (_time != null) 'Stand ${localTime(_time)}',
            ].join(' · '),
          ),
          const SizedBox(height: 18),
          if (_busy) const LinearProgressIndicator(),
          if (_error != null) _problem(),
          if (!_busy && report != null)
            ReportView(
              area: _area,
              report: report,
              afterMetrics:
                  _area == Area.state &&
                      (_alarmNotice != null ||
                          _linked ||
                          user.role != 'viewer' ||
                          report.delivery != null)
                  ? _setup(user)
                  : null,
            ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final user = _login;
    final reportOpen = user != null && _panel == _Panel.report;
    return PopScope(
      canPop: !_busy && (user == null || _index == 0),
      onPopInvokedWithResult: (popped, result) {
        if (!popped && !_busy && user != null) {
          _goTo(_panel == _Panel.report && _inMore ? 4 : 0);
        }
      },
      child: Scaffold(
        appBar: BrandBar(
          actions: [
            if (reportOpen)
              IconButton(
                tooltip: 'Aktualisieren',
                onPressed: _busy || _blocked ? null : _load,
                icon: const Icon(Icons.refresh_rounded),
              ),
            if (user != null && _panel != _Panel.menu)
              IconButton(
                tooltip: 'Mein Konto',
                onPressed: _busy || _blocked ? null : () => _goTo(4),
                icon: const Icon(Icons.account_circle_outlined),
              ),
          ],
        ),
        bottomNavigationBar: user == null ? null : _navigation(),
        body: ScreenBody(
          child: user == null
              ? _guest()
              : switch (_panel) {
                  _Panel.report => _dashboard(user),
                  _Panel.menu => _menu(user),
                  _Panel.receiver => ReceiverView(
                    widget.receiver,
                    deviceId: user.deviceId,
                    onStatus: (current) {
                      if (!_busy &&
                          _login == user &&
                          _panel == _Panel.receiver) {
                        _receiverState(user, current);
                      }
                    },
                    setup: _setup(user, receiver: true),
                    sessionProblem: _error != null
                        ? _problem()
                        : _busy
                        ? const LinearProgressIndicator()
                        : null,
                  ),
                },
        ),
      ),
    );
  }
}
