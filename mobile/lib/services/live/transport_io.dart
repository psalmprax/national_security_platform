import 'dart:io';

import 'transport.dart';

/// Whether this platform can open the live link.
const bool liveLinkSupported = true;

class _SocketTransport implements LiveTransport {
  final Socket _socket;

  _SocketTransport(this._socket);

  @override
  Stream<List<int>> get input => _socket;

  @override
  void add(List<int> bytes) => _socket.add(bytes);

  @override
  Future<void> close() async {
    try {
      await _socket.close();
    } catch (_) {
      _socket.destroy();
    }
  }
}

Future<LiveTransport> connectTransport(String host, int port, bool tls) async {
  const timeout = Duration(seconds: 15);
  final socket = tls
      ? await SecureSocket.connect(host, port, timeout: timeout)
      : await Socket.connect(host, port, timeout: timeout);
  socket.setOption(SocketOption.tcpNoDelay, true);
  return _SocketTransport(socket);
}
