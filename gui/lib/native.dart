import 'dart:convert';
import 'dart:ffi';
import 'dart:isolate';

import 'package:ffi/ffi.dart';

import 'connection.dart';

@Native<UintPtr Function(Pointer<Utf8>)>(symbol: 'SynlinkStart')
external int _start(Pointer<Utf8> options);

@Native<Pointer<Utf8> Function(UintPtr)>(symbol: 'SynlinkNext')
external Pointer<Utf8> _next(int handle);

@Native<Void Function(UintPtr, Pointer<Utf8>)>(symbol: 'SynlinkReply')
external void _reply(int handle, Pointer<Utf8> data);

@Native<Void Function(UintPtr)>(symbol: 'SynlinkStop')
external void _stop(int handle);

@Native<Void Function(UintPtr)>(symbol: 'SynlinkRelease')
external void _release(int handle);

@Native<Pointer<Utf8> Function(Pointer<Utf8>)>(symbol: 'SynlinkProfiles')
external Pointer<Utf8> _profiles(Pointer<Utf8> host);

@Native<Void Function(Pointer<Utf8>)>(symbol: 'SynlinkFree')
external void _free(Pointer<Utf8> data);

String? _take(Pointer<Utf8> pointer) {
  if (pointer == nullptr) return null;
  try {
    return pointer.toDartString();
  } finally {
    _free(pointer);
  }
}

class NativeTunnel implements Tunnel {
  NativeTunnel(Gateway gateway)
    : _handle = using(
        (arena) => _start(
          jsonEncode({...gateway.settings, if (gateway.mobile != null) 'mobile': gateway.mobile})
              .toNativeUtf8(allocator: arena),
        ),
      ) {
    if (_handle == 0) throw const FormatException('Invalid gateway');
  }

  final int _handle;
  bool _closed = false;

  @override
  late final Stream<SessionEvent> events = _events();

  Stream<SessionEvent> _events() async* {
    final handle = _handle;
    try {
      while (true) {
        final event = await Isolate.run(() => _take(_next(handle)));
        if (event == null) break;
        yield SessionEvent.decode(event);
      }
    } finally {
      _closed = true;
      _stop(handle);
      _release(handle);
    }
  }

  @override
  void reply(
    String value, {
    String? password,
    Map<String, dynamic>? session,
    bool remember = false,
  }) {
    if (_closed) return;
    using((arena) {
      final data = jsonEncode({
        'value': value,
        'password': ?password,
        'session': ?session,
        if (remember) 'remember': true,
      }).toNativeUtf8(allocator: arena);
      try {
        _reply(_handle, data);
      } finally {
        final bytes = data.cast<Uint8>().asTypedList(data.length);
        bytes.fillRange(0, bytes.length, 0);
      }
    });
  }

  @override
  void stop() {
    if (!_closed) _stop(_handle);
  }
}

Future<Map<String, String>> renderProfiles(String host) => Isolate.run(() {
  final data = using((arena) => _take(_profiles(host.toNativeUtf8(allocator: arena))));
  if (data == null) throw const FormatException('Invalid gateway');
  return Map<String, String>.from(jsonDecode(data));
});
