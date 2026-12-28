import 'dart:async';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:cupertino_ui/cupertino_ui.dart';

import 'connection.dart';
import 'design.dart';

/// The power control is the only tinted surface on the connection screen.
class Power extends StatefulWidget {
  const Power({
    super.key,
    required this.phase,
    required this.onPressed,
    required this.diameter,
    this.connectedAt,
  });
  final Phase phase;
  final VoidCallback onPressed;
  final double diameter;
  final DateTime? connectedAt;

  @override
  State<Power> createState() => _PowerState();
}

class _PowerState extends State<Power> {
  bool hover = false;
  bool pressed = false;
  bool focused = false;

  @override
  Widget build(BuildContext context) {
    final strings = context.strings;
    final phase = widget.phase;
    final online = phase == Phase.connected;
    final busy = phase == Phase.connecting || phase == Phase.stopping;
    final enabled = phase != Phase.stopping;
    final diameter = widget.diameter;
    if (phase == Phase.signIn) {
      return Center(
        child: Glass(
          radius: diameter / 2,
          child: SizedBox.square(
            dimension: diameter * .7,
            child: Icon(
              CupertinoIcons.lock,
              color: context.accent,
              size: diameter * .31,
              semanticLabel: strings.signingIn,
            ),
          ),
        ),
      );
    }
    final (status, action) = switch (phase) {
      Phase.idle => (strings.disconnected, strings.connect),
      Phase.signIn || Phase.connecting => (strings.connecting, strings.cancel),
      Phase.connected => (strings.connected, strings.disconnect),
      Phase.stopping => (strings.disconnecting, strings.pleaseWait),
    };
    final white = CupertinoColors.white;
    final solid = context.opaque;
    final scale = pressed ? .96 : (hover && enabled ? 1.025 : 1.0);
    final textStyle = TextStyle(
      fontSize: diameter < 185 ? 25 : 31,
      color: context.ink,
      height: 1.15,
      fontWeight: FontWeight.w600,
      letterSpacing: -.9,
      shadows: [Shadow(blurRadius: 15, color: context.surface.withValues(alpha: .42))],
    );
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Semantics(
          liveRegion: true,
          child: FittedBox(
            fit: BoxFit.scaleDown,
            child: Text(status, style: textStyle),
          ),
        ),
        if (online && widget.connectedAt != null) _Clock(since: widget.connectedAt!),
        SizedBox(height: diameter * .14),
        MouseRegion(
          onEnter: (_) => setState(() => hover = true),
          onExit: (_) => setState(() => hover = false),
          child: Listener(
            onPointerDown: (_) => setState(() => pressed = true),
            onPointerCancel: (_) => setState(() => pressed = false),
            onPointerUp: (_) => setState(() => pressed = false),
            child: AnimatedScale(
              scale: context.still || !enabled ? 1 : scale,
              duration: pressed ? const Duration(milliseconds: 70) : context.motion,
              curve: Curves.easeOutCubic,
              child: CupertinoButton(
                onPressed: enabled ? widget.onPressed : null,
                onFocusChange: (value) => setState(() => focused = value),
                focusColor: const Color(0x00000000),
                padding: EdgeInsets.zero,
                pressedOpacity: 1,
                borderRadius: BorderRadius.circular(diameter),
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    border: focused
                        ? Border.all(
                            color: context.accent,
                            width: 3,
                            strokeAlign: BorderSide.strokeAlignOutside,
                          )
                        : null,
                    boxShadow: solid
                        ? null
                        : const [
                            BoxShadow(
                              color: Color(0x2524448c),
                              offset: Offset(0, 14),
                              blurRadius: 30,
                            ),
                            BoxShadow(
                              color: Color(0x1825518b),
                              offset: Offset(0, 3),
                              blurRadius: 6,
                            ),
                          ],
                  ),
                  child: ClipOval(
                    child: BackdropFilter(
                      enabled: !solid,
                      filter: ui.ImageFilter.blur(sigmaX: 10, sigmaY: 10),
                      child: CustomPaint(
                        painter: _Lens(online: online, solid: solid),
                        child: SizedBox.square(
                          dimension: diameter,
                          child: Column(
                            mainAxisAlignment: MainAxisAlignment.center,
                            children: [
                              if (busy && !context.still)
                                SizedBox.square(
                                  dimension: diameter * .31,
                                  child: CupertinoActivityIndicator(
                                    color: white,
                                    radius: diameter * .116,
                                  ),
                                )
                              else
                                Icon(CupertinoIcons.power, size: diameter * .31, color: white),
                              SizedBox(height: diameter * .035),
                              SizedBox(
                                width: diameter * .66,
                                child: FittedBox(
                                  fit: BoxFit.scaleDown,
                                  child: Text(
                                    action,
                                    style: TextStyle(
                                      color: white,
                                      fontWeight: FontWeight.w600,
                                      fontSize: diameter < 185 ? 17 : 19,
                                      letterSpacing: -.35,
                                    ),
                                  ),
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ],
    );
  }
}

// All highlights are static. Only the pressed/hovered transform animates.
class _Lens extends CustomPainter {
  const _Lens({required this.online, required this.solid});
  final bool online;
  final bool solid;

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final radius = size.shortestSide / 2;
    void circle(double r, Gradient gradient, [double? stroke]) {
      final paint = Paint()
        ..shader = gradient.createShader(Rect.fromCircle(center: center, radius: r));
      if (stroke != null) {
        paint.style = PaintingStyle.stroke;
        paint.strokeWidth = stroke;
      }
      canvas.drawCircle(center, r, paint);
    }

    final core = radius * .84;
    if (solid) {
      canvas.drawCircle(center, radius, Paint()..color = CupertinoColors.white);
      canvas.drawCircle(
        center,
        core,
        Paint()..color = online ? const Color(0xff00604d) : const Color(0xff003e99),
      );
      return;
    }
    const edge = SweepGradient(
      transform: GradientRotation(-math.pi * .75),
      colors: [
        Color(0xffffffff),
        Color(0x60ffffff),
        Color(0xf0ffffff),
        Color(0x45d3edff),
        Color(0xb4ffffff),
        Color(0xffffffff),
      ],
      stops: [0, .26, .43, .61, .82, 1],
    );
    circle(
      radius,
      const RadialGradient(
        colors: [
          Color(0x6294c6ff),
          Color(0x4a559aff),
          Color(0x80e5f5ff),
          Color(0x69ffffff),
          Color(0x94f5fdff),
        ],
        stops: [0, .8, .91, .965, 1],
      ),
    );
    circle(radius - 1, edge, 2);
    circle(core + 2, edge, 2.2);
    circle(
      core,
      RadialGradient(
        center: const Alignment(-.3, -.62),
        radius: .87,
        colors: online
            ? const [Color(0xff24cdb0), Color(0xff00846b), Color(0xff007461), Color(0xff08ae97)]
            : const [Color(0xff55b7ff), Color(0xff167af0), Color(0xff0856d8), Color(0xff168afa)],
        stops: const [0, .36, .78, 1],
      ),
    );
    circle(
      core,
      const RadialGradient(
        colors: [Color(0x00223366), Color(0x00223366), Color(0x19223366), Color(0x80a8f5ff)],
        stops: [0, .84, .935, 1],
      ),
    );
    circle(core - .8, edge, 1.25);
    final arc = Rect.fromCircle(center: center, radius: core * .946);
    canvas.drawArc(
      arc,
      math.pi * 1.13,
      math.pi * .74,
      false,
      Paint()
        ..shader = const LinearGradient(
          colors: [Color(0x00ffffff), Color(0xafffffff), Color(0x00ffffff)],
        ).createShader(arc)
        ..strokeWidth = core * .028
        ..style = PaintingStyle.stroke,
    );
  }

  @override
  bool shouldRepaint(_Lens old) => old.online != online || old.solid != solid;
}

class _Clock extends StatefulWidget {
  const _Clock({required this.since});
  final DateTime since;
  @override
  State<_Clock> createState() => _ClockState();
}

class _ClockState extends State<_Clock> {
  late final Timer timer;
  @override
  void initState() {
    super.initState();
    timer = Timer.periodic(const Duration(seconds: 1), (_) => setState(() {}));
  }

  @override
  void dispose() {
    timer.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final time = DateTime.now().difference(widget.since);
    String two(int n) => n.toString().padLeft(2, '0');
    return Padding(
      padding: const EdgeInsets.only(top: 8),
      child: Text(
        '${two(time.inHours)}:${two(time.inMinutes % 60)}:${two(time.inSeconds % 60)}',
        style: const TextStyle(fontSize: 17, fontFeatures: [ui.FontFeature.tabularFigures()]),
      ),
    );
  }
}
