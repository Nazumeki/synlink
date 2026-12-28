import 'dart:convert';

import 'package:flutter/foundation.dart';

import 'sign_in_store.dart';

enum Protocol {
  easyconnect('EasyConnect'),
  atrust('aTrust');

  const Protocol(this.label);
  final String label;
}

class Gateway {
  const Gateway({
    this.host = '',
    this.port = 443,
    this.protocol = Protocol.easyconnect,
    this.mobile,
  });

  final String host;
  final int port;
  final Protocol protocol;
  final String? mobile;
  String get authority => port == 443 ? host.toLowerCase() : '${host.toLowerCase()}:$port';

  SignInScope scope(SignInMethod method) =>
      (server: authority, type: method.type, domain: method.domain);

  static final _label = RegExp(r'^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$');
  static bool validHost(String name) =>
      name.length <= 253 && name.split('.').every(_label.hasMatch);

  // Gateway preferences are separate from the vault. LAN access is per session.
  Map<String, Object> get settings => {'host': host, 'port': port, 'protocol': protocol.name};

  factory Gateway.fromSettings(String text) {
    final data = jsonDecode(text);
    if (data case {'host': String host, 'port': int port, 'protocol': String protocol}) {
      return Gateway(host: host, port: port, protocol: Protocol.values.byName(protocol));
    }
    throw const FormatException('Invalid gateway settings');
  }
}

abstract interface class Tunnel {
  Stream<SessionEvent> get events;
  void reply(
    String value, {
    String? password,
    Map<String, dynamic>? session,
    bool remember = false,
  });
  void stop();
}

sealed class SessionEvent {
  const SessionEvent();

  factory SessionEvent.decode(String message) {
    final data = jsonDecode(message) as Map<String, dynamic>;
    return switch (data['kind']) {
      'connected' => Connected(data['endpoints'], data['qr'], session: data['session']),
      'error' => Failure.values.byName(data['code']),
      _ => Prompt(
        PromptKind.values.byName(data['kind']),
        code: data['code'],
        url: data['url'] == null ? null : Uri.parse(data['url']),
        image: data['image'] == null ? null : base64Decode(data['image']),
        methods: [
          for (final method in data['methods'] ?? const [])
            (
              name: method['name'] as String,
              domain: method['domain'] as String,
              type: method['type'] as String,
            ),
        ],
      ),
    };
  }
}

enum PromptKind { credentials, method, phone, code, browser, image, points }

typedef SignInMethod = ({String name, String domain, String type});

class Prompt extends SessionEvent {
  const Prompt(this.kind, {this.code, this.url, this.image, this.methods = const []});
  final PromptKind kind;
  final String? code;
  final Uri? url;
  final Uint8List? image;
  final List<SignInMethod> methods;

  bool get safeBrowserUrl =>
      url != null && url!.scheme == 'https' && url!.host.isNotEmpty && url!.userInfo.isEmpty;

  // Check before leaving the form so a typo doesn't consume the sign-in attempt.
  // The native client validates the same callback again before sending it.
  bool acceptsCallback(String value, SignInScope? scope) {
    if (!safeBrowserUrl || scope == null || !scope.browser) return false;
    final path = '/passport/v1/${scope.type}';
    // Compare the original origin and path before Uri normalizes dot segments.
    final prefix = value.split('?').first;
    if (!prefix.endsWith(path)) return false;
    final origin = prefix.substring(0, prefix.length - path.length).toLowerCase();
    final expected = 'https://${scope.server}';
    if (origin != expected && (scope.server.contains(':') || origin != '$expected:443')) {
      return false;
    }
    if (RegExp(r'[\s;#\\]|%(?![\da-fA-F]{2})').hasMatch(value)) return false;
    try {
      final query = Uri.parse(value).queryParametersAll;
      final oauth = scope.type == 'auth/httpsOauth2';
      final code = query[oauth ? 'code' : 'ticket'];
      final state = url!.queryParameters['state'];
      return code != null &&
          code.length == 1 &&
          code.single.trim().isNotEmpty &&
          !query.containsKey(oauth ? 'ticket' : 'code') &&
          !query.containsKey('error') &&
          (query['state']?.length ?? 0) <= 1 &&
          (state == null || query['state']?.singleOrNull == state);
    } on FormatException {
      return false;
    }
  }
}

class Connected extends SessionEvent {
  Connected(Map<String, dynamic> endpoints, String? qr, {this._session})
    : socks5 = endpoints['socks5'],
      http = endpoints['http'],
      mobile = endpoints['mobile'],
      link = endpoints['link'],
      qr = qr == null ? null : base64Decode(qr);

  final String socks5;
  final String http;
  final String? mobile;
  final String? link;
  final Uint8List? qr;
  Map<String, dynamic>? _session;
}

enum Failure implements SessionEvent {
  start,
  connection,
  proxy,
  disconnected,
  untrustedGateway,
  timeout,
  clientCertificate,
  noSignInMethod,
}

enum Phase { idle, connecting, signIn, connected, stopping }

enum StorageError { read, write }

class Connection extends ChangeNotifier {
  Connection(this._start, {this.store = const SignInStore()});

  final Tunnel Function(Gateway) _start;
  final SignInStore store;
  late Gateway gateway;
  bool _rememberSignIns = true;
  StorageError? storageError;
  bool get canSave => _rememberSignIns && storageError == null;
  final saved = <SignInScope, SignInInfo>{};
  SignInScope? scope;
  SavedSignIn? _pending;
  Tunnel? _tunnel;
  Phase phase = Phase.idle;
  Prompt? prompt;
  Connected? endpoints;
  Failure? _error;
  Failure? get error => _error;
  DateTime? connectedAt;

  void clearError() {
    if (_error == null) return;
    _error = null;
    notifyListeners();
  }

  Future<void> connect(Gateway gateway, {bool rememberSignIns = true}) async {
    if (phase != Phase.idle) return;
    this.gateway = gateway;
    _rememberSignIns = rememberSignIns;
    storageError = null;
    if (gateway.protocol == Protocol.easyconnect) {
      scope = (server: gateway.authority, type: 'easyconnect', domain: '');
    }
    _error = null;
    phase = Phase.connecting;
    notifyListeners();
    try {
      final tunnel = _tunnel = _start(gateway);
      await for (final event in tunnel.events) {
        if (_tunnel == null || phase == Phase.stopping) continue;
        switch (event) {
          case Prompt():
            await _prepareSignIn(event);
            if (_disposed || phase == Phase.stopping) continue;
            prompt = event;
            phase = Phase.signIn;
          case Connected():
            await _saveSignIn(event);
            if (_disposed || phase == Phase.stopping) continue;
            connectedAt = DateTime.now();
            endpoints = event;
            phase = Phase.connected;
          case Failure():
            _clearSignIn();
            _error = event;
        }
        notifyListeners();
      }
    } catch (_) {
      _error = Failure.start;
    } finally {
      _clearSignIn();
      _tunnel = null;
      prompt = null;
      endpoints = null;
      connectedAt = null;
      phase = Phase.idle;
      if (!_disposed) notifyListeners();
    }
  }

  void _clearSignIn() {
    _pending = null;
    scope = null;
    saved.clear();
  }

  Future<void> _prepareSignIn(Prompt next) async {
    saved.clear();
    if (!canSave) return;
    try {
      if (next.kind == PromptKind.browser && _pending != null) {
        // A browser prompt after a resume attempt means the gateway rejected it.
        await store.save(SavedSignIn.browser(_pending!.scope));
        _pending = null;
      }
      final scopes = <SignInScope>{
        if (next.kind == PromptKind.credentials && scope?.password == true) scope!,
        if (next.kind == PromptKind.method && gateway.protocol == Protocol.atrust)
          ...next.methods.map(gateway.scope).where((s) => s.browser),
      };
      for (final s in scopes) {
        final entry = await store.read(s);
        if (_disposed || phase == Phase.stopping) return;
        if (entry != null) saved[s] = entry.info;
      }
    } catch (_) {
      saved.clear();
      _pending = null;
      storageError = StorageError.read;
    }
  }

  Future<void> _saveSignIn(Connected event) async {
    final pending = _pending;
    _clearSignIn();
    final session = event._session;
    event._session = null;
    if (pending == null || !canSave) return;
    try {
      await store.save(
        pending.scope.browser ? SavedSignIn.browser(pending.scope, session) : pending,
      );
    } catch (_) {
      storageError = StorageError.write;
    }
  }

  Future<void> answer(
    String value, {
    String? password,
    bool remember = false,
    bool useSaved = false,
  }) async {
    if (phase != Phase.signIn || _disposed) return;
    final current = prompt!;
    final tunnel = _tunnel!;
    if (current.kind == PromptKind.method && gateway.protocol == Protocol.atrust) {
      scope = gateway.scope(current.methods[int.parse(value) - 1]);
    }
    final target = scope;
    Map<String, dynamic>? session;
    if (useSaved && canSave && target != null && saved.containsKey(target)) {
      phase = Phase.connecting;
      notifyListeners();
      SavedSignIn? entry;
      try {
        entry = await store.read(target);
      } catch (_) {
        storageError = StorageError.read;
      }
      if (_tunnel != tunnel || phase != Phase.connecting) return;
      if (entry == null) {
        saved.remove(target);
        if (current.kind == PromptKind.method) scope = null;
        phase = Phase.signIn;
        notifyListeners();
        return;
      }
      if (current.kind == PromptKind.credentials && target.password) {
        value = entry.username!;
        password = entry.password!;
      } else if (current.kind == PromptKind.method && target.browser) {
        session = entry.session;
        if (session != null) _pending = SavedSignIn.browser(target);
      }
    }
    if (remember && canSave && target != null) {
      if (current.kind == PromptKind.credentials && target.password && password != null) {
        _pending = SavedSignIn.password(target, value, password);
      } else if (current.kind == PromptKind.browser && target.browser) {
        _pending = SavedSignIn.browser(target);
      }
    }
    saved.clear();
    prompt = null;
    phase = Phase.connecting;
    tunnel.reply(
      value,
      password: password,
      session: session,
      remember: current.kind == PromptKind.browser && _pending != null,
    );
    notifyListeners();
  }

  void stop() {
    if (_tunnel == null || phase == Phase.stopping) return;
    phase = Phase.stopping;
    _clearSignIn();
    prompt = null;
    endpoints = null;
    _tunnel!.stop();
    notifyListeners();
  }

  bool _disposed = false;

  @override
  void dispose() {
    _disposed = true;
    _clearSignIn();
    _tunnel?.stop();
    _tunnel = null;
    super.dispose();
  }
}
