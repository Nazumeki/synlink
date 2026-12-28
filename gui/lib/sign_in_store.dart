import 'dart:convert';

import 'package:crypto/crypto.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

// The authority includes any non-default port. EasyConnect has its own type
// and aTrust distinguishes providers by the gateway's type and login domain.
typedef SignInScope = ({String server, String type, String domain});

extension SignInScopeFields on SignInScope {
  bool get browser => type == 'auth/httpsOauth2' || type == 'auth/cas';
  bool get password => type == 'easyconnect' || type == 'auth/psw';
  Map<String, String> get fields => {'server': server, 'type': type, 'domain': domain};

  // Key names can be visible to the platform's keyring.
  String get storageKey => 'vpn.${sha256.convert(utf8.encode(jsonEncode(fields)))}';
}

/// Only this description reaches the account list and sign-in widgets.
typedef SignInInfo = ({SignInScope scope, String? account, DateTime? expires});

class SavedSignIn {
  SavedSignIn.password(this.scope, this.username, this.password) : session = null;
  SavedSignIn.browser(this.scope, [this.session]) : username = null, password = null;

  final SignInScope scope;
  final String? username, password;
  final Map<String, dynamic>? session;

  SignInInfo get info => (
    scope: scope,
    account: username == null ? null : '${String.fromCharCode(username!.runes.first)}•••',
    expires: session == null
        ? null
        : DateTime.fromMillisecondsSinceEpoch(session!['expires'] * 1000),
  );

  // Allowlist every field. Never persist an entire gateway response or prompt.
  Map<String, dynamic> _fields() {
    if (scope.password && username?.isNotEmpty == true && password?.isNotEmpty == true) {
      return {...scope.fields, 'username': username, 'password': password};
    }
    if (scope.browser && username == null && password == null) {
      final data = session;
      if (data == null) return scope.fields;
      if (data case {'sid': String sid, 'expires': int expires}) {
        if (sid.isNotEmpty && scope.fields.entries.every((e) => data[e.key] == e.value)) {
          return {...scope.fields, 'sid': sid, 'expires': expires};
        }
      }
    }
    throw const FormatException('Invalid saved sign-in');
  }
}

class SignInStore {
  const SignInStore();

  static const _storage = FlutterSecureStorage(
    aOptions: AndroidOptions(resetOnError: false, migrateOnAlgorithmChange: false),
    iOptions: IOSOptions(
      accountName: 'io.github.nazumeki.synlink',
      accessibility: KeychainAccessibility.unlocked_this_device,
    ),
    // Desktop builds are ad hoc signed, with no shared keychain group.
    mOptions: MacOsOptions(
      accountName: 'io.github.nazumeki.synlink',
      usesDataProtectionKeychain: false,
    ),
  );

  Future<void> save(SavedSignIn entry) =>
      _storage.write(key: entry.scope.storageKey, value: jsonEncode(entry._fields()));

  Future<void> forget(SignInScope scope) => _storage.delete(key: scope.storageKey);

  Future<void> forgetAll() async {
    for (final key in (await _storage.readAll()).keys.toList()) {
      if (key.startsWith('vpn.')) await _storage.delete(key: key);
    }
  }

  Future<SavedSignIn?> read(SignInScope scope) async {
    final raw = await _storage.read(key: scope.storageKey);
    if (raw == null) return null;
    return _decode(scope.storageKey, raw);
  }

  Future<List<SignInInfo>> list() async {
    final items = <SignInInfo>[];
    for (final entry in (await _storage.readAll()).entries) {
      if (entry.key.startsWith('vpn.')) {
        items.add((await _decode(entry.key, entry.value)).info);
      }
    }
    items.sort((a, b) => a.scope.server.compareTo(b.scope.server));
    return items;
  }

  Future<SavedSignIn> _decode(String key, String raw) async {
    final data = jsonDecode(raw) as Map<String, dynamic>;
    final SignInScope scope = (server: data['server'], type: data['type'], domain: data['domain']);
    if (scope.storageKey != key) throw const FormatException('Sign-in scope mismatch');
    if (scope.browser) {
      if (data['sid'] == null) return SavedSignIn.browser(scope);
      final saved = SavedSignIn.browser(scope, data);
      if (saved.info.expires!.isAfter(DateTime.now())) {
        return SavedSignIn.browser(scope, saved._fields());
      }
      // Keep the provider shortcut when the portal session expires.
      final provider = SavedSignIn.browser(scope);
      await save(provider);
      return provider;
    }
    if (data case {'username': String name, 'password': String secret} when scope.password) {
      if (name.isNotEmpty && secret.isNotEmpty) return SavedSignIn.password(scope, name, secret);
    }
    throw const FormatException('Invalid saved sign-in');
  }
}
