/// A byte connection to the broker. On phones it is a TCP socket (TLS in
/// production); the web build has no sockets, so the live link is off there
/// and the inbox refreshes over HTTP instead.
abstract class LiveTransport {
  Stream<List<int>> get input;
  void add(List<int> bytes);
  Future<void> close();
}

typedef TransportFactory = Future<LiveTransport> Function(
    String host, int port, bool tls);
