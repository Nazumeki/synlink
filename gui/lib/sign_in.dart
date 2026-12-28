import 'dart:convert';
import 'dart:ui' as ui;

import 'package:cupertino_ui/cupertino_ui.dart';
import 'package:url_launcher/url_launcher.dart';

import 'connection.dart';
import 'design.dart';
import 'sign_in_store.dart';

enum _SignInError { image, points, credentials, answer, callback, browser }

class SignIn extends StatefulWidget {
  const SignIn({super.key, required this.prompt, required this.connection});
  final Prompt prompt;
  final Connection connection;

  @override
  State<SignIn> createState() => _SignInState();
}

class _SignInState extends State<SignIn> {
  final input = TextEditingController();
  final password = TextEditingController();
  Connection get connection => widget.connection;
  late bool remember = kind == PromptKind.browser;
  bool manual = false;
  _SignInError? error;
  ui.Image? image;
  final points = <List<int>>[];
  PromptKind get kind => widget.prompt.kind;
  bool get credentials => kind == PromptKind.credentials;

  @override
  void initState() {
    super.initState();
    if (widget.prompt.image != null) loadImage();
  }

  Future<void> loadImage() async {
    try {
      final result = await decodeImageFromList(widget.prompt.image!);
      if (mounted) {
        setState(() => image = result);
      } else {
        result.dispose();
      }
    } catch (_) {
      if (mounted) {
        setState(() => error = _SignInError.image);
      }
    }
  }

  @override
  void dispose() {
    input.dispose();
    password.dispose();
    image?.dispose();
    super.dispose();
  }

  void submit() {
    var value = input.text.trim();
    if (kind == PromptKind.points) {
      if (points.isEmpty || image == null) {
        setState(() => error = _SignInError.points);
        return;
      }
      value = jsonEncode({'coordinates': points, 'width': image!.width, 'height': image!.height});
    }
    if (value.isEmpty || (credentials && password.text.isEmpty)) {
      setState(() => error = credentials ? _SignInError.credentials : _SignInError.answer);
      return;
    }
    if (kind == PromptKind.browser && !widget.prompt.acceptsCallback(value, connection.scope)) {
      setState(() => error = _SignInError.callback);
      return;
    }
    connection.answer(value, password: credentials ? password.text : null, remember: remember);
    password.clear();
    input.clear();
  }

  Future<void> launch() async {
    final url = widget.prompt.url!;
    try {
      if (widget.prompt.safeBrowserUrl &&
          await launchUrl(url, mode: LaunchMode.externalApplication)) {
        return;
      }
    } catch (_) {
      // Never surface a platform error that could include the session URL.
    }
    if (mounted) {
      setState(() => error = _SignInError.browser);
    }
  }

  Widget method(int index, SignInMethod method, {bool resume = false}) {
    final type = switch (method.type) {
      'auth/cas' => 'CAS',
      'auth/httpsOauth2' => 'OAuth 2',
      'auth/psw' => context.strings.password,
      'auth/smsCheckCode' => context.strings.sms,
      _ => method.type,
    };
    final remembered = connection.saved[connection.gateway.scope(method)];
    final name = method.name.isEmpty ? type : method.name;
    if (resume) {
      return ActionButton(
        primary: true,
        onPressed: () => connection.answer('${index + 1}', useSaved: true),
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 13),
        child: Text(
          context.strings.resumeSession(
            [name, if (method.domain.isNotEmpty) method.domain].join(' · '),
          ),
          style: subheading,
          textAlign: TextAlign.center,
        ),
      );
    }
    final subtitle = [
      if (name.toLowerCase() != type.toLowerCase()) type,
      if (method.domain.isNotEmpty) method.domain,
      if (remembered != null)
        remembered.expires == null ? context.strings.savedProvider : context.strings.freshSignIn,
    ].join(' · ');
    return ActionButton(
      onPressed: () => connection.answer('${index + 1}'),
      padding: const EdgeInsets.symmetric(vertical: 13),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(name, style: subheading),
                if (subtitle.isNotEmpty) Message(subtitle, error: false),
              ],
            ),
          ),
          const Icon(CupertinoIcons.chevron_forward, size: 18),
        ],
      ),
    );
  }

  Widget challenge(ui.Image value) {
    final graphic = RawImage(image: value, width: double.infinity, fit: BoxFit.fill);
    if (kind == PromptKind.image) {
      return Align(
        alignment: Alignment.centerLeft,
        child: SizedBox(
          width: value.width.toDouble().clamp(120, 300),
          child: AspectRatio(aspectRatio: value.width / value.height, child: graphic),
        ),
      );
    }
    return AspectRatio(
      aspectRatio: value.width / value.height,
      child: LayoutBuilder(
        builder: (context, box) => Semantics(
          label: context.strings.pointImage,
          child: MouseRegion(
            cursor: SystemMouseCursors.precise,
            child: GestureDetector(
              onTapUp: (tap) {
                final offset = tap.localPosition;
                setState(() {
                  points.add([
                    (offset.dx * value.width / box.maxWidth).floor().clamp(0, value.width - 1),
                    (offset.dy * value.height / box.maxHeight).floor().clamp(0, value.height - 1),
                  ]);
                  error = null;
                });
              },
              child: Stack(
                fit: StackFit.expand,
                children: [
                  graphic,
                  for (final (i, point) in points.indexed)
                    Positioned(
                      left: point[0] / value.width * box.maxWidth - 11,
                      top: point[1] / value.height * box.maxHeight - 11,
                      child: Container(
                        width: 22,
                        height: 22,
                        alignment: Alignment.center,
                        decoration: BoxDecoration(
                          shape: BoxShape.circle,
                          color: const Color(0xff075cca),
                          border: Border.all(color: CupertinoColors.white, width: 1.4),
                        ),
                        child: FittedBox(
                          child: Text(
                            '${i + 1}',
                            style: const TextStyle(
                              fontWeight: FontWeight.w600,
                              color: CupertinoColors.white,
                              fontSize: 13,
                            ),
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
    );
  }

  @override
  Widget build(BuildContext context) {
    final prompt = widget.prompt;
    final strings = context.strings;
    final host = connection.gateway.authority;
    final scope = connection.scope;
    final account = connection.saved[scope]?.account;
    final problem = switch (error) {
      _SignInError.image => strings.imageFailed,
      _SignInError.points => strings.missingPoints,
      _SignInError.credentials => strings.missingCredentials,
      _SignInError.answer => strings.missingAnswer,
      _SignInError.callback => strings.invalidCallback(host),
      _SignInError.browser => strings.browserFailed,
      null => null,
    };
    final label = switch (kind) {
      PromptKind.credentials => strings.username,
      PromptKind.phone => strings.phoneNumber,
      PromptKind.code when prompt.code != null => strings.signInCode(
        prompt.code == 'SMS' ? strings.sms : prompt.code!,
      ),
      PromptKind.browser => strings.callbackUrl,
      _ => strings.verificationCode,
    };
    final title = switch (kind) {
      PromptKind.method => strings.chooseMethod,
      PromptKind.browser => strings.browserSignIn,
      PromptKind.image || PromptKind.points => strings.imageVerification,
      PromptKind.code => strings.verifySignIn,
      _ => strings.signIn,
    };
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(title, style: heading),
        const SizedBox(height: 7),
        Message(
          [host, if (scope != null && scope.domain.isNotEmpty) scope.domain].join(' · '),
          error: false,
        ),
        const SizedBox(height: 19),
        if (kind == PromptKind.method) ...[
          for (final (i, item) in prompt.methods.indexed)
            if (connection.saved[connection.gateway.scope(item)]?.expires != null) ...[
              method(i, item, resume: true),
              const SizedBox(height: 8),
            ],
          for (final remembered in [true, false])
            for (final (i, item) in prompt.methods.indexed)
              if (connection.saved.containsKey(connection.gateway.scope(item)) == remembered)
                method(i, item),
        ] else if (credentials && account != null && !manual) ...[
          ActionButton(
            primary: true,
            onPressed: () => connection.answer('', useSaved: true),
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 13),
            child: Text(strings.signInAs(account), style: subheading, textAlign: TextAlign.center),
          ),
          ActionButton(
            onPressed: () => setState(() => manual = true),
            child: Text(
              strings.anotherAccount,
              style: subheading.copyWith(color: context.accent),
              textAlign: TextAlign.center,
            ),
          ),
        ] else if (kind == PromptKind.browser && !prompt.safeBrowserUrl)
          Message(strings.connectionFailed)
        else ...[
          if (kind == PromptKind.browser) ...[
            Message(strings.browserHelp(prompt.url!.authority), error: false),
            Row(
              children: [
                Expanded(
                  child: ActionButton(
                    onPressed: launch,
                    child: Text(
                      strings.openBrowser,
                      style: subheading.copyWith(color: context.accent),
                    ),
                  ),
                ),
                CopyButton(prompt.url.toString(), label: strings.copySignInLink),
              ],
            ),
            const SizedBox(height: 12),
          ],
          if (kind == PromptKind.points)
            Padding(
              padding: const EdgeInsets.only(bottom: 12),
              child: Message(strings.pointInstructions, error: false),
            ),
          if (image != null) ...[challenge(image!), const SizedBox(height: 12)],
          if (kind == PromptKind.points)
            ActionButton(
              onPressed: points.isEmpty ? null : () => setState(points.removeLast),
              child: Text(strings.undoPoint, style: subheading),
            )
          else
            Input(
              label: label,
              controller: input,
              next: credentials,
              autofocus: kind != PromptKind.browser,
              secret: kind == PromptKind.browser || kind == PromptKind.code,
              keyboard: switch (kind) {
                PromptKind.phone => TextInputType.phone,
                PromptKind.browser => TextInputType.url,
                _ => TextInputType.text,
              },
              onSubmit: credentials ? null : submit,
            ),
          if (credentials) ...[
            const SizedBox(height: 13),
            Input(label: strings.password, controller: password, secret: true, onSubmit: submit),
          ],
          if (connection.canSave &&
              ((credentials && scope?.password == true) ||
                  (kind == PromptKind.browser && scope?.browser == true))) ...[
            const SizedBox(height: 12),
            ToggleRow(
              credentials
                  ? (account == null ? strings.savePassword : strings.replacePassword)
                  : strings.rememberBrowser,
              detail: credentials ? null : strings.rememberBrowserDetail,
              value: remember,
              onChanged: (value) => setState(() => remember = value),
            ),
          ],
          if (problem != null) ...[const SizedBox(height: 12), Message(problem)],
          const SizedBox(height: 21),
          ActionButton(
            primary: true,
            onPressed: submit,
            padding: const EdgeInsets.symmetric(vertical: 13),
            child: Text(credentials ? strings.signIn : strings.continueAction, style: subheading),
          ),
        ],
        const SizedBox(height: 6),
        ActionButton(
          onPressed: connection.stop,
          child: Text(strings.cancel, style: subheading),
        ),
      ],
    );
  }
}
