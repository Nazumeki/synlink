import 'dart:async';
import 'dart:convert';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:synlink/connection.dart';
import 'package:synlink/sign_in_store.dart';

class _DelayedStore extends SignInStore {
  final result = Completer<SavedSignIn?>();
  int reads = 0;

  @override
  Future<SavedSignIn?> read(SignInScope scope) => ++reads == 1 ? super.read(scope) : result.future;
}

class _Tunnel implements Tunnel {
  final stream = StreamController<SessionEvent>();
  int replies = 0;

  @override
  Stream<SessionEvent> get events => stream.stream;

  @override
  void reply(
    String value, {
    String? password,
    Map<String, dynamic>? session,
    bool remember = false,
  }) {
    replies++;
  }

  @override
  void stop() => stream.close();
}

void main() {
  const store = SignInStore();
  const SignInScope oauth = (
    server: 'vpn.example:8443',
    type: 'auth/httpsOauth2',
    domain: 'campus',
  );
  const SignInScope password = (server: 'vpn.example', type: 'auth/psw', domain: 'campus');
  late Map<String, String> storage;
  setUp(() {
    storage = {};
    FlutterSecureStorage.setMockInitialValues(storage);
  });

  test('a late password read cannot reply to a cancelled tunnel', () async {
    const SignInScope scope = (server: 'vpn.example', type: 'easyconnect', domain: '');
    final delayed = _DelayedStore();
    final tunnel = _Tunnel();
    final connection = Connection((_) => tunnel, store: delayed);
    addTearDown(connection.dispose);
    final secret = SavedSignIn.password(scope, 'student', 'secret');
    await delayed.save(secret);
    final running = connection.connect(const Gateway(host: 'vpn.example'));
    tunnel.stream.add(const Prompt(PromptKind.credentials));
    await Future<void>.delayed(Duration.zero);
    expect(connection.saved.keys.single, scope);
    final reading = connection.answer('', useSaved: true);
    expect(delayed.reads, 2);
    connection.stop();
    delayed.result.complete(secret);
    await reading;
    await running;
    expect(tunnel.replies, 0);
    expect(connection.phase, Phase.idle);
    expect(connection.saved, isEmpty);
  });

  test(
    'binds saved accounts to protocol, authority and provider without identifying keys',
    () async {
      await store.save(SavedSignIn.password(password, 'student', ' secret '));
      expect(storage.keys.single, matches(RegExp(r'^vpn\.[a-f0-9]{64}$')));
      expect((await store.read(password))!.password, ' secret ');
      expect((await store.list()).single.account, 's•••');
      for (final scope in [
        (server: 'vpn.example', type: 'easyconnect', domain: ''),
        (server: 'vpn.example:8443', type: password.type, domain: password.domain),
        (server: 'other.example', type: password.type, domain: password.domain),
        (server: 'vpn.example', type: password.type, domain: 'staff'),
        (server: 'vpn.example', type: oauth.type, domain: password.domain),
      ]) {
        expect(await store.read(scope), isNull);
      }
      storage[oauth.storageKey] = storage[password.storageKey]!;
      await expectLater(store.read(oauth), throwsFormatException);
    },
  );

  test(
    'keeps only permitted session fields, removes stale secrets and forgets selectively',
    () async {
      final now = DateTime.now().millisecondsSinceEpoch ~/ 1000;
      storage['other'] = 'unrelated';
      await store.save(
        SavedSignIn.browser(oauth, {
          ...oauth.fields,
          'sid': 'portal',
          'expires': now + 60,
          'code': 'one-time',
          'ticket': 'one-time',
          'url': 'https://id.example/sign-in',
        }),
      );
      expect(jsonDecode(storage[oauth.storageKey]!), {
        ...oauth.fields,
        'sid': 'portal',
        'expires': now + 60,
      });
      expect((await store.read(oauth))!.info.expires, isNotNull);
      storage[oauth.storageKey] = jsonEncode({...oauth.fields, 'sid': 'old', 'expires': now - 1});
      expect((await store.read(oauth))!.session, isNull);
      expect(jsonDecode(storage[oauth.storageKey]!), oauth.fields);
      await store.save(SavedSignIn.password(password, 'student', 'secret'));
      await store.forget(oauth);
      expect((await store.list()).single.scope, password);
      await store.save(SavedSignIn.browser(oauth));
      await store.forgetAll();
      expect(storage, {'other': 'unrelated'});
    },
  );

  test('refuses mismatched sessions, login codes and other credential types', () {
    expect(
      () => store.save(
        SavedSignIn.browser(oauth, {
          ...oauth.fields,
          'server': 'other.example',
          'sid': 'test',
          'expires': 123,
        }),
      ),
      throwsFormatException,
    );
    expect(() => store.save(SavedSignIn.password(oauth, 'student', 'test')), throwsFormatException);
    expect(
      () => store.save(
        SavedSignIn.password(
          (server: 'vpn.example', type: 'auth/smsCheckCode', domain: 'campus'),
          'student',
          '1234',
        ),
      ),
      throwsFormatException,
    );
    expect(storage, isEmpty);
  });

  test('validates browser callback port, path, method, code and request state', () {
    final prompt = Prompt(PromptKind.browser, url: Uri.parse('https://id.example/login?state=abc'));
    const path = 'https://vpn.example:8443/passport/v1/auth/httpsOauth2';
    expect(prompt.acceptsCallback('$path?code=once&state=abc', oauth), isTrue);
    for (final invalid in [
      'https://vpn.example/passport/v1/auth/httpsOauth2?code=once&state=abc',
      'https://x@vpn.example:8443/passport/v1/auth/httpsOauth2?code=once&state=abc',
      'https://@vpn.example:8443/passport/v1/auth/httpsOauth2?code=once&state=abc',
      'https://vpn.example:8443/other/../passport/v1/auth/httpsOauth2?code=once&state=abc',
      'https://vpn.example:8443/passport/v1/auth/cas?ticket=once&state=abc',
      '$path?code=once',
      '$path?code=once&state=other',
      '$path?code=once&state=abc#fragment',
      '$path?code=once&state=abc&state=abc',
      '$path?code=once&code=twice&state=abc',
      '$path?code=once&ticket=test&state=abc',
      '$path?code=%XX&state=abc',
      '$path?code=once&error=denied&state=abc',
      '$path?code=&state=abc',
    ]) {
      expect(prompt.acceptsCallback(invalid, oauth), isFalse, reason: invalid);
    }
  });
}
