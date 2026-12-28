import 'dart:async';
import 'dart:ui' as ui;

import 'package:cupertino_ui/cupertino_ui.dart';
import 'package:flutter/services.dart';

import 'l10n/generated/app_localizations.dart';

extension Appearance on BuildContext {
  AppLocalizations get strings => AppLocalizations.of(this);
  bool get dark => MediaQuery.platformBrightnessOf(this) == Brightness.dark;
  bool get opaque => MediaQuery.highContrastOf(this);
  bool get still => MediaQuery.disableAnimationsOf(this);
  Color get ink => dark ? const Color(0xfff5f9ff) : const Color(0xff101e36);
  Color get secondary => dark ? const Color(0xffc1cfe4) : const Color(0xff314660);
  Color get accent => dark ? const Color(0xff8acaff) : const Color(0xff0754bc);
  Color get divider => opaque ? secondary : ink.withValues(alpha: .14);
  Color get surface => dark ? const Color(0xff14243e) : const Color(0xfff6faff);
  Color get field => dark ? const Color(0xff0b1930) : CupertinoColors.white;
  Color get danger => dark ? const Color(0xffffb6b6) : const Color(0xff96243b);
  Duration get motion => still ? Duration.zero : const Duration(milliseconds: 150);
  bool get largeText => MediaQuery.textScalerOf(this).scale(16) > 21;
}

const heading = TextStyle(
  fontSize: 21,
  fontWeight: FontWeight.w600,
  letterSpacing: -.55,
  height: 1.2,
);
const subheading = TextStyle(fontSize: 16, fontWeight: FontWeight.w600, letterSpacing: -.2);
const caption = TextStyle(fontSize: 14, height: 1.45);

/// Clip before sampling so blur stays local to the floating control.
class Glass extends StatelessWidget {
  const Glass({super.key, required this.child, this.radius = 32, this.thick = false});
  final Widget child;
  final double radius;
  final bool thick;

  @override
  Widget build(BuildContext context) {
    final shape = BorderRadius.circular(radius);
    final dark = context.dark;
    final white = CupertinoColors.white;
    final fill = context.surface;
    final solid = context.opaque;
    final alpha = thick ? .91 : (dark ? .75 : .70);
    return DecoratedBox(
      decoration: BoxDecoration(
        borderRadius: shape,
        boxShadow: solid
            ? null
            : [
                BoxShadow(
                  color: const Color(0xff092357).withValues(alpha: dark ? .23 : .105),
                  blurRadius: radius,
                  offset: Offset(0, radius * .34),
                ),
                BoxShadow(
                  color: const Color(0xff082052).withValues(alpha: .065),
                  blurRadius: 3,
                  offset: const Offset(0, 1),
                ),
              ],
      ),
      child: ClipRRect(
        borderRadius: shape,
        child: BackdropFilter(
          enabled: !solid,
          filter: ui.ImageFilter.blur(sigmaX: 23, sigmaY: 23),
          child: DecoratedBox(
            decoration: BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
                colors: [
                  fill.withValues(alpha: solid ? 1 : alpha + .08),
                  fill.withValues(alpha: solid ? 1 : alpha - .05),
                  fill.withValues(alpha: solid ? 1 : alpha + .03),
                ],
              ),
              borderRadius: shape,
              border: Border.all(
                color: solid ? context.ink : white.withValues(alpha: dark ? .27 : .84),
                width: 1.1,
              ),
            ),
            child: child,
          ),
        ),
      ),
    );
  }
}

class ActionButton extends StatefulWidget {
  const ActionButton({
    super.key,
    required this.child,
    this.onPressed,
    this.label,
    this.focusNode,
    this.primary = false,
    this.padding = EdgeInsets.zero,
  });
  final Widget child;
  final VoidCallback? onPressed;
  final String? label;
  final FocusNode? focusNode;
  final bool primary;
  final EdgeInsetsGeometry padding;

  @override
  State<ActionButton> createState() => _ActionButtonState();
}

class _ActionButtonState extends State<ActionButton> {
  bool hovered = false;

  @override
  Widget build(BuildContext context) {
    final highlighted = hovered && widget.onPressed != null;
    final label = widget.label;
    final action = CupertinoButton(
      onPressed: widget.onPressed,
      focusNode: widget.focusNode,
      padding: widget.padding,
      minimumSize: const Size(44, 44),
      pressedOpacity: .62,
      focusColor: context.accent,
      color: widget.primary
          ? (highlighted ? const Color(0xff0669d9) : const Color(0xff075cca))
          : (highlighted ? context.ink.withValues(alpha: .075) : null),
      foregroundColor: widget.primary ? CupertinoColors.white : context.ink,
      borderRadius: BorderRadius.circular(24),
      child: widget.child,
    );
    return MouseRegion(
      onEnter: (_) => setState(() => hovered = true),
      onExit: (_) => setState(() => hovered = false),
      child: label == null ? action : Semantics(label: label, child: action),
    );
  }
}

class CopyButton extends StatefulWidget {
  const CopyButton(this.value, {super.key, required this.label});
  final String value;
  final String label;

  @override
  State<CopyButton> createState() => _CopyButtonState();
}

class _CopyButtonState extends State<CopyButton> {
  bool? success;
  Timer? reset;

  Future<void> copy() async {
    try {
      await Clipboard.setData(ClipboardData(text: widget.value));
      if (!mounted) return;
      setState(() => success = true);
    } on PlatformException {
      if (!mounted) return;
      setState(() => success = false);
    }
    reset?.cancel();
    reset = Timer(const Duration(seconds: 2), () => setState(() => success = null));
  }

  @override
  void dispose() {
    reset?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Semantics(
      liveRegion: true,
      child: ActionButton(
        onPressed: copy,
        label: switch (success) {
          true => context.strings.copied,
          false => context.strings.copyFailed,
          null => widget.label,
        },
        child: AnimatedSwitcher(
          duration: context.motion,
          child: Icon(
            switch (success) {
              true => CupertinoIcons.check_mark,
              false => CupertinoIcons.exclamationmark_circle,
              null => CupertinoIcons.doc_on_doc,
            },
            key: ValueKey(success),
            size: 19,
            color: success == false ? context.danger : context.accent,
          ),
        ),
      ),
    );
  }
}

class PanelBody extends StatelessWidget {
  const PanelBody({super.key, required this.children, this.footer});
  final List<Widget> children;
  final Widget? footer;

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, box) {
      final pinFooter =
          footer != null && box.maxHeight >= MediaQuery.textScalerOf(context).scale(16) * 10;
      final body = SingleChildScrollView(
        keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          mainAxisSize: MainAxisSize.min,
          children: [
            ...children,
            if (!pinFooter && footer != null) ...[const SizedBox(height: 16), footer!],
          ],
        ),
      );
      if (!pinFooter) return body;
      return Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Flexible(child: body),
          const SizedBox(height: 16),
          footer!,
        ],
      );
    },
  );
}

class PanelTitle extends StatelessWidget {
  const PanelTitle(this.text, {super.key});
  final String text;
  @override
  Widget build(BuildContext context) => Row(
    children: [
      Expanded(child: Text(text, style: heading)),
      ActionButton(
        label: context.strings.close,
        onPressed: () => Navigator.of(context).pop(),
        child: Icon(CupertinoIcons.xmark_circle_fill, color: context.secondary, size: 26),
      ),
    ],
  );
}

class ToggleRow extends StatelessWidget {
  const ToggleRow(
    this.label, {
    super.key,
    required this.value,
    required this.onChanged,
    this.detail,
  });

  final String label;
  final String? detail;
  final bool value;
  final ValueChanged<bool>? onChanged;

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      MergeSemantics(
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: onChanged == null ? null : () => onChanged!(!value),
          child: ConstrainedBox(
            constraints: const BoxConstraints(minHeight: 44),
            child: Row(
              children: [
                Expanded(child: Text(label, style: subheading)),
                const SizedBox(width: 10),
                CupertinoSwitch(value: value, onChanged: onChanged),
              ],
            ),
          ),
        ),
      ),
      if (detail != null) Message(detail!, error: false),
    ],
  );
}

class Input extends StatefulWidget {
  const Input({
    super.key,
    required this.label,
    required this.controller,
    this.hint,
    this.keyboard = TextInputType.text,
    this.next = false,
    this.secret = false,
    this.onSubmit,
    this.error,
    this.focusNode,
    this.autofocus = false,
    this.onChanged,
  });
  final String label;
  final String? hint;
  final String? error;
  final TextEditingController controller;
  final TextInputType keyboard;
  final FocusNode? focusNode;
  final bool next;
  final bool secret;
  final bool autofocus;
  final VoidCallback? onSubmit;
  final ValueChanged<String>? onChanged;

  @override
  State<Input> createState() => _InputState();
}

class _InputState extends State<Input> {
  bool focused = false;
  bool reveal = false;
  AppLifecycleListener? lifecycle;

  @override
  void initState() {
    super.initState();
    if (widget.secret) {
      lifecycle = AppLifecycleListener(
        onInactive: () {
          if (reveal) setState(() => reveal = false);
        },
      );
    }
  }

  @override
  void dispose() {
    lifecycle?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final color = widget.error != null
        ? context.danger
        : (focused ? context.accent : context.divider);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          widget.label,
          style: caption.copyWith(fontWeight: FontWeight.w600, color: context.secondary),
        ),
        const SizedBox(height: 7),
        Focus(
          canRequestFocus: false,
          onFocusChange: (value) => setState(() => focused = value),
          child: Semantics(
            label: widget.label,
            child: CupertinoTextField(
              focusNode: widget.focusNode,
              controller: widget.controller,
              autofocus: widget.autofocus,
              placeholder: widget.hint,
              placeholderStyle: TextStyle(color: context.secondary, fontSize: 16),
              style: TextStyle(color: context.ink, fontSize: 16),
              cursorColor: context.accent,
              obscureText: widget.secret && !reveal,
              keyboardType: widget.keyboard,
              autocorrect: false,
              enableSuggestions: false,
              enableIMEPersonalizedLearning: !widget.secret,
              smartDashesType: SmartDashesType.disabled,
              smartQuotesType: SmartQuotesType.disabled,
              textInputAction: widget.next ? TextInputAction.next : TextInputAction.done,
              padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 13),
              suffix: widget.secret
                  ? ActionButton(
                      label: reveal
                          ? context.strings.hideField(widget.label)
                          : context.strings.showField(widget.label),
                      onPressed: () => setState(() => reveal = !reveal),
                      child: Icon(
                        reveal ? CupertinoIcons.eye_slash : CupertinoIcons.eye,
                        color: context.secondary,
                        size: 20,
                      ),
                    )
                  : null,
              onChanged: widget.onChanged,
              onSubmitted: widget.onSubmit == null ? null : (_) => widget.onSubmit!(),
              decoration: BoxDecoration(
                color: context.field.withValues(alpha: context.opaque ? 1 : .80),
                borderRadius: BorderRadius.circular(14),
                border: Border.all(
                  color: color,
                  width: focused ? 1.6 : 1,
                  strokeAlign: BorderSide.strokeAlignInside,
                ),
              ),
            ),
          ),
        ),
        if (widget.error != null) ...[const SizedBox(height: 5), Message(widget.error!)],
      ],
    );
  }
}

class Message extends StatelessWidget {
  const Message(this.message, {this.error = true, super.key});
  final String message;
  final bool error;

  @override
  Widget build(BuildContext context) => Semantics(
    liveRegion: true,
    child: Text(
      message,
      style: caption.copyWith(
        fontWeight: FontWeight.w500,
        color: error ? context.danger : context.secondary,
      ),
    ),
  );
}
