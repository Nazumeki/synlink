import 'dart:async';
import 'dart:convert';
import 'dart:ui' as ui;

import 'package:cupertino_ui/cupertino_ui.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:shared_preferences_platform_interface/in_memory_shared_preferences_async.dart';
import 'package:shared_preferences_platform_interface/shared_preferences_async_platform_interface.dart';
import 'package:synlink/connection.dart';
import 'package:synlink/main.dart';
import 'package:synlink/sign_in_store.dart';

class TestTunnel implements Tunnel {
  final controller = StreamController<SessionEvent>();
  final replies = <(String, String?)>[];
  Map<String, dynamic>? session;
  bool remember = false;

  @override
  Stream<SessionEvent> get events => controller.stream;

  @override
  void reply(
    String value, {
    String? password,
    Map<String, dynamic>? session,
    bool remember = false,
  }) {
    replies.add((value, password));
    this.session = session;
    this.remember = remember;
  }

  @override
  void stop() => controller.close();
}

void main() {
  late TestTunnel tunnel;
  late Gateway gateway;

  setUp(() {
    FlutterSecureStorage.setMockInitialValues({});
    SharedPreferencesAsyncPlatform.instance = InMemorySharedPreferencesAsync.empty();
    tunnel = TestTunnel();
  });

  Future<void> launch(WidgetTester tester, {double width = 1040, String host = ''}) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = Size(width, width > 700 ? 680 : 820);
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      Synlink(
        initial: Gateway(host: host),
        start: (config) {
          gateway = config;
          return tunnel;
        },
      ),
    );
    await tester.pumpAndSettle();
  }

  final fields = find.byType(CupertinoTextField);
  const store = SignInStore();
  const local = {'socks5': '127.0.0.1:11080', 'http': '127.0.0.1:18888'};
  const SignInScope account = (server: 'vpn.example', type: 'easyconnect', domain: '');
  const SignInScope oauth = (
    server: 'vpn.example:8443',
    type: 'auth/httpsOauth2',
    domain: 'Students',
  );
  const provider = (name: 'Campus SSO', type: 'auth/httpsOauth2', domain: 'Students');
  const other = (name: 'Staff', type: 'auth/httpsOauth2', domain: 'Staff');

  Future<void> openPrompt(WidgetTester tester, Prompt prompt) async {
    await tester.tap(find.text('Connect'));
    tunnel.controller.add(prompt);
    await tester.pumpAndSettle();
  }

  Future<void> disconnect(WidgetTester tester) async {
    await tester.tap(find.text('Disconnect'));
    await tester.pumpAndSettle();
    tunnel = TestTunnel();
  }

  testWidgets(
    'saves only approved passwords after success and reuses them without revealing them',
    (tester) async {
      await launch(tester, host: 'vpn.example');
      await openPrompt(tester, const Prompt(PromptKind.credentials));
      expect(tester.widget<CupertinoSwitch>(find.byType(CupertinoSwitch)).value, isFalse);
      await tester.tap(find.text('Save password on this device'));
      await tester.enterText(fields.first, 'student');
      await tester.enterText(fields.last, ' secret ');
      await tester.tap(find.text('Sign in').last);
      tunnel.controller.add(const Prompt(PromptKind.code, code: 'SMS'));
      await tester.pumpAndSettle();
      expect(await store.list(), isEmpty);
      await tester.enterText(fields, '123456');
      await tester.tap(find.text('Continue'));
      tunnel.controller.add(Connected(local, null));
      await tester.pumpAndSettle();
      expect((await store.read(account))!.password, ' secret ');
      expect((await store.list()).single.account, 's•••');
      final prefs = await SharedPreferencesAsync().getAll();
      expect(prefs.toString(), isNot(matches('student|secret|123456')));
      await disconnect(tester);

      await openPrompt(tester, const Prompt(PromptKind.credentials));
      expect(fields, findsNothing);
      expect(find.text('student'), findsNothing);
      expect(find.text(' secret '), findsNothing);
      expect(tunnel.replies, isEmpty);
      await tester.tap(find.text('Sign in as s•••'));
      await tester.pump();
      expect(tunnel.replies.single, ('student', ' secret '));
      tunnel.controller.add(Connected(local, null));
      await tester.pumpAndSettle();
      await disconnect(tester);

      await openPrompt(tester, const Prompt(PromptKind.credentials));
      await tester.tap(find.text('Use a different account or password'));
      await tester.pumpAndSettle();
      expect(tester.widget<CupertinoTextField>(fields.last).controller!.text, isEmpty);
      await tester.tap(find.text('Replace saved sign-in'));
      await tester.enterText(fields.first, 'new-account');
      await tester.enterText(fields.last, 'wrong');
      await tester.tap(find.text('Sign in').last);
      tunnel.controller.add(Failure.connection);
      unawaited(tunnel.controller.close());
      await tester.pumpAndSettle();
      expect((await store.read(account))!.password, ' secret ');
    },
  );

  testWidgets(
    'automatically saves a confirmed OAuth session and renews only the selected provider',
    (tester) async {
      await launch(tester, host: 'VPN.example');
      await tester.enterText(fields.last, '8443');
      await tester.tap(find.text('aTrust'));
      await openPrompt(tester, const Prompt(PromptKind.method, methods: [provider, other]));
      await tester.tap(find.text('Campus SSO'));
      final browser = Prompt(
        PromptKind.browser,
        url: Uri.parse('https://login.example/start?state=private'),
      );
      tunnel.controller.add(browser);
      await tester.pumpAndSettle();
      expect(tester.widget<CupertinoSwitch>(find.byType(CupertinoSwitch)).value, isTrue);
      const callback =
          'https://vpn.example:8443/passport/v1/auth/httpsOauth2?code=once&state=private';
      await tester.enterText(fields, callback.replaceFirst('private', 'wrong'));
      await tester.tap(find.text('Continue'));
      await tester.pumpAndSettle();
      expect(tunnel.replies, hasLength(1));
      await tester.enterText(fields, callback);
      await tester.ensureVisible(find.text('Continue'));
      await tester.tap(find.text('Continue'));
      expect(tunnel.remember, isTrue);
      expect(await store.list(), isEmpty);
      final session = {
        ...oauth.fields,
        'sid': 'reusable',
        'expires': DateTime.now().millisecondsSinceEpoch ~/ 1000 + 3600,
      };
      tunnel.controller.add(
        SessionEvent.decode(
          jsonEncode({'kind': 'connected', 'endpoints': local, 'session': session}),
        ),
      );
      await tester.pumpAndSettle();
      expect((await store.read(oauth))!.session, session);
      expect(
        (await const FlutterSecureStorage().readAll()).toString(),
        isNot(matches('private|once|login.example')),
      );
      expect(
        (await SharedPreferencesAsync().getAll()).toString(),
        isNot(matches('private|once|reusable')),
      );
      await disconnect(tester);

      await openPrompt(tester, const Prompt(PromptKind.method, methods: [other, provider]));
      expect(tunnel.replies, isEmpty);
      expect(find.text('Resume with Staff'), findsNothing);
      await tester.tap(find.text('Resume with Campus SSO · Students'));
      await tester.pump();
      expect(tunnel.replies.single, ('2', null));
      expect(tunnel.session, session);
      final renewed = {...session, 'sid': 'rotated'};
      tunnel.controller.add(Connected(local, null, session: renewed));
      await tester.pumpAndSettle();
      expect((await store.read(oauth))!.session, renewed);
      await disconnect(tester);

      await openPrompt(tester, const Prompt(PromptKind.method, methods: [provider]));
      await tester.tap(find.text('Resume with Campus SSO · Students'));
      await tester.pump();
      tunnel.controller.add(browser);
      await tester.pumpAndSettle();
      expect((await store.read(oauth))!.session, isNull);
      await tester.tap(find.text('Cancel'));
      await tester.pumpAndSettle();
      expect((await store.list()).single.expires, isNull);
    },
  );

  testWidgets('saved sign-ins can be reviewed and forgotten with confirmation', (tester) async {
    await store.save(SavedSignIn.password(account, 'student', 'private password'));
    await store.save(
      SavedSignIn.browser(oauth, {
        ...oauth.fields,
        'sid': 'session-secret',
        'expires': DateTime.now().millisecondsSinceEpoch ~/ 1000 + 600,
      }),
    );
    await launch(tester, width: 390);
    await tester.tap(find.byIcon(CupertinoIcons.gear_alt));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Saved sign-ins'));
    await tester.pumpAndSettle();
    expect(find.textContaining('session-secret'), findsNothing);
    expect(find.textContaining('private password'), findsNothing);
    expect(find.textContaining('student'), findsNothing);
    expect(find.textContaining('s•••'), findsOneWidget);
    expect(find.textContaining('Session expires'), findsOneWidget);
    expect(find.byIcon(CupertinoIcons.trash), findsNWidgets(2));
    await tester.tap(find.text('Forget all sign-ins'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(await store.list(), hasLength(2));
    await tester.tap(find.byIcon(CupertinoIcons.trash).first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Forget'));
    await tester.pumpAndSettle();
    expect(await store.read(account), isNull);
    expect((await store.list()).single.scope, oauth);
    await tester.tap(find.byIcon(CupertinoIcons.trash));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Forget'));
    await tester.pumpAndSettle();
    expect(find.text('No sign-ins saved on this device.'), findsOneWidget);
  });

  testWidgets('turning off sign-ins pauses reuse and saving without removing existing entries', (
    tester,
  ) async {
    await store.save(SavedSignIn.password(account, 'student', 'old password'));
    await launch(tester, host: 'vpn.example');
    await tester.tap(find.byIcon(CupertinoIcons.gear_alt));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Remember sign-ins'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Done'));
    await tester.pumpAndSettle();
    expect((await loadSettings()).rememberSignIns, isFalse);
    await openPrompt(tester, const Prompt(PromptKind.credentials));
    expect(find.text('Sign in as s•••'), findsNothing);
    expect(find.text('Save password on this device'), findsNothing);
    await tester.enterText(fields.first, 'new user');
    await tester.enterText(fields.last, 'new password');
    await tester.tap(find.text('Sign in').last);
    tunnel.controller.add(Connected(local, null));
    await tester.pumpAndSettle();
    expect((await store.read(account))!.password, 'old password');
    await disconnect(tester);
  });

  testWidgets('cancellation and per-attempt opt-out leave no sign-in behind', (tester) async {
    await launch(tester, host: 'vpn.example');
    await openPrompt(tester, const Prompt(PromptKind.credentials));
    await tester.tap(find.text('Save password on this device'));
    await tester.enterText(fields.first, 'student');
    await tester.enterText(fields.last, 'not saved');
    await tester.tap(find.text('Sign in').last);
    tunnel.controller.add(const Prompt(PromptKind.code, code: 'SMS'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(await store.list(), isEmpty);
    tunnel = TestTunnel();
    await tester.tap(find.text('aTrust'));
    await openPrompt(tester, const Prompt(PromptKind.method, methods: [provider]));
    await tester.tap(find.text('Campus SSO'));
    tunnel.controller.add(Prompt(PromptKind.browser, url: Uri.https('id.example', '/login')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Remember this sign-in'));
    await tester.enterText(
      fields,
      'https://vpn.example/passport/v1/auth/httpsOauth2?code=one-time',
    );
    await tester.tap(find.text('Continue'));
    expect(tunnel.remember, isFalse);
    tunnel.controller.add(Connected(local, null));
    await tester.pumpAndSettle();
    expect(await store.list(), isEmpty);
    await disconnect(tester);
  });

  testWidgets('damaged secure storage never exposes the record or blocks manual sign-in', (
    tester,
  ) async {
    FlutterSecureStorage.setMockInitialValues({account.storageKey: 'unreadable secret'});
    await launch(tester, host: 'vpn.example');
    await openPrompt(tester, const Prompt(PromptKind.credentials));
    expect(find.textContaining('Couldn’t access secure storage'), findsOneWidget);
    expect(find.textContaining('unreadable secret'), findsNothing);
    expect(find.byType(CupertinoSwitch), findsNothing);
    await tester.enterText(fields.first, 'student');
    await tester.enterText(fields.last, 'manual');
    await tester.tap(find.text('Sign in').last);
    expect(tunnel.replies.single, ('student', 'manual'));
    tunnel.controller.add(Connected(local, null));
    await tester.pumpAndSettle();
    expect(find.text('Connected'), findsOneWidget);
    await disconnect(tester);
  });

  testWidgets('failed secure write reports the save failure while leaving the tunnel open', (
    tester,
  ) async {
    FlutterSecureStorage.setMockInitialValues(const {});
    await launch(tester, host: 'vpn.example');
    await openPrompt(tester, const Prompt(PromptKind.credentials));
    await tester.tap(find.text('Save password on this device'));
    await tester.enterText(fields.first, 'student');
    await tester.enterText(fields.last, 'secret');
    await tester.tap(find.text('Sign in').last);
    tunnel.controller.add(Connected(local, null));
    await tester.pumpAndSettle();
    expect(find.text('Connected'), findsOneWidget);
    expect(find.textContaining('Couldn’t save this sign-in'), findsOneWidget);
    expect(find.textContaining('secret'), findsNothing);
    expect((await SharedPreferencesAsync().getAll()).toString(), isNot(contains('secret')));
    await disconnect(tester);
  });

  testWidgets('re-obscures a revealed password on focus loss without losing input', (tester) async {
    await launch(tester, host: 'vpn.example');
    await openPrompt(tester, const Prompt(PromptKind.credentials));
    await tester.enterText(fields.last, 'test password');
    await tester.tap(find.byIcon(CupertinoIcons.eye));
    await tester.pump();
    expect(tester.widget<CupertinoTextField>(fields.last).obscureText, isFalse);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    final field = tester.widget<CupertinoTextField>(fields.last);
    expect(field.obscureText, isTrue);
    expect(field.controller!.text, 'test password');
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
  });

  testWidgets('Chinese sign-in management scrolls at 320 pixels with enlarged text', (
    tester,
  ) async {
    final dispatcher = tester.platformDispatcher;
    dispatcher.textScaleFactorTestValue = 2;
    dispatcher.localesTestValue = const [Locale('zh', 'CN')];
    addTearDown(dispatcher.clearAllTestValues);
    await store.save(
      SavedSignIn.browser(oauth, {
        ...oauth.fields,
        'sid': 'secret',
        'expires': DateTime.now().millisecondsSinceEpoch ~/ 1000 + 600,
      }),
    );
    await launch(tester, width: 320);
    await tester.tap(find.byIcon(CupertinoIcons.gear_alt));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('已保存的登录信息'));
    await tester.tap(find.text('已保存的登录信息'));
    await tester.pumpAndSettle();
    expect(find.textContaining('会话将于'), findsOneWidget);
    await tester.ensureVisible(find.byIcon(CupertinoIcons.trash));
    await tester.tap(find.byIcon(CupertinoIcons.trash));
    await tester.pumpAndSettle();
    await tester.tap(find.text('删除'));
    await tester.pumpAndSettle();
    expect(find.text('本机尚未保存登录信息。'), findsOneWidget);
  });

  Future<void> switchLanguage(WidgetTester tester, String language) async {
    await tester.tap(find.byIcon(CupertinoIcons.globe));
    await tester.pumpAndSettle();
    expect(find.text('en-US'), findsOneWidget);
    expect(find.text('zh-CH'), findsOneWidget);
    expect(find.byIcon(CupertinoIcons.check_mark), findsOneWidget);
    await tester.tap(find.text(language));
    await tester.pumpAndSettle();
  }

  testWidgets('language sits between Profiles and Settings and updates the open gateway form', (
    tester,
  ) async {
    await launch(tester);
    expect(find.text('Synlink'), findsNothing);
    expect(find.image(const AssetImage('assets/synlink.png')), findsNothing);
    final language = tester.getCenter(find.byIcon(CupertinoIcons.globe));
    expect(tester.getCenter(find.byIcon(CupertinoIcons.folder)).dx, greaterThan(520));
    expect(language.dx, greaterThan(tester.getCenter(find.byIcon(CupertinoIcons.folder)).dx));
    expect(language.dx, lessThan(tester.getCenter(find.byIcon(CupertinoIcons.gear_alt)).dx));
    await tester.enterText(fields.last, '8443');
    await tester.tap(find.text('aTrust'));
    await tester.tap(find.text('Connect'));
    await tester.pumpAndSettle();
    await switchLanguage(tester, '简体中文');
    expect(find.text('未连接'), findsOneWidget);
    expect(find.text('请输入校园网关的主机名。'), findsOneWidget);
    expect(find.text('8443'), findsOneWidget);
    expect(find.text('本地代理'), findsOneWidget);
    expect(await SharedPreferencesAsync().getAll(), {'language': 'zh-CH'});
    expect((await loadSettings()).locale, const Locale('zh', 'CH'));
    await switchLanguage(tester, 'English');
    expect(find.text('Enter your campus gateway.'), findsOneWidget);
    expect((await loadSettings()).locale, const Locale('en', 'US'));
    await tester.enterText(fields.first, 'vpn.example');
    await tester.tap(find.text('Connect'));
    await tester.pump();
    expect(gateway.protocol, Protocol.atrust);
    expect(gateway.port, 8443);
    tunnel.stop();
    await tester.pumpAndSettle();
  });

  testWidgets('switches language during sign-in and keeps the session and credentials', (
    tester,
  ) async {
    await launch(tester, width: 390, host: 'vpn.example');
    await tester.tap(find.text('Connect'));
    tunnel.controller.add(const Prompt(PromptKind.credentials));
    await tester.pumpAndSettle();
    await tester.enterText(fields.first, 'student');
    await tester.tap(find.text('Sign in').last);
    await tester.pumpAndSettle();
    await switchLanguage(tester, '简体中文');
    expect(find.text('请输入用户名和密码。'), findsOneWidget);
    expect(find.text('用户名'), findsOneWidget);
    expect(find.text('密码'), findsOneWidget);
    await tester.enterText(fields.last, 'secret');
    await switchLanguage(tester, 'English');
    expect(tester.widget<CupertinoTextField>(fields.last).obscureText, isTrue);
    await tester.tap(find.text('Sign in').last);
    expect(tunnel.replies.single, ('student', 'secret'));
    tunnel.controller.add(const Prompt(PromptKind.code, code: 'SMS'));
    await tester.pumpAndSettle();
    await switchLanguage(tester, '简体中文');
    expect(find.text('短信验证码'), findsOneWidget);
    await tester.enterText(fields, '0123');
    await tester.tap(find.text('继续'));
    tunnel.controller.add(
      Connected({'socks5': '127.0.0.1:11080', 'http': '127.0.0.1:18888'}, null),
    );
    await tester.pumpAndSettle();
    expect(find.text('已连接'), findsOneWidget);
    await switchLanguage(tester, 'English');
    expect(find.text('Connected'), findsOneWidget);
    expect(tunnel.controller.isClosed, isFalse);
    await tester.tap(find.text('Disconnect'));
    await tester.pumpAndSettle();
    expect(tunnel.controller.isClosed, isTrue);
  });

  testWidgets('localized panels and language preference are independent of gateway storage', (
    tester,
  ) async {
    tester.platformDispatcher.localesTestValue = const [Locale('zh', 'CN')];
    addTearDown(tester.platformDispatcher.clearLocalesTestValue);
    await launch(tester, width: 360);
    expect(find.text('未连接'), findsOneWidget);
    await tester.tap(find.byIcon(CupertinoIcons.folder));
    await tester.pumpAndSettle();
    expect(find.text('客户端分流配置'), findsOneWidget);
    await tester.tap(find.text('sing-box'));
    await tester.pumpAndSettle();
    expect(find.text('请输入网关主机名，省略协议和端口。'), findsOneWidget);
    await tester.tap(find.byIcon(CupertinoIcons.xmark_circle_fill));
    await tester.pumpAndSettle();
    await tester.tap(find.byIcon(CupertinoIcons.gear_alt));
    await tester.pumpAndSettle();
    expect(find.text('记住网关'), findsOneWidget);
    await tester.tap(find.text('记住网关'));
    await tester.tap(find.text('完成'));
    await tester.pumpAndSettle();
    await switchLanguage(tester, 'English');
    expect(await SharedPreferencesAsync().getAll(), {
      'rememberGateway': false,
      'rememberSignIns': true,
      'language': 'en-US',
    });
    final settings = await loadSettings();
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pumpWidget(Synlink(remember: settings.remember, locale: settings.locale));
    await tester.pumpAndSettle();
    expect(find.text('Disconnected'), findsOneWidget);
  });

  testWidgets('language menu works at 320 pixels with large text and reduced motion', (
    tester,
  ) async {
    final dispatcher = tester.platformDispatcher;
    dispatcher.textScaleFactorTestValue = 2;
    dispatcher.platformBrightnessTestValue = Brightness.dark;
    dispatcher.accessibilityFeaturesTestValue = const FakeAccessibilityFeatures(
      highContrast: true,
      disableAnimations: true,
    );
    addTearDown(dispatcher.clearAllTestValues);
    await launch(tester, width: 320);
    await switchLanguage(tester, '简体中文');
    expect(find.text('网关'), findsOneWidget);
    await switchLanguage(tester, 'English');
    expect(find.text('Gateway'), findsOneWidget);
  });

  testWidgets('keyboard users can choose a language and dismiss the menu', (tester) async {
    await launch(tester);
    Future<void> key(LogicalKeyboardKey key) async {
      await tester.sendKeyEvent(key);
      await tester.pumpAndSettle();
    }

    await key(LogicalKeyboardKey.tab);
    await key(LogicalKeyboardKey.tab);
    await key(LogicalKeyboardKey.enter);
    expect(find.text('en-US'), findsOneWidget);
    await key(LogicalKeyboardKey.escape);
    expect(find.text('en-US'), findsNothing);
    await key(LogicalKeyboardKey.enter);
    await key(LogicalKeyboardKey.end);
    await key(LogicalKeyboardKey.enter);
    expect(find.text('未连接'), findsOneWidget);
  });

  testWidgets('Back dismisses the language menu before cancelling sign-in', (tester) async {
    await launch(tester, host: 'vpn.example');
    await tester.tap(find.text('Connect'));
    tunnel.controller.add(const Prompt(PromptKind.credentials));
    await tester.pumpAndSettle();
    await tester.tap(find.byIcon(CupertinoIcons.globe));
    await tester.pumpAndSettle();
    expect(find.text('en-US'), findsOneWidget);
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(find.text('en-US'), findsNothing);
    expect(find.text('Username'), findsOneWidget);
    expect(tunnel.controller.isClosed, isFalse);
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(tunnel.controller.isClosed, isTrue);
  });

  testWidgets('validates gateway and port before prompting and remembers only gateway settings', (
    tester,
  ) async {
    await launch(tester);
    await tester.tap(find.text('Connect'));
    await tester.pumpAndSettle();
    expect(find.text('Enter your campus gateway.'), findsOneWidget);
    await tester.enterText(fields.first, 'https://vpn.example');
    await tester.tap(find.text('Connect'));
    await tester.pumpAndSettle();
    expect(find.text('Use a hostname without a scheme or port.'), findsOneWidget);
    await tester.enterText(fields.first, ' vpn.example ');
    await tester.enterText(fields.last, '65536');
    await tester.tap(find.text('Connect'));
    await tester.pumpAndSettle();
    expect(find.text('Use 1–65535.'), findsOneWidget);
    await tester.enterText(fields.last, '8443');
    await tester.tap(find.text('aTrust'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Connect'));
    tunnel.controller.add(const Prompt(PromptKind.credentials));
    await tester.pumpAndSettle();
    expect(gateway.host, 'vpn.example');
    expect(gateway.protocol, Protocol.atrust);
    expect(gateway.port, 8443);
    expect(find.text('Cancel'), findsOneWidget);
    expect(tester.widget<CupertinoTextField>(fields.last).obscureText, isTrue);
    await tester.enterText(fields.first, 'student');
    await tester.enterText(fields.last, ' secret ');
    await tester.tap(find.text('Sign in').last);
    await tester.pump();
    expect(tunnel.replies.single, ('student', ' secret '));
    final prefs = await SharedPreferencesAsync().getAll();
    expect(jsonDecode(prefs['gateway'] as String), {
      'host': 'vpn.example',
      'port': 8443,
      'protocol': 'atrust',
    });
    expect(prefs, hasLength(1));
    tunnel.controller.add(const Prompt(PromptKind.code, code: 'SMS'));
    await tester.pumpAndSettle();
    expect(find.text('SMS code'), findsOneWidget);
    expect(find.text('student'), findsNothing);
    await tester.enterText(fields, '0123');
    await tester.tap(find.text('Continue'));
    tunnel.controller.add(
      Connected({'socks5': '127.0.0.1:11080', 'http': '127.0.0.1:18888'}, null),
    );
    await tester.pumpAndSettle();
    expect(tunnel.replies.last, ('0123', null));
    expect(find.text('Connected'), findsOneWidget);
    expect(find.text('vpn.example:8443'), findsOneWidget);
    await tester.tap(find.text('Disconnect'));
    await tester.pumpAndSettle();
    expect(tunnel.controller.isClosed, isTrue);
    expect(find.text('Disconnected'), findsOneWidget);
    expect(find.text('vpn.example'), findsOneWidget);
  });

  testWidgets('preserves form input across rotation and cancels from the system back button', (
    tester,
  ) async {
    await launch(tester, width: 390, host: 'vpn.example');
    await tester.tap(find.text('Connect'));
    tunnel.controller.add(const Prompt(PromptKind.credentials));
    await tester.pumpAndSettle();
    expect(find.text('Cancel'), findsOneWidget);
    await tester.enterText(fields.first, 'campus-user');
    await tester.enterText(fields.last, 'password');
    tester.view.physicalSize = const Size(1024, 640);
    await tester.pumpAndSettle();
    expect(tester.widget<CupertinoTextField>(fields.first).controller!.text, 'campus-user');
    expect(tester.widget<CupertinoTextField>(fields.last).controller!.text, 'password');
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(tunnel.controller.isClosed, isTrue);
    expect(find.text('Disconnected'), findsOneWidget);
  });

  testWidgets('settings show the build version', (tester) async {
    const version = String.fromEnvironment('SYNLINK_VERSION', defaultValue: 'dev');
    await launch(tester);
    await tester.tap(find.byIcon(CupertinoIcons.gear_alt));
    await tester.pumpAndSettle();
    expect(find.text('Synlink $version'), findsOneWidget);
  });

  testWidgets('opting out of storage persists and sharing lasts only one session', (tester) async {
    await SharedPreferencesAsync().setString(
      'gateway',
      jsonEncode(const Gateway(host: 'old.example').settings),
    );
    await launch(tester, host: 'new.example');
    await tester.tap(find.byIcon(CupertinoIcons.gear_alt));
    await tester.pumpAndSettle();
    await tester.tap(find.byType(CupertinoSwitch).first);
    await tester.tap(find.byType(CupertinoSwitch).last);
    await tester.pumpAndSettle();
    await tester.enterText(fields.last, '203.0.113.2');
    await tester.tap(find.text('Done'));
    await tester.pumpAndSettle();
    expect(find.text('Enter a private IPv4 address on this device.'), findsOneWidget);
    await tester.enterText(fields.last, '192.168.0.22');
    await tester.tap(find.text('Done'));
    await tester.pumpAndSettle();
    expect(find.text('Share on 192.168.0.22'), findsOneWidget);
    final settings = await loadSettings();
    expect(settings.remember, isFalse);
    expect(settings.gateway.host, isEmpty);
    await tester.tap(find.text('Connect'));
    tunnel.controller.add(const Prompt(PromptKind.credentials));
    await tester.pumpAndSettle();
    expect(gateway.mobile, '192.168.0.22');
    expect(await SharedPreferencesAsync().getAll(), {
      'rememberGateway': false,
      'rememberSignIns': true,
    });
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(find.textContaining('192.168.0.22'), findsNothing);
  });

  testWidgets('offers all seven profiles and rejects invalid servers locally', (tester) async {
    await launch(tester, width: 360);
    await tester.tap(find.byIcon(CupertinoIcons.folder));
    await tester.pumpAndSettle();
    expect(find.byIcon(CupertinoIcons.square_arrow_down), findsNWidgets(7));
    await tester.tap(find.text('sing-box'));
    await tester.pumpAndSettle();
    expect(find.text('Enter a gateway hostname without a scheme or port.'), findsOneWidget);
    await tester.tap(find.byIcon(CupertinoIcons.xmark_circle_fill));
    await tester.pumpAndSettle();
    expect(find.text('Client profiles'), findsNothing);
  });

  testWidgets('keyboard cancellation works for a pending request', (tester) async {
    await launch(tester, host: 'vpn.example');
    await tester.tap(find.text('Connect'));
    await tester.pump();
    expect(find.text('Connecting…'), findsOneWidget);
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(tunnel.controller.isClosed, isTrue);
    expect(find.text('Disconnected'), findsOneWidget);
  });

  testWidgets('large text, keyboard insets and a narrow dark window remain usable', (tester) async {
    final dispatcher = tester.platformDispatcher;
    dispatcher.textScaleFactorTestValue = 2;
    dispatcher.platformBrightnessTestValue = Brightness.dark;
    dispatcher.accessibilityFeaturesTestValue = const FakeAccessibilityFeatures(
      highContrast: true,
      disableAnimations: true,
    );
    addTearDown(dispatcher.clearAllTestValues);
    await launch(tester, width: 320);
    await tester.ensureVisible(fields.first);
    await tester.enterText(fields.first, 'vpn.example');
    tester.view.viewInsets = const FakeViewPadding(bottom: 360);
    await tester.pumpAndSettle();
    await tester.testTextInput.receiveAction(TextInputAction.done);
    tunnel.controller.add(const Prompt(PromptKind.credentials));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('Cancel'));
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(find.text('Disconnected'), findsOneWidget);
  });

  testWidgets('browser sign-in checks the callback host and the retry path', (tester) async {
    await launch(tester, host: 'vpn.example');
    await tester.tap(find.text('aTrust'));
    await tester.tap(find.text('Connect'));
    tunnel.controller.add(
      SessionEvent.decode(
        jsonEncode({
          'kind': 'method',
          'methods': [
            {'name': 'Campus account', 'domain': 'Students', 'type': 'auth/cas'},
          ],
        }),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('Campus account'));
    expect(tunnel.replies.single, ('1', null));
    tunnel.controller.add(Prompt(PromptKind.browser, url: Uri.https('vpn.example', '/cas')));
    await tester.pumpAndSettle();
    await tester.enterText(fields, 'https://wrong.example/callback');
    await tester.tap(find.text('Continue'));
    await tester.pumpAndSettle();
    expect(
      find.text('Paste the complete HTTPS callback for vpn.example from this sign-in.'),
      findsOneWidget,
    );
    const callback = 'https://vpn.example/passport/v1/auth/cas?ticket=one-time';
    await tester.enterText(fields, callback);
    await tester.tap(find.text('Continue'));
    expect(tunnel.replies.last, (callback, null));
    tunnel.controller.add(Failure.connection);
    unawaited(tunnel.controller.close());
    await tester.pumpAndSettle();
    expect(find.textContaining('Connection failed.'), findsOneWidget);
    await switchLanguage(tester, '简体中文');
    expect(find.textContaining('连接失败'), findsOneWidget);
    await tester.enterText(fields.first, 'new.example');
    await tester.pumpAndSettle();
    expect(find.textContaining('连接失败'), findsNothing);
  });

  testWidgets('leaving for a browser keeps sign-in open until the engine detaches', (tester) async {
    await launch(tester, host: 'vpn.example');
    await tester.tap(find.text('Connect'));
    tunnel.controller.add(Prompt(PromptKind.browser, url: Uri.https('vpn.example', '/cas')));
    await tester.pumpAndSettle();
    final binding = tester.binding;
    binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    binding.handleAppLifecycleStateChanged(AppLifecycleState.hidden);
    binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    expect(tunnel.controller.isClosed, isFalse);
    binding.handleAppLifecycleStateChanged(AppLifecycleState.detached);
    expect(tunnel.controller.isClosed, isTrue);
    binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.text('Disconnected'), findsOneWidget);
  });

  testWidgets('copies a proxy endpoint and only exposes the sharing link on request', (
    tester,
  ) async {
    final messenger = tester.binding.defaultBinaryMessenger;
    String? copied;
    messenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'Clipboard.setData') copied = call.arguments['text'];
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(SystemChannels.platform, null));
    await launch(tester, host: 'vpn.example');
    await tester.tap(find.byIcon(CupertinoIcons.doc_on_doc).first);
    await tester.pumpAndSettle();
    expect(copied, '127.0.0.1:11080');
    expect(find.byIcon(CupertinoIcons.check_mark), findsOneWidget);
    await tester.pump(const Duration(seconds: 2));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Connect'));
    tunnel.controller.add(
      Connected({
        'socks5': '127.0.0.1:11080',
        'http': '127.0.0.1:18888',
        'link': 'ss://private',
        'mobile': '192.168.0.22:18388',
      }, null),
    );
    await tester.pumpAndSettle();
    expect(find.textContaining('192.168.0.22'), findsNothing);
    await tester.tap(find.text('Share with a phone'));
    await tester.pumpAndSettle();
    expect(find.text('192.168.0.22:18388'), findsOneWidget);
    await tester.tap(find.byIcon(CupertinoIcons.doc_on_doc).last);
    await tester.pumpAndSettle();
    expect(copied, 'ss://private');
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.textContaining('192.168.0.22'), findsNothing);
    expect(find.text('Share with a phone'), findsOneWidget);
    await tester.tap(find.text('Disconnect'));
    await tester.pumpAndSettle();
    expect(find.textContaining('192.168.0.22'), findsNothing);
    expect(find.text('Share with a phone'), findsNothing);
  });

  testWidgets('maps point gestures to original image pixels and lets the user undo', (
    tester,
  ) async {
    final challenge = await tester.runAsync(() async {
      final image = await createTestImage(width: 160, height: 80);
      final data = await image.toByteData(format: ui.ImageByteFormat.png);
      image.dispose();
      return data!.buffer.asUint8List();
    });
    await launch(tester, host: 'vpn.example');
    await tester.tap(find.text('Connect'));
    tunnel.controller.add(Prompt(PromptKind.points, image: challenge));
    await tester.pumpAndSettle();
    final graphic = find.byWidgetPredicate(
      (widget) => widget is RawImage && widget.image?.width == 160 && widget.image?.height == 80,
    );
    // Image decoding happens on the engine's worker thread, outside the fake test clock.
    for (var i = 0; i < 100 && graphic.evaluate().isEmpty; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 10)));
      await tester.pump();
    }
    final bounds = tester.getRect(graphic);
    await tester.tapAt(bounds.topLeft + Offset(bounds.width * .252, bounds.height * .252));
    await tester.pump();
    await tester.tapAt(bounds.center);
    await tester.pump();
    await tester.tap(find.text('Undo last point'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Continue'));
    expect(jsonDecode(tunnel.replies.single.$1), {
      'coordinates': [
        [40, 20],
      ],
      'width': 160,
      'height': 80,
    });
    tunnel.stop();
    await tester.pumpAndSettle();
  });
}
