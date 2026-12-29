import 'dart:convert';
import 'dart:io';

import 'package:cupertino_ui/cupertino_ui.dart';
import 'package:file_picker/file_picker.dart';

import 'connection.dart';
import 'design.dart';
import 'native.dart';
import 'saved_sign_ins.dart';
import 'sign_in_store.dart';

Future<T?> showPanel<T>(BuildContext context, Widget panel) {
  final compact = MediaQuery.sizeOf(context).width < 580;
  return showGeneralDialog<T>(
    context: context,
    barrierDismissible: true,
    barrierLabel: context.strings.dismiss,
    barrierColor: const Color(0x55132345),
    transitionDuration: context.motion,
    pageBuilder: (context, animation, secondary) => SafeArea(
      child: Padding(
        padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(context).bottom),
        child: Align(
          alignment: compact ? Alignment.bottomCenter : Alignment.center,
          child: Padding(
            padding: EdgeInsets.all(compact ? 12 : 24),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 480),
              child: Glass(
                thick: true,
                child: DefaultTextStyle(
                  style: TextStyle(
                    color: context.ink,
                    fontSize: 16,
                    height: 1.3,
                    letterSpacing: -.15,
                  ),
                  child: Padding(
                    padding: EdgeInsets.fromLTRB(compact ? 20 : 26, 19, compact ? 20 : 26, 24),
                    child: panel,
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    ),
    transitionBuilder: (context, animation, secondary, child) {
      final curve = animation.drive(CurveTween(curve: Curves.easeOutCubic));
      return FadeTransition(
        opacity: curve,
        child: compact
            ? SlideTransition(
                position: Tween(begin: const Offset(0, .1), end: Offset.zero).animate(curve),
                child: child,
              )
            : ScaleTransition(scale: Tween(begin: .97, end: 1.0).animate(curve), child: child),
      );
    },
  );
}

typedef Preferences = ({bool remember, bool rememberSignIns, String? mobile});

class SettingsPanel extends StatefulWidget {
  const SettingsPanel({
    super.key,
    required this.remember,
    required this.rememberSignIns,
    required this.signingIn,
    required this.store,
    required this.mobile,
    required this.locked,
  });
  final bool remember, rememberSignIns, signingIn, locked;
  final SignInStore store;
  final String? mobile;

  @override
  State<SettingsPanel> createState() => _SettingsPanelState();
}

class _SettingsPanelState extends State<SettingsPanel> {
  static const version = String.fromEnvironment('SYNLINK_VERSION', defaultValue: 'dev');
  late bool remember = widget.remember;
  late bool rememberSignIns = widget.rememberSignIns;
  late bool share = widget.mobile != null;
  late final address = TextEditingController(text: widget.mobile);
  bool invalidAddress = false;

  @override
  void dispose() {
    address.dispose();
    super.dispose();
  }

  void save() {
    final ip = address.text.trim();
    if (share) {
      final parts = InternetAddress.tryParse(ip)?.rawAddress;
      if (parts == null ||
          parts.length != 4 ||
          !(parts[0] == 10 ||
              (parts[0] == 172 && parts[1] >= 16 && parts[1] <= 31) ||
              (parts[0] == 192 && parts[1] == 168))) {
        setState(() => invalidAddress = true);
        return;
      }
    }
    Navigator.of(context).pop<Preferences>((
      remember: remember,
      rememberSignIns: rememberSignIns,
      mobile: share ? ip : null,
    ));
  }

  @override
  Widget build(BuildContext context) => PanelBody(
    footer: ActionButton(
      onPressed: save,
      primary: true,
      padding: const EdgeInsets.symmetric(vertical: 13),
      child: Text(context.strings.done, style: subheading),
    ),
    children: [
      PanelTitle(context.strings.settings),
      const SizedBox(height: 12),
      ToggleRow(
        context.strings.rememberGateway,
        detail: context.strings.rememberDetail,
        value: remember,
        onChanged: (value) => setState(() => remember = value),
      ),
      const SizedBox(height: 12),
      ToggleRow(
        context.strings.rememberSignIns,
        detail: widget.signingIn
            ? context.strings.signInsLocked
            : rememberSignIns
            ? context.strings.signInsDetail
            : context.strings.signInsPaused,
        value: rememberSignIns,
        onChanged: widget.signingIn ? null : (value) => setState(() => rememberSignIns = value),
      ),
      if (!widget.signingIn)
        ActionButton(
          onPressed: () => showPanel<void>(context, SavedSignInsPanel(store: widget.store)),
          child: Row(
            children: [
              Icon(CupertinoIcons.lock_shield, size: 20, color: context.accent),
              const SizedBox(width: 9),
              Expanded(
                child: Text(
                  context.strings.savedSignIns,
                  style: subheading.copyWith(color: context.accent),
                ),
              ),
              Icon(CupertinoIcons.chevron_forward, size: 16, color: context.secondary),
            ],
          ),
        ),
      const SizedBox(height: 12),
      ToggleRow(
        context.strings.shareLan,
        detail: widget.locked ? context.strings.sharingLocked : context.strings.sharingDetail,
        value: share,
        onChanged: widget.locked ? null : (value) => setState(() => share = value),
      ),
      if (share && !widget.locked) ...[
        const SizedBox(height: 14),
        Input(
          label: context.strings.localAddress,
          hint: '192.168.1.20',
          keyboard: TextInputType.numberWithOptions(decimal: true),
          controller: address,
          error: invalidAddress ? context.strings.invalidAddress : null,
          onSubmit: save,
          onChanged: (_) => setState(() => invalidAddress = false),
        ),
        const SizedBox(height: 10),
        Message(context.strings.lanPrivacy, error: false),
      ],
      if (Platform.isAndroid || Platform.isIOS) ...[
        const SizedBox(height: 18),
        Message(context.strings.mobileNotice, error: false),
      ],
      const SizedBox(height: 16),
      Text(
        'Synlink $version',
        style: caption.copyWith(color: context.secondary),
        textAlign: TextAlign.center,
      ),
    ],
  );
}

class ProfilesPanel extends StatefulWidget {
  const ProfilesPanel({super.key, required this.host, required this.onHost});
  final String host;
  final ValueChanged<String> onHost;
  @override
  State<ProfilesPanel> createState() => _ProfilesPanelState();
}

class _ProfilesPanelState extends State<ProfilesPanel> {
  static const clients = {
    'mihomo.yaml': 'Mihomo / Clash Verge Rev',
    'sing-box.json': 'sing-box',
    'v2ray.json': 'V2Ray',
    'xray.json': 'Xray',
    'surge.conf': 'Surge',
    'shadowrocket.conf': 'Shadowrocket',
    'quantumult-x.conf': 'Quantumult X',
  };

  late final host = TextEditingController(text: widget.host);
  final hostFocus = FocusNode();
  bool invalidHost = false;
  String? failed;
  String? saved;
  bool busy = false;

  @override
  void dispose() {
    hostFocus.dispose();
    host.dispose();
    super.dispose();
  }

  Future<void> save(String name) async {
    final server = host.text.trim();
    if (busy) return;
    if (!Gateway.validHost(server)) {
      setState(() => invalidHost = true);
      hostFocus.requestFocus();
      return;
    }
    FocusManager.instance.primaryFocus?.unfocus();
    setState(() {
      busy = true;
      invalidHost = false;
      saved = null;
      failed = null;
    });
    try {
      final profiles = await renderProfiles(server);
      if (!mounted) return;
      widget.onHost(server);
      final uri = await FilePicker.saveFile(
        dialogTitle: context.strings.saveFile(name),
        fileName: name,
        bytes: utf8.encode(profiles[name]!),
      );
      if (uri != null && mounted) setState(() => saved = name);
    } catch (_) {
      if (mounted) setState(() => failed = name);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => PanelBody(
    children: [
      PanelTitle(context.strings.clientProfiles),
      const SizedBox(height: 6),
      Message(context.strings.profileHelp, error: false),
      const SizedBox(height: 18),
      Input(
        label: context.strings.gatewayServer,
        hint: context.largeText ? 'vpn.example' : 'vpn.example.edu',
        controller: host,
        focusNode: hostFocus,
        error: invalidHost ? context.strings.invalidProfileHost : null,
        keyboard: TextInputType.url,
        onChanged: (_) => setState(() {
          invalidHost = false;
          saved = null;
          failed = null;
        }),
      ),
      const SizedBox(height: 16),
      for (final entry in clients.entries) ...[
        ActionButton(
          onPressed: busy ? null : () => save(entry.key),
          padding: const EdgeInsets.symmetric(vertical: 7),
          child: Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(entry.value, style: subheading),
                    Message(
                      saved == entry.key ? context.strings.savedFile(entry.key) : entry.key,
                      error: false,
                    ),
                    if (failed == entry.key) Message(context.strings.saveFileFailed),
                  ],
                ),
              ),
              const SizedBox(width: 9),
              Icon(
                saved == entry.key ? CupertinoIcons.check_mark : CupertinoIcons.square_arrow_down,
                size: 21,
                color: context.accent,
                semanticLabel: context.strings.saveFile(entry.key),
              ),
            ],
          ),
        ),
        if (entry.key != clients.keys.last) Container(height: 1, color: context.divider),
      ],
    ],
  );
}
