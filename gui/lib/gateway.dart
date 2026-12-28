import 'package:cupertino_ui/cupertino_ui.dart';

import 'connection.dart';
import 'design.dart';

class GatewayEditor extends ChangeNotifier {
  GatewayEditor(Gateway initial)
    : host = TextEditingController(text: initial.host),
      port = TextEditingController(text: initial.port.toString()),
      protocol = initial.protocol;

  final TextEditingController host, port;
  final hostFocus = FocusNode();
  final portFocus = FocusNode();
  Protocol protocol;
  bool invalidHost = false, invalidPort = false;

  Gateway? read({String? mobile, bool validate = false}) {
    final name = host.text.trim();
    final number = int.tryParse(port.text.trim(), radix: 10);
    final valid = Gateway.validHost(name);
    final validPort = number != null && number >= 1 && number <= 65535;
    if (validate) {
      invalidHost = !valid;
      invalidPort = !validPort;
      if (!valid) {
        hostFocus.requestFocus();
      } else if (!validPort) {
        portFocus.requestFocus();
      }
      notifyListeners();
    }
    if (!valid || !validPort) return null;
    return Gateway(host: name, port: number, protocol: protocol, mobile: mobile);
  }

  void editHost() {
    if (!invalidHost) return;
    invalidHost = false;
    notifyListeners();
  }

  void editPort() {
    if (!invalidPort) return;
    invalidPort = false;
    notifyListeners();
  }

  void select(Protocol value) {
    protocol = value;
    notifyListeners();
  }

  @override
  void dispose() {
    host.dispose();
    port.dispose();
    hostFocus.dispose();
    portFocus.dispose();
    super.dispose();
  }
}

class GatewayPanel extends StatefulWidget {
  const GatewayPanel({
    super.key,
    required this.editor,
    required this.connection,
    required this.connect,
    required this.mobile,
    required this.editSharing,
  });

  final GatewayEditor editor;
  final Connection connection;
  final VoidCallback connect, editSharing;
  final String? mobile;

  @override
  State<GatewayPanel> createState() => _GatewayPanelState();
}

class _GatewayPanelState extends State<GatewayPanel> {
  bool showHelp = false;

  @override
  Widget build(BuildContext context) =>
      ListenableBuilder(listenable: widget.editor, builder: (context, _) => content(context));

  Widget content(BuildContext context) {
    final strings = context.strings;
    final editor = widget.editor;
    final protocol = editor.protocol;
    final mobile = widget.mobile;
    final endpoints = widget.connection.endpoints;
    final error = switch (widget.connection.error) {
      Failure.start => strings.startFailed,
      Failure.connection => strings.connectionFailed,
      Failure.proxy => strings.proxyFailed,
      Failure.disconnected => strings.tunnelDisconnected,
      Failure.untrustedGateway => strings.untrustedGateway,
      Failure.timeout => strings.gatewayTimeout,
      Failure.clientCertificate => strings.clientCertificate,
      Failure.noSignInMethod => strings.noSignInMethod,
      null => null,
    };
    final large = context.largeText;
    final online = endpoints != null;
    final hostInput = Input(
      label: strings.server,
      hint: large ? 'vpn.example' : 'vpn.example.edu',
      controller: editor.host,
      error: editor.invalidHost
          ? (editor.host.text.trim().isEmpty ? strings.missingGateway : strings.invalidHost)
          : null,
      focusNode: editor.hostFocus,
      keyboard: TextInputType.url,
      onSubmit: widget.connect,
      onChanged: (_) {
        editor.editHost();
        widget.connection.clearError();
      },
    );
    final portInput = Input(
      label: strings.port,
      controller: editor.port,
      error: editor.invalidPort ? strings.invalidPort : null,
      focusNode: editor.portFocus,
      keyboard: TextInputType.number,
      onSubmit: widget.connect,
      onChanged: (_) {
        editor.editPort();
        widget.connection.clearError();
      },
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: [
        Text(strings.gateway, style: heading),
        const SizedBox(height: 17),
        if (online) ...[
          Text('${editor.host.text.trim()}:${editor.port.text.trim()}', style: subheading),
          const SizedBox(height: 5),
          Message(strings.splitRouting(protocol.label), error: false),
        ] else ...[
          CupertinoSlidingSegmentedControl<Protocol>(
            groupValue: protocol,
            proportionalWidth: large,
            backgroundColor: context.ink.withValues(alpha: .105),
            thumbColor: context.dark ? const Color(0xff405574) : CupertinoColors.white,
            padding: const EdgeInsets.all(4),
            children: {
              for (final choice in Protocol.values)
                choice: Padding(
                  padding: const EdgeInsets.all(8),
                  child: FittedBox(
                    fit: BoxFit.scaleDown,
                    child: Text(
                      choice.label,
                      style: TextStyle(
                        fontSize: 15,
                        letterSpacing: -.15,
                        color: context.ink,
                        fontWeight: protocol == choice ? FontWeight.w600 : FontWeight.w400,
                      ),
                    ),
                  ),
                ),
            },
            onValueChanged: (value) {
              if (value == null) return;
              editor.select(value);
              widget.connection.clearError();
            },
          ),
          const SizedBox(height: 18),
          if (large) ...[
            hostInput,
            const SizedBox(height: 10),
            portInput,
          ] else
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Expanded(child: hostInput),
                const SizedBox(width: 12),
                SizedBox(width: 89, child: portInput),
              ],
            ),
          if (mobile != null)
            ActionButton(
              onPressed: widget.editSharing,
              child: Row(
                children: [
                  Icon(CupertinoIcons.wifi, color: context.accent, size: 19),
                  const SizedBox(width: 9),
                  Expanded(
                    child: Text(
                      strings.shareOn(mobile),
                      style: caption.copyWith(color: context.accent),
                    ),
                  ),
                  const Icon(CupertinoIcons.chevron_right, size: 15),
                ],
              ),
            ),
          if (error != null) ...[const SizedBox(height: 14), Message(error)],
        ],
        const SizedBox(height: 23),
        Container(height: 1, color: context.divider),
        const SizedBox(height: 12),
        Row(
          children: [
            Expanded(child: Text(strings.localProxies, style: heading)),
            ActionButton(
              label: showHelp ? strings.hideProxyHelp : strings.showProxyHelp,
              onPressed: () => setState(() => showHelp = !showHelp),
              child: Icon(CupertinoIcons.info_circle, size: 20, color: context.secondary),
            ),
          ],
        ),
        if (showHelp) ...[
          Message(strings.proxyHelp, error: false),
          const SizedBox(height: 12),
          Message(strings.proxyPrivacy, error: false),
          const SizedBox(height: 10),
        ],
        _Endpoint(
          icon: CupertinoIcons.arrow_right_arrow_left,
          name: 'SOCKS5',
          address: endpoints?.socks5 ?? '127.0.0.1:11080',
        ),
        _Endpoint(
          icon: CupertinoIcons.link,
          name: 'HTTP',
          address: endpoints?.http ?? '127.0.0.1:18888',
        ),
        if (endpoints?.link != null) _Sharing(endpoints!),
      ],
    );
  }
}

class _Endpoint extends StatelessWidget {
  const _Endpoint({required this.icon, required this.name, required this.address});
  final String name, address;
  final IconData icon;

  @override
  Widget build(BuildContext context) {
    final label = Text(name, style: subheading.copyWith(fontWeight: FontWeight.w500));
    final copy = CopyButton(address, label: context.strings.copyAddress(name));
    final text = Text(
      address,
      style: TextStyle(
        color: context.ink,
        fontSize: 15,
        letterSpacing: .1,
        fontFeatures: const [FontFeature.tabularFigures()],
      ),
    );
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 3),
      child: LayoutBuilder(
        builder: (context, box) {
          final scale = MediaQuery.textScalerOf(context).scale(16) / 16;
          if (box.maxWidth < 49 + 190 * scale) {
            return Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(child: label),
                    copy,
                  ],
                ),
                text,
              ],
            );
          }
          return Row(
            children: [
              if (box.maxWidth >= 81 + 210 * scale) ...[
                Icon(icon, size: 20, color: context.secondary),
                const SizedBox(width: 12),
              ],
              Expanded(
                child: Wrap(
                  alignment: WrapAlignment.spaceBetween,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  spacing: 8,
                  runSpacing: 2,
                  children: [label, text],
                ),
              ),
              const SizedBox(width: 5),
              copy,
            ],
          );
        },
      ),
    );
  }
}

class _Sharing extends StatefulWidget {
  const _Sharing(this.endpoints);
  final Connected endpoints;
  @override
  State<_Sharing> createState() => _SharingState();
}

class _SharingState extends State<_Sharing> {
  bool visible = false;
  late final AppLifecycleListener lifecycle;

  @override
  void initState() {
    super.initState();
    lifecycle = AppLifecycleListener(
      onInactive: () {
        if (visible) setState(() => visible = false);
      },
    );
  }

  @override
  void dispose() {
    lifecycle.dispose();
    final qr = widget.endpoints.qr;
    if (qr != null) MemoryImage(qr).evict();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Column(
    children: [
      const SizedBox(height: 12),
      Container(height: 1, color: context.divider),
      const SizedBox(height: 10),
      ActionButton(
        onPressed: () => setState(() => visible = !visible),
        child: Row(
          children: [
            const Icon(CupertinoIcons.qrcode, size: 22),
            const SizedBox(width: 12),
            Expanded(
              child: Text(
                visible ? context.strings.hideSharing : context.strings.shareWithPhone,
                style: subheading,
              ),
            ),
            Icon(visible ? CupertinoIcons.chevron_up : CupertinoIcons.chevron_down, size: 16),
          ],
        ),
      ),
      if (visible) ...[
        Message(context.strings.sharingPrivacy, error: false),
        if (widget.endpoints.qr != null)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 12),
            child: Image.memory(
              widget.endpoints.qr!,
              width: 208,
              semanticLabel: context.strings.privateQr,
              filterQuality: FilterQuality.none,
            ),
          ),
        Row(
          children: [
            Expanded(child: Text(widget.endpoints.mobile!, style: caption)),
            CopyButton(widget.endpoints.link!, label: context.strings.copyShadowsocksLink),
          ],
        ),
      ],
    ],
  );
}
