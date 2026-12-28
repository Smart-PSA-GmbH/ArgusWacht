// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

const navy = Color(0xff122139);
const ink = Color(0xff17263d);
const muted = Color(0xff546980);
const blue = Color(0xff125c9f);
const red = Color(0xffb52f29);
const pale = Color(0xfff4f7fb);
const line = Color(0xffe0e7ef);

enum Tone {
  neutral(muted, Color(0xffedf2f7)),
  good(Color(0xff087353), Color(0xffe3f6ee)),
  info(blue, Color(0xffe8f2fd)),
  warning(Color(0xff92530b), Color(0xfffff2da)),
  danger(red, Color(0xffffecea));

  const Tone(this.color, this.background);
  final Color color, background;
}

ThemeData argusTheme() {
  const shape = RoundedRectangleBorder(
    borderRadius: BorderRadius.all(Radius.circular(12)),
  );
  const buttonText = TextStyle(fontWeight: FontWeight.w700, fontSize: 15);
  final base = ThemeData(
    useMaterial3: true,
    colorScheme: ColorScheme.fromSeed(
      seedColor: blue,
      primary: blue,
      onPrimary: Colors.white,
      surface: Colors.white,
      onSurface: ink,
      error: red,
      outlineVariant: line,
    ),
    scaffoldBackgroundColor: pale,
  );
  final text = base.textTheme.apply(bodyColor: ink, displayColor: ink);
  return base.copyWith(
    textTheme: text.copyWith(
      headlineSmall: const TextStyle(
        color: ink,
        fontSize: 26,
        fontWeight: FontWeight.w800,
        letterSpacing: -.7,
        height: 1.15,
      ),
      titleMedium: const TextStyle(
        color: ink,
        fontSize: 16,
        fontWeight: FontWeight.w700,
        height: 1.3,
        letterSpacing: -.2,
      ),
      bodyMedium: const TextStyle(color: ink, fontSize: 14, height: 1.42),
      bodySmall: const TextStyle(color: muted, fontSize: 13, height: 1.38),
    ),
    appBarTheme: const AppBarThemeData(
      backgroundColor: navy,
      foregroundColor: Colors.white,
      centerTitle: false,
      toolbarHeight: 62,
      elevation: 0,
      scrolledUnderElevation: 0,
      systemOverlayStyle: SystemUiOverlayStyle.light,
    ),
    navigationBarTheme: NavigationBarThemeData(
      backgroundColor: Colors.white,
      surfaceTintColor: Colors.transparent,
      height: 68,
      elevation: 0,
      indicatorColor: Tone.info.background,
      labelTextStyle: WidgetStateProperty.resolveWith(
        (states) => TextStyle(
          fontSize: 11,
          letterSpacing: -.15,
          fontWeight: FontWeight.w600,
          color: states.contains(WidgetState.selected) ? blue : muted,
        ),
      ),
      iconTheme: WidgetStateProperty.resolveWith(
        (states) => IconThemeData(
          size: 23,
          color: states.contains(WidgetState.selected) ? blue : muted,
        ),
      ),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        minimumSize: const Size(0, 52),
        backgroundColor: const Color(0xff193b60),
        foregroundColor: Colors.white,
        shape: shape,
        textStyle: buttonText,
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        minimumSize: const Size(0, 48),
        side: const BorderSide(color: Color(0xffc7d4e2)),
        backgroundColor: Colors.white,
        foregroundColor: blue,
        shape: shape,
        textStyle: buttonText,
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(minimumSize: const Size(0, 48), shape: shape),
    ),
    inputDecorationTheme: const InputDecorationThemeData(
      border: OutlineInputBorder(
        borderRadius: BorderRadius.all(Radius.circular(12)),
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.all(Radius.circular(12)),
        borderSide: BorderSide(color: Color(0xffc7d4e2)),
      ),
      filled: true,
      fillColor: Colors.white,
    ),
    bottomSheetTheme: const BottomSheetThemeData(
      backgroundColor: Colors.white,
      surfaceTintColor: Colors.transparent,
    ),
    snackBarTheme: const SnackBarThemeData(
      behavior: SnackBarBehavior.floating,
      backgroundColor: navy,
      shape: shape,
    ),
    dividerTheme: const DividerThemeData(thickness: 1, space: 1, color: line),
  );
}

class BrandBar extends StatelessWidget implements PreferredSizeWidget {
  const BrandBar({super.key, this.actions = const []});
  final List<Widget> actions;
  @override
  Size get preferredSize => const Size.fromHeight(62);
  @override
  Widget build(BuildContext context) => AppBar(
    automaticallyImplyLeading: false,
    backgroundColor: navy,
    foregroundColor: Colors.white,
    titleSpacing: 16,
    toolbarHeight: 62,
    title: const FittedBox(
      fit: BoxFit.scaleDown,
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          CustomPaint(size: Size(26, 30), painter: ArgusMark()),
          SizedBox(width: 9),
          Text(
            'ArgusWacht',
            style: TextStyle(
              color: Colors.white,
              fontWeight: FontWeight.w800,
              fontSize: 21,
              letterSpacing: -.8,
            ),
          ),
        ],
      ),
    ),
    actions: [...actions, const SizedBox(width: 8)],
  );
}

class Surface extends StatelessWidget {
  const Surface({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(16),
  });
  final Widget child;
  final EdgeInsetsGeometry padding;
  @override
  Widget build(BuildContext context) => Material(
    color: Colors.white,
    clipBehavior: Clip.antiAlias,
    shape: RoundedRectangleBorder(
      side: const BorderSide(color: line),
      borderRadius: BorderRadius.circular(16),
    ),
    child: Padding(padding: padding, child: child),
  );
}

class StatusBadge extends StatelessWidget {
  const StatusBadge(this.text, {super.key, this.tone = Tone.neutral});
  final String text;
  final Tone tone;
  @override
  Widget build(BuildContext context) => DecoratedBox(
    decoration: BoxDecoration(
      color: tone.background,
      borderRadius: BorderRadius.circular(8),
    ),
    child: Padding(
      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          DecoratedBox(
            decoration: BoxDecoration(
              color: tone.color,
              shape: BoxShape.circle,
            ),
            child: const SizedBox.square(dimension: 7),
          ),
          const SizedBox(width: 6),
          Flexible(
            child: Text(
              text,
              style: TextStyle(
                color: tone.color,
                fontWeight: FontWeight.w700,
                fontSize: 12,
                height: 1.2,
              ),
            ),
          ),
        ],
      ),
    ),
  );
}

class StatusIcon extends StatelessWidget {
  const StatusIcon(this.icon, {super.key, this.tone = Tone.info});
  final IconData icon;
  final Tone tone;
  @override
  Widget build(BuildContext context) => Container(
    width: 38,
    height: 38,
    decoration: BoxDecoration(
      color: tone.background,
      borderRadius: BorderRadius.circular(11),
    ),
    child: Icon(icon, size: 21, color: tone.color),
  );
}

class SectionLabel extends StatelessWidget {
  const SectionLabel(this.text, {super.key, this.hint});
  final String text;
  final String? hint;
  @override
  Widget build(BuildContext context) => Wrap(
    alignment: WrapAlignment.spaceBetween,
    crossAxisAlignment: WrapCrossAlignment.center,
    spacing: 10,
    runSpacing: 4,
    children: [
      Semantics(
        header: true,
        child: Text(
          text,
          style: const TextStyle(
            color: ink,
            fontSize: 17,
            fontWeight: FontWeight.w700,
            letterSpacing: -.25,
          ),
        ),
      ),
      if (hint != null)
        Text(hint!, style: Theme.of(context).textTheme.bodySmall),
    ],
  );
}

class Notice extends StatelessWidget {
  const Notice(this.text, {super.key, this.tone = Tone.warning});
  final String text;
  final Tone tone;
  @override
  Widget build(BuildContext context) => Container(
    padding: const EdgeInsets.all(13),
    decoration: BoxDecoration(
      color: tone.background,
      borderRadius: BorderRadius.circular(12),
    ),
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Icon(
          tone == Tone.danger
              ? Icons.error_outline_rounded
              : Icons.info_outline_rounded,
          color: tone.color,
          size: 20,
        ),
        const SizedBox(width: 10),
        Expanded(
          child: Text(text, style: TextStyle(color: tone.color, height: 1.38)),
        ),
      ],
    ),
  );
}

class ScreenBody extends StatelessWidget {
  const ScreenBody({super.key, required this.child});
  final Widget child;
  @override
  Widget build(BuildContext context) => SafeArea(
    top: false,
    child: Align(
      alignment: Alignment.topCenter,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 680),
        child: child,
      ),
    ),
  );
}

class PageHeading extends StatelessWidget {
  const PageHeading(this.title, {super.key, this.subtitle});
  final String title;
  final String? subtitle;
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Semantics(
        header: true,
        child: Text(title, style: Theme.of(context).textTheme.headlineSmall),
      ),
      if (subtitle != null) ...[
        const SizedBox(height: 5),
        Text(subtitle!, style: Theme.of(context).textTheme.bodySmall),
      ],
    ],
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
    canvas.drawPath(outline, light);
    final inner = Path()
      ..moveTo(48, 19)
      ..lineTo(72, 28)
      ..lineTo(72, 44)
      ..quadraticBezierTo(72, 65, 48, 76)
      ..quadraticBezierTo(24, 65, 24, 44)
      ..lineTo(24, 28)
      ..close();
    canvas.drawPath(inner, ink);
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
