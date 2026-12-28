import 'dart:async';
import 'dart:convert';
import 'dart:math' as math;

import 'package:cupertino_ui/cupertino_ui.dart';
import 'package:flutter/services.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'connection.dart';
import 'design.dart';
import 'gateway.dart';
import 'header.dart';
import 'l10n/generated/app_localizations.dart';
import 'native.dart';
import 'panels.dart';
import 'power.dart';
import 'sign_in.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final settings = await loadSettings();
  runApp(
    Synlink(
      initial: settings.gateway,
      remember: settings.remember,
      rememberSignIns: settings.rememberSignIns,
      locale: settings.locale,
    ),
  );
}

Future<({Gateway gateway, bool remember, bool rememberSignIns, Locale? locale})>
loadSettings() async {
  var gateway = const Gateway();
  var remember = true;
  var rememberSignIns = false;
  Locale? locale;
  try {
    final prefs = await SharedPreferencesAsync().getAll();
    locale = appLanguages.keys.where((l) => l.toLanguageTag() == prefs['language']).firstOrNull;
    remember = prefs['rememberGateway'] != false;
    rememberSignIns = prefs['rememberSignIns'] != false;
    final saved = prefs['gateway'];
    if (remember && saved is String) gateway = Gateway.fromSettings(saved);
  } catch (_) {
    // An unreadable preference must not prevent a new connection.
  }
  return (gateway: gateway, remember: remember, rememberSignIns: rememberSignIns, locale: locale);
}

class Synlink extends StatefulWidget {
  const Synlink({
    super.key,
    this.initial = const Gateway(),
    this.remember = true,
    this.rememberSignIns = true,
    this.locale,
    this.start = NativeTunnel.new,
  });
  final Gateway initial;
  final bool remember, rememberSignIns;
  final Locale? locale;
  final Tunnel Function(Gateway) start;

  @override
  State<Synlink> createState() => _SynlinkState();
}

class _SynlinkState extends State<Synlink> {
  late Locale? locale = widget.locale;

  @override
  Widget build(BuildContext context) => CupertinoApp(
    title: 'Synlink',
    locale: locale,
    supportedLocales: appLanguages.keys,
    localizationsDelegates: AppLocalizations.localizationsDelegates,
    debugShowCheckedModeBanner: false,
    theme: const CupertinoThemeData(primaryColor: CupertinoColors.activeBlue),
    home: _Home(
      initial: widget.initial,
      remember: widget.remember,
      rememberSignIns: widget.rememberSignIns,
      start: widget.start,
      onLanguageChanged: (value) => setState(() => locale = value),
    ),
  );
}

class _Home extends StatefulWidget {
  const _Home({
    required this.initial,
    required this.remember,
    required this.rememberSignIns,
    required this.start,
    required this.onLanguageChanged,
  });
  final Gateway initial;
  final bool remember, rememberSignIns;
  final Tunnel Function(Gateway) start;
  final ValueChanged<Locale> onLanguageChanged;

  @override
  State<_Home> createState() => _HomeState();
}

class _HomeState extends State<_Home> {
  late final connection = Connection(widget.start);
  late final editor = GatewayEditor(widget.initial);
  late final AppLifecycleListener lifecycle;
  late bool remember = widget.remember;
  late bool rememberSignIns = widget.rememberSignIns;
  String? mobile;
  bool saveFailed = false;

  @override
  void initState() {
    super.initState();
    lifecycle = AppLifecycleListener(onDetach: connection.stop);
  }

  @override
  void dispose() {
    lifecycle.dispose();
    connection.dispose();
    editor.dispose();
    super.dispose();
  }

  void toggle() {
    if (connection.phase != Phase.idle) {
      connection.stop();
      return;
    }
    final gateway = editor.read(validate: true, mobile: mobile);
    if (gateway == null) return;
    editor.host.text = gateway.host;
    editor.port.text = gateway.port.toString();
    if (remember) unawaited(saveGateway(gateway));
    unawaited(
      connection.connect(gateway, rememberSignIns: rememberSignIns).whenComplete(() {
        if (mounted && mobile != null) setState(() => mobile = null);
      }),
    );
  }

  Future<void> save(Future<void> Function(SharedPreferencesAsync) write) async {
    try {
      await write(SharedPreferencesAsync());
      if (mounted && saveFailed) setState(() => saveFailed = false);
    } catch (_) {
      if (mounted) setState(() => saveFailed = true);
    }
  }

  Future<void> saveGateway(Gateway? gateway, {bool settingsChanged = false}) => save((prefs) async {
    if (settingsChanged) {
      await prefs.setBool('rememberSignIns', rememberSignIns);
      await prefs.setBool('rememberGateway', remember);
    }
    if (gateway == null) {
      await prefs.remove('gateway');
    } else {
      await prefs.setString('gateway', jsonEncode(gateway.settings));
    }
  });

  void changeLanguage(Locale locale) {
    widget.onLanguageChanged(locale);
    unawaited(save((prefs) => prefs.setString('language', locale.toLanguageTag())));
  }

  Future<void> settings() async {
    final locked = connection.phase != Phase.idle;
    final result = await showPanel<Preferences>(
      context,
      SettingsPanel(
        remember: remember,
        mobile: mobile,
        locked: locked,
        rememberSignIns: rememberSignIns,
        store: connection.store,
        signingIn: locked && connection.phase != Phase.connected,
      ),
    );
    if (result == null || !mounted) return;
    setState(() {
      if (!locked) mobile = result.mobile;
      remember = result.remember;
      rememberSignIns = result.rememberSignIns;
    });
    await saveGateway(remember ? editor.read() : null, settingsChanged: true);
  }

  Future<void> profiles() => showPanel<void>(
    context,
    ProfilesPanel(
      host: editor.host.text.trim(),
      onHost: (name) {
        if (connection.phase == Phase.idle) {
          editor.host.text = name;
          editor.editHost();
          connection.clearError();
        }
      },
    ),
  );

  Widget details() {
    final host = editor.host.text.trim();
    return switch (connection.phase) {
      Phase.signIn => SignIn(
        key: GlobalObjectKey(connection.prompt!),
        prompt: connection.prompt!,
        connection: connection,
      ),
      Phase.connecting || Phase.stopping => Padding(
        padding: const EdgeInsets.symmetric(vertical: 30),
        child: Column(
          children: [
            Icon(CupertinoIcons.antenna_radiowaves_left_right, size: 34, color: context.accent),
            const SizedBox(height: 20),
            Text(host, style: heading, textAlign: TextAlign.center),
            const SizedBox(height: 9),
            Message(
              connection.phase == Phase.stopping
                  ? context.strings.closingSession
                  : context.strings.connectingWith(editor.protocol.label),
              error: false,
            ),
          ],
        ),
      ),
      _ => GatewayPanel(
        editor: editor,
        connection: connection,
        connect: toggle,
        mobile: mobile,
        editSharing: settings,
      ),
    };
  }

  Widget layout(BuildContext context, BoxConstraints box) {
    final wide = box.maxWidth >= (context.largeText ? 1020 : 790);
    final margin = wide
        ? (box.maxWidth * .055).clamp(36.0, 64.0)
        : (box.maxWidth < 390 ? 16.0 : 23.0);
    final diameter = wide
        ? (box.maxHeight * .33).clamp(178.0, 232.0)
        : (box.maxHeight * .205).clamp(135.0, 190.0);
    final power = Power(
      phase: connection.phase,
      diameter: diameter,
      onPressed: toggle,
      connectedAt: connection.connectedAt,
    );
    final inset = box.maxWidth - margin * 2 < 380 ? 19.0 : 27.0;
    final controls = Glass(
      child: Padding(
        padding: EdgeInsets.fromLTRB(inset, inset, inset, inset - 6),
        child: details(),
      ),
    );

    return SingleChildScrollView(
      keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
      padding: EdgeInsets.fromLTRB(margin, wide ? 26 : 15, margin, 24),
      child: Center(
        child: ConstrainedBox(
          constraints: BoxConstraints(maxWidth: wide ? 1170 : 475),
          child: Column(
            children: [
              AppHeader(profiles: profiles, onLanguageChanged: changeLanguage, settings: settings),
              if (saveFailed) Message(context.strings.saveSettingsFailed),
              if (connection.storageError case final error?)
                Padding(
                  padding: const EdgeInsets.only(top: 12),
                  child: Message(
                    error == StorageError.read
                        ? context.strings.storageError
                        : context.strings.signInSaveFailed,
                  ),
                ),
              if (wide)
                ConstrainedBox(
                  constraints: BoxConstraints(minHeight: math.max(0, box.maxHeight - 100)),
                  child: Padding(
                    padding: const EdgeInsets.only(top: 28, bottom: 65),
                    child: Row(
                      children: [
                        Expanded(
                          child: Padding(padding: const EdgeInsets.only(bottom: 66), child: power),
                        ),
                        SizedBox(width: (box.maxWidth * .426).clamp(380.0, 442.0), child: controls),
                      ],
                    ),
                  ),
                )
              else ...[
                SizedBox(height: (box.maxHeight * .04).clamp(18.0, 42.0)),
                if (connection.phase != Phase.signIn) ...[
                  power,
                  SizedBox(height: (box.maxHeight * .043).clamp(25.0, 44.0)),
                ],
                controls,
              ],
            ],
          ),
        ),
      ),
    );
  }

  Widget interactive(BuildContext context, Widget? _) {
    // Give the language menu the first Back or Escape during sign-in.
    final canCancel =
        ModalRoute.canPopOf(context) != true &&
        (connection.phase == Phase.signIn || connection.phase == Phase.connecting);
    return PopScope(
      canPop: !canCancel,
      onPopInvokedWithResult: (popped, _) {
        if (!popped && canCancel) connection.stop();
      },
      child: CallbackShortcuts(
        bindings: {
          if (canCancel) const SingleActivator(LogicalKeyboardKey.escape): connection.stop,
          const SingleActivator(LogicalKeyboardKey.comma, meta: true): settings,
          const SingleActivator(LogicalKeyboardKey.comma, control: true): settings,
        },
        child: FocusScope(
          autofocus: true,
          skipTraversal: true,
          child: LayoutBuilder(builder: layout),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final dark = context.dark;
    final systemStyle = dark ? SystemUiOverlayStyle.light : SystemUiOverlayStyle.dark;
    final content = ListenableBuilder(listenable: connection, builder: interactive);
    return CupertinoPageScaffold(
      backgroundColor: dark ? const Color(0xff152850) : const Color(0xffc6e4fb),
      resizeToAvoidBottomInset: false,
      child: AnnotatedRegion<SystemUiOverlayStyle>(
        value: systemStyle.copyWith(
          systemNavigationBarColor: const Color(0x00000000),
          systemNavigationBarIconBrightness: dark ? Brightness.light : Brightness.dark,
          systemNavigationBarContrastEnforced: false,
        ),
        child: Stack(
          fit: StackFit.expand,
          children: [
            if (!context.opaque)
              Image.asset(
                dark ? 'assets/night.webp' : 'assets/day.webp',
                excludeFromSemantics: true,
                fit: BoxFit.cover,
                alignment: const Alignment(-.33, .18),
                gaplessPlayback: true,
              )
            else
              ColoredBox(color: context.surface),
            DefaultTextStyle(
              style: TextStyle(
                color: context.ink,
                fontSize: 16,
                height: 1.3,
                letterSpacing: -.15,
                fontFamily: CupertinoTheme.of(context).textTheme.textStyle.fontFamily,
              ),
              child: SafeArea(
                child: Padding(
                  padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(context).bottom),
                  child: content,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
