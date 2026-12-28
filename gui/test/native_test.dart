import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:synlink/connection.dart';
import 'package:synlink/native.dart';

void main() {
  test('renders all seven profiles in memory and validates the gateway', () async {
    final files = await renderProfiles('vpn.campus.edu.cn');
    expect(files, hasLength(7));
    expect(files['mihomo.yaml'], contains('DOMAIN-SUFFIX,campus.edu.cn,Synlink'));
    expect(files['sing-box.json'], contains('cnki.net'));
    await expectLater(renderProfiles('https://invalid'), throwsFormatException);
  });

  test('cancelling a sign-in releases the native session and proxy ports', () async {
    for (var i = 0; i < 2; i++) {
      final tunnel = NativeTunnel(const Gateway(host: 'vpn.example'));
      final events = StreamIterator(tunnel.events);
      expect(await events.moveNext(), isTrue);
      expect(events.current, isA<Prompt>().having((e) => e.kind, 'kind', PromptKind.credentials));
      tunnel.stop();
      expect(await events.moveNext(), isFalse);
    }
  });

  test('invalid gateway cannot open a tunnel', () async {
    final tunnel = NativeTunnel(const Gateway(host: 'a..b'));
    expect(await tunnel.events.single, Failure.connection);
  });

  test('reports a proxy port conflict before sign-in', () async {
    final blocked = await ServerSocket.bind(InternetAddress.loopbackIPv4, 11080);
    addTearDown(blocked.close);
    final tunnel = NativeTunnel(const Gateway(host: 'vpn.example'));
    addTearDown(tunnel.stop);
    expect(await tunnel.events.single.timeout(const Duration(seconds: 5)), Failure.proxy);
  });

  for (final protocol in Protocol.values) {
    test('cancels an in-flight ${protocol.label} login without waiting for the gateway', () async {
      final server = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
      addTearDown(server.close);
      final gateway = Gateway(host: '127.0.0.1', port: server.port, protocol: protocol);
      final client = NativeTunnel(gateway);
      addTearDown(client.stop);
      final events = StreamIterator(client.events);
      if (protocol == Protocol.easyconnect) {
        expect(await events.moveNext(), isTrue);
        expect((events.current as Prompt).kind, PromptKind.credentials);
        client.reply('student', password: 'local test 密码');
      }
      final done = events.moveNext();
      final socket = await server.first.timeout(const Duration(seconds: 5));
      addTearDown(socket.destroy);
      // Leave the TLS handshake pending while the user cancels.
      final data = StreamIterator(socket);
      expect(await data.moveNext(), isTrue);
      client.stop();
      expect(await done.timeout(const Duration(seconds: 2)), isFalse);
      await data.cancel();
    });
  }
}
