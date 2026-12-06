import 'transport.dart';

/// Whether this platform can open the live link.
const bool liveLinkSupported = false;

Future<LiveTransport> connectTransport(String host, int port, bool tls) {
  throw UnsupportedError('The live link needs sockets, which web builds lack.');
}
