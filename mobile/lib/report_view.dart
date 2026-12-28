// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'package:flutter/material.dart';

import 'central_api.dart';
import 'central_report.dart';
import 'design.dart';

class ReportView extends StatelessWidget {
  const ReportView({
    super.key,
    required this.area,
    required this.report,
    this.afterMetrics,
  });

  final Area area;
  final CentralReport report;
  final Widget? afterMetrics;

  @override
  Widget build(BuildContext context) {
    final (label, icon, secondIcon) = switch (area) {
      Area.state => (
        'Server und Ausfälle',
        Icons.dns_outlined,
        Icons.report_problem_outlined,
      ),
      Area.incidents => (
        'Letzte Vorfälle',
        Icons.shield_outlined,
        Icons.schedule_send_outlined,
      ),
      Area.learning => (
        'Lernfortschritt',
        Icons.dns_outlined,
        Icons.lightbulb_outline,
      ),
      Area.spectrum => (
        'Frequenzbänder',
        Icons.graphic_eq_rounded,
        Icons.sensors_rounded,
      ),
      Area.providers => (
        'Überwachte Anbieter',
        Icons.cloud_outlined,
        Icons.radar_rounded,
      ),
    };
    final metrics = report.metrics;
    final items = report.items;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (metrics.length == 2) ...[
          Surface(
            padding: const EdgeInsets.symmetric(vertical: 16),
            child: Row(
              children: [
                Expanded(child: _Metric(metrics.first, icon, Tone.info)),
                const SizedBox(
                  height: 52,
                  child: VerticalDivider(width: 1, color: line),
                ),
                Expanded(
                  child: _Metric(
                    metrics.last,
                    secondIcon,
                    (metrics.last.value ?? 0) > 0
                        ? switch (area) {
                            Area.state => Tone.danger,
                            Area.incidents => Tone.warning,
                            _ => Tone.info,
                          }
                        : Tone.neutral,
                  ),
                ),
              ],
            ),
          ),
          if (afterMetrics != null) ...[
            const SizedBox(height: 12),
            afterMetrics!,
          ],
          const SizedBox(height: 22),
        ],
        SectionLabel(label),
        if (area == Area.learning || metrics.isEmpty) ...[
          const SizedBox(height: 4),
          Text(
            report.summary,
            style: const TextStyle(color: muted, fontSize: 14),
          ),
        ],
        const SizedBox(height: 10),
        if (items.isEmpty)
          const Surface(
            child: Text(
              'Keine Einträge in diesem Bereich.',
              style: TextStyle(color: muted),
            ),
          )
        else
          Surface(
            padding: EdgeInsets.zero,
            child: Column(
              children: [
                for (final item in items) ...[
                  if (item != items.first)
                    const Divider(
                      height: 1,
                      indent: 16,
                      endIndent: 16,
                      color: line,
                    ),
                  _ReportRow(key: ObjectKey(item), area: area, item: item),
                ],
              ],
            ),
          ),
      ],
    );
  }
}

class _Metric extends StatelessWidget {
  const _Metric(this.metric, this.icon, this.tone);
  final ReportMetric metric;
  final IconData icon;
  final Tone tone;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(horizontal: 16),
    child: MergeSemantics(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(icon, size: 23, color: tone.color),
              const SizedBox(width: 10),
              Flexible(
                child: FittedBox(
                  fit: BoxFit.scaleDown,
                  child: Text(
                    metric.value?.toString() ?? '–',
                    style: const TextStyle(
                      color: navy,
                      fontSize: 30,
                      height: 1.1,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Text(
            metric.label,
            style: const TextStyle(
              fontSize: 14,
              fontWeight: FontWeight.w500,
              color: muted,
            ),
          ),
        ],
      ),
    ),
  );
}

class _ReportRow extends StatefulWidget {
  const _ReportRow({super.key, required this.area, required this.item});
  final Area area;
  final ReportItem item;

  @override
  State<_ReportRow> createState() => _ReportRowState();
}

class _ReportRowState extends State<_ReportRow> {
  bool expanded = false;

  @override
  Widget build(BuildContext context) {
    final item = widget.item;
    final tone = switch (item.code) {
      'operational' || 'online' || 'recovered' || 'clear' => Tone.good,
      'medium' ||
      'partial' ||
      'pending' ||
      'warning' ||
      'degraded' ||
      'maintenance' => Tone.warning,
      'learning' || 'connecting' || 'low' || 'demo' => Tone.info,
      _ => item.alert ? Tone.danger : Tone.neutral,
    };
    final icon = switch (widget.area) {
      Area.state when item.code == 'outage' || item.code == 'escalated' =>
        Icons.warning_amber_rounded,
      Area.state => Icons.dns_outlined,
      Area.incidents =>
        item.alert ? Icons.report_problem_outlined : Icons.shield_outlined,
      Area.learning => Icons.insights_rounded,
      Area.spectrum =>
        item.code == 'offline'
            ? Icons.sensors_off_rounded
            : Icons.settings_input_antenna_rounded,
      Area.providers => Icons.cloud_outlined,
    };
    final expandable = item.more.isNotEmpty;
    final row = Padding(
      padding: const EdgeInsets.symmetric(vertical: 16, horizontal: 14),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          StatusIcon(icon, tone: tone),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Wrap(
                  alignment: WrapAlignment.spaceBetween,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  spacing: 10,
                  runSpacing: 6,
                  children: [
                    Text(
                      item.name,
                      style: const TextStyle(
                        color: ink,
                        fontSize: 16,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                    StatusBadge(item.state, tone: tone),
                  ],
                ),
                if (item.progress case final progress?) ...[
                  const SizedBox(height: 10),
                  LinearProgressIndicator(
                    value: progress,
                    semanticsLabel: 'Lernfortschritt',
                    semanticsValue: item.state,
                    minHeight: 6,
                    borderRadius: BorderRadius.circular(4),
                    color: blue,
                    backgroundColor: line,
                  ),
                ],
                if (item.preview.isNotEmpty) ...[
                  const SizedBox(height: 6),
                  Text(
                    item.preview,
                    style: const TextStyle(
                      color: muted,
                      fontSize: 14,
                      height: 1.4,
                    ),
                  ),
                ],
              ],
            ),
          ),
          if (expandable) ...[
            const SizedBox(width: 6),
            Icon(
              expanded ? Icons.expand_less : Icons.expand_more,
              color: muted,
              size: 22,
            ),
          ],
        ],
      ),
    );
    if (!expandable) return row;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Semantics(
          button: true,
          expanded: expanded,
          child: Material(
            color: Colors.transparent,
            child: InkWell(
              borderRadius: BorderRadius.circular(15),
              onTap: () => setState(() => expanded = !expanded),
              child: row,
            ),
          ),
        ),
        if (expanded)
          Container(
            margin: const EdgeInsets.fromLTRB(14, 0, 14, 16),
            padding: const EdgeInsets.symmetric(vertical: 10, horizontal: 12),
            decoration: BoxDecoration(
              color: pale,
              borderRadius: BorderRadius.circular(10),
            ),
            child: Text(
              item.more,
              style: const TextStyle(color: ink, fontSize: 14, height: 1.55),
            ),
          ),
      ],
    );
  }
}
