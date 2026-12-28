// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

import 'dart:math' as math;
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/widgets.dart';

class StationArt extends StatelessWidget {
  const StationArt({super.key});

  @override
  Widget build(BuildContext context) => const AspectRatio(
    aspectRatio: 700 / 306,
    child: CustomPaint(painter: _StationPainter()),
  );
}

class _StationPainter extends CustomPainter {
  const _StationPainter();

  @override
  void paint(Canvas canvas, Size size) {
    canvas.save();
    canvas.scale(size.width / 700, size.height / 306);
    _StationScene(canvas).draw();
    canvas.restore();
  }

  @override
  bool shouldRepaint(_StationPainter oldDelegate) => false;
}

class _StationScene {
  _StationScene(this.canvas);

  final Canvas canvas;
  final Paint ink = Paint()..strokeJoin = StrokeJoin.round;

  static const navy = Color(0xff122139);
  static const steel = Color(0xff314e70);
  static const blue = Color(0xff125c9f);
  static const red = Color(0xffe54538);
  static const crimson = Color(0xffb52c2a);
  static const mist = Color(0xffe0e7ef);
  static const white = Color(0xfffbfdff);
  static const glass = Color(0xff8cc7ec);
  static const yellow = Color(0xffffd874);

  void rect(double x, double y, double w, double h, Color color) {
    canvas.drawRect(Rect.fromLTWH(x, y, w, h), ink..color = color);
  }

  void oval(double x, double y, double rx, double ry, Color color) {
    canvas.drawOval(
      Rect.fromCenter(center: Offset(x, y), width: rx * 2, height: ry * 2),
      ink..color = color,
    );
  }

  void polygon(List<double> points, Color color) {
    final path = Path()..moveTo(points[0], points[1]);
    for (var i = 2; i < points.length; i += 2) {
      path.lineTo(points[i], points[i + 1]);
    }
    canvas.drawPath(path..close(), ink..color = color);
  }

  void line(
    double x,
    double y,
    double dx,
    double dy,
    Color color,
    double width,
  ) {
    canvas.drawLine(
      Offset(x, y),
      Offset(x + dx, y + dy),
      ink
        ..color = color
        ..strokeWidth = width
        ..strokeCap = StrokeCap.round,
    );
  }

  // The building, apron and engine share the same two receding axes.
  static const front = 0.17;
  static const side = -0.45;

  void plane(
    double x,
    double y,
    double slope,
    VoidCallback draw, {
    bool roof = false,
  }) {
    canvas.save();
    canvas.transform(
      Float64List.fromList([
        1,
        slope,
        0,
        0,
        roof ? 1 : 0,
        roof ? side : 1,
        0,
        0,
        0,
        0,
        1,
        0,
        x,
        y,
        0,
        1,
      ]),
    );
    draw();
    canvas.restore();
  }

  void draw() {
    backdrop();
    apron();
    station();
    tower();
    engine();
  }

  void backdrop() {
    canvas.save();
    canvas.translate(350, 155);
    canvas.scale(1, .49);
    canvas.drawCircle(
      Offset.zero,
      320,
      Paint()
        ..shader = ui.Gradient.radial(
          Offset.zero,
          320,
          const [Color(0xffc7e4f9), Color(0xffdfedf9), Color(0x00e1edf9)],
          const [0, .66, 1],
        ),
    );
    canvas.restore();

    for (final (x, y, length) in const [
      (118.0, 94.0, 51.0),
      (148.0, 85.0, 45.0),
      (526.0, 51.0, 35.0),
      (549.0, 60.0, 42.0),
    ]) {
      line(x, y, length, 0, white, 5);
    }
    for (final (x, y, scale) in const [
      (88.0, 193.0, .68),
      (121.0, 189.0, 1.0),
      (158.0, 185.0, .72),
      (596.0, 182.0, .88),
      (624.0, 183.0, .57),
    ]) {
      canvas.save();
      canvas.translate(x, y);
      canvas.scale(scale);
      rect(-3, -23, 6, 25, const Color(0xff92afc9));
      polygon([
        0,
        -80,
        19,
        -41,
        12,
        -41,
        26,
        -14,
        -26,
        -14,
        -12,
        -41,
        -19,
        -41,
      ], const Color(0xffc1d9ec));
      polygon([
        0,
        -80,
        19,
        -41,
        12,
        -41,
        26,
        -14,
        0,
        -14,
      ], const Color(0xffa4c6e1));
      canvas.restore();
    }
  }

  void apron() {
    polygon([
      33,
      212,
      229,
      131,
      645,
      194,
      429,
      300,
      235,
      280,
    ], const Color(0xffeaf0f7));
    polygon([65, 231, 210, 166, 620, 201, 446, 279, 207, 265], mist);
    polygon([186, 205, 290, 157, 624, 200, 495, 259], const Color(0xffc1d0e0));
    for (final x in [80.0, 161.0, 242.0]) {
      line(186 + x, 205 + x * front, -102, 45.9, white, 3.2);
    }
    line(499, 266, 96, -43.2, white, 3.2);
    line(387, 283, 32, 5.44, const Color(0xffc7d7e7), 3);
    line(427, 290, 14, 2.38, const Color(0xffc7d7e7), 3);
  }

  void station() {
    plane(186, 113, front, () {
      rect(0, 0, 270, 92, white);
      rect(0, 0, 270, 12, mist);
      rect(0, 84, 270, 8, const Color(0xff869eb9));
      for (final x in [14.0, 95.0, 176.0]) {
        rect(x, 19, 69, 73, navy);
        rect(x + 4, 23, 62, 66, crimson);
        rect(x + 6, 24, 60, 63, red);
        for (final y in [30.0, 36.0, 42.0, 65.0, 71.0, 77.0, 83.0]) {
          rect(x + 6, y, 60, 1.1, const Color(0xffce392e));
        }
        rect(x + 5, 47, 61, 13, crimson);
        for (var k = 0; k < 4; k++) {
          final left = x + 7 + k * 15;
          rect(left, 48, 12, 10, navy);
          rect(left + 1, 49, 10, 7, steel);
          rect(left + 1, 49, 10, 2, glass);
        }
        rect(x + 24, 13, 23, 3, steel);
        rect(x + 25, 14, 21, 2, white);
      }
      rect(252, 22, 8, 8, red);
      rect(252, 32, 8, 3, blue);
    });

    plane(456, 158.9, side, () {
      rect(0, 0, 124, 92, const Color(0xffaac0d7));
      rect(0, 0, 124, 11, const Color(0xff7595b8));
      rect(0, 84, 124, 8, steel);
      for (var i = 1; i < 10; i++) {
        rect(i * 12.4, 12, 1, 72, const Color(0xff98b2cb));
      }
      rect(11, 20, 102, 27, navy);
      for (var i = 0; i < 5; i++) {
        final x = 14.0 + i * 20;
        rect(x, 23, 16, 20, blue);
        rect(x, 23, 16, 12, const Color(0xff5597cb));
        polygon([x, 23, x + 10, 23, x, 33], glass);
      }
      rect(11, 47, 102, 3, mist);
      rect(12, 56, 23, 36, navy);
      rect(15, 59, 17, 33, steel);
      rect(17, 61, 13, 11, glass);
      rect(27, 76, 4, 2, white);
      rect(46, 60, 67, 17, steel);
      for (var i = 0; i < 4; i++) {
        rect(48 + i * 16.5, 62, 13, 12, const Color(0xff619ac5));
      }
    });

    plane(178, 105, front, () {
      rect(0, 0, 278, 11, navy);
      rect(0, 8, 278, 4, red);
    });
    plane(456, 152.26, side, () {
      rect(0, 0, 132, 11, steel);
      rect(0, 8, 132, 4, crimson);
    });
    plane(178, 105, front, () {
      rect(0, 0, 278, 132, const Color(0xff547396));
      rect(6, 6, 266, 120, const Color(0xffd5e0ec));
      rect(6, 118, 266, 8, const Color(0xffadc0d6));
      rect(6, 6, 10, 112, const Color(0xffbacde0));
      for (var i = 0; i < 10; i++) {
        rect(34 + i * 24.0, 7, 1.2, 111, const Color(0xffbfcee0));
      }
      for (final y in [28.0, 74.0]) {
        rect(39, y - 4, 91, 28, const Color(0xff98b2cb));
        rect(33, y, 91, 28, white);
        for (var i = 0; i < 4; i++) {
          rect(36 + i * 22.0, y + 3, 19, 22, const Color(0xff6997bf));
          rect(36 + i * 22.0, y + 3, 19, 4, steel);
        }
      }
    }, roof: true);
  }

  void tower() {
    polygon([426, 102, 452, 91, 490, 97, 464, 109], const Color(0xff90a9c5));
    polygon([426, 102, 451, 91, 476, 95, 451, 106], steel);
    line(452, 22, 0, 73, steel, 3);
    line(441, 99, 11, -61, navy, 3.4);
    line(463, 100, -11, -62, navy, 3.4);
    line(446, 66, 14, 17, steel, 2.3);
    line(460, 83, -19, 16, steel, 2.3);
    line(458, 66, -14, 17, steel, 2.3);
    line(444, 83, 19, 17, steel, 2.3);
    line(441, 56, 22, 0, navy, 3);
    for (final x in [441.0, 463.0]) {
      line(x, 49, 0, 13, blue, 5);
    }
    oval(452, 25, 6.5, 6.5, white);
    oval(452, 25, 4.5, 4.5, red);
    final radio = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 3.6
      ..strokeCap = StrokeCap.round;
    for (var i = 0; i < 3; i++) {
      radio.color = const [blue, Color(0xff5297d2), Color(0xff92c5ec)][i];
      final circle = Rect.fromCircle(
        center: const Offset(452, 25),
        radius: 14.0 + i * 10,
      );
      for (final angle in [0.0, math.pi]) {
        canvas.drawArc(circle, angle - .65, 1.3, false, radio);
      }
    }
  }

  void engine() {
    polygon([84, 254, 206, 199, 313, 213, 192, 273], const Color(0x38809ab5));
    polygon([100, 251, 211, 201, 295, 215, 183, 265], const Color(0x6644607c));
    plane(104, 193, front, () {
      rect(0, 0, 74, 107, red);
      rect(2, 3, 69, 32, const Color(0xffff7667));
      rect(2, 37, 70, 68, mist);
      for (var i = 0; i < 7; i++) {
        rect(14, 39 + i * 10.0, 23, 3, const Color(0xff7190ad));
      }
      rect(12, 38, 4, 65, steel);
      rect(36, 38, 4, 65, steel);
      rect(49, 49, 17, 43, white);
    }, roof: true);
    plane(178, 205.58, side, () {
      rect(0, 0, 107, 50, crimson);
      rect(0, 44, 107, 10, navy);
      rect(0, 35, 107, 4, yellow);
      rect(2, 3, 33, 24, navy);
      rect(5, 6, 15, 17, blue);
      rect(23, 6, 9, 17, glass);
      polygon([5, 6, 20, 6, 5, 21], glass);
      rect(17, 29, 6, 2, white);
      for (final x in [40.0, 74.0]) {
        rect(x, 3, 30, 31, steel);
        rect(x + 2, 5, 26, 27, mist);
        for (var j = 0; j < 5; j++) {
          rect(x + 2, 8 + j * 5.0, 26, 1.5, const Color(0xff9caec2));
        }
      }
      for (final x in [20.0, 86.0]) {
        oval(x, 51, 13, 14, navy);
        oval(x + 2, 51, 6.8, 8, mist);
        oval(x + 2, 51, 3.7, 4.5, steel);
      }
    });
    plane(104, 193, front, () {
      oval(11, 50, 9, 12, navy);
      rect(0, 0, 74, 50, red);
      rect(3, 3, 68, 23, navy);
      rect(6, 6, 62, 17, steel);
      polygon([6, 6, 28, 6, 11, 23, 6, 23], glass);
      polygon([35, 6, 45, 6, 28, 23, 18, 23], const Color(0xff629ac7));
      rect(0, 35, 74, 4, yellow);
      rect(20, 32, 34, 16, navy);
      rect(24, 36, 26, 2, const Color(0xff7796b5));
      rect(24, 41, 26, 2, const Color(0xff7796b5));
      rect(0, 48, 74, 7, steel);
      for (final x in [4.0, 57.0]) {
        rect(x, 38, 13, 7, white);
        rect(x, -6, 13, 6, blue);
        rect(x, -7, 13, 2, glass);
      }
      rect(-5, 9, 5, 11, navy);
      rect(74, 9, 5, 11, navy);
    });
  }
}
