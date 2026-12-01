import 'dart:async';
import 'dart:math';

import 'mqtt_packet.dart';
import 'transport.dart';

/// Connection state of the live link, for the UI.
enum LiveState { off, connecting, connected, waiting, refused }

/// Keeps an MQTT subscription open: connects, subscribes, answers pings,
/// and reconnects with backoff when the network drops. A refused login
/// (expired session, account suspended) stops it until [start] is called
/// again with fresh credentials.
class MqttLink {
  final TransportFactory connect;
  final Duration keepAlive;
  final Random _random;

  MqttLink(this.connect,
      {this.keepAlive = const Duration(seconds: 30), Random? random})
      : _random = random ?? Random();

  final _messages = StreamController<MqttMessage>.broadcast();
  final _states = StreamController<LiveState>.broadcast();

  Stream<MqttMessage> get messages => _messages.stream;
  Stream<LiveState> get states => _states.stream;
  LiveState state = LiveState.off;
  String? lastError;

  String? _host;
  int _port = 8883;
  bool _tls = true;
  String _username = '';
  String _password = '';
  List<String> _topics = const [];
  String _clientId = '';

  LiveTransport? _transport;
  StreamSubscription<List<int>>? _sub;
  Timer? _ping;
  Timer? _retry;
  int _attempt = 0;
  int _packetId = 0;
  bool _running = false;

  void _set(LiveState s) {
    state = s;
    if (!_states.isClosed) _states.add(s);
  }

  /// Opens the link and keeps it open until [stop].
  Future<void> start({
    required String host,
    required int port,
    required bool tls,
    required String username,
    required String password,
    required String topic,
    required String clientId,
    List<String> extraTopics = const [],
  }) async {
    await stop();
    _host = host;
    _port = port;
    _tls = tls;
    _username = username;
    _password = password;
    // The first topic is the one the link exists for (the user's inbox);
    // extra ones (public warnings) are welcome but not required.
    _topics = [topic, ...extraTopics];
    _clientId = clientId;
    _running = true;
    _attempt = 0;
    await _open();
  }

  Future<void> _open() async {
    if (!_running || _host == null) return;
    _set(LiveState.connecting);
    try {
      final t = await connect(_host!, _port, _tls);
      if (!_running) {
        await t.close();
        return;
      }
      _transport = t;
      final decoder = MqttFrameDecoder();
      _sub = t.input.listen(
        (bytes) {
          try {
            for (final f in decoder.add(bytes)) {
              _handle(f);
            }
          } on FormatException catch (e) {
            _drop('bad data from broker: ${e.message}');
          }
        },
        onError: (Object e) => _drop('connection error: $e'),
        onDone: () => _drop('connection closed'),
        cancelOnError: true,
      );
      // A clean session: anything missed while offline is fetched over
      // HTTP, so the broker keeps no state for the app.
      t.add(encodeConnect(
          clientId: _clientId,
          username: _username,
          password: _password,
          keepAliveSeconds: keepAlive.inSeconds,
          cleanSession: true));
    } catch (e) {
      _drop('cannot reach broker: $e');
    }
  }

  void _handle(MqttFrame f) {
    switch (f.type) {
      case MqttType.connack:
        final code = f.body.length >= 2 ? f.body[1] : 255;
        if (code != 0) {
          lastError = connackReasons[code] ?? 'refused ($code)';
          _running = false;
          _teardown();
          _set(LiveState.refused);
          return;
        }
        _attempt = 0;
        lastError = null;
        _packetId = _packetId % 65535 + 1;
        _transport?.add(encodeSubscribeMany(_packetId, _topics));
        _ping?.cancel();
        _ping = Timer.periodic(keepAlive * 0.8, (_) {
          _transport?.add(encodePingreq());
        });
        _set(LiveState.connected);
        break;
      case MqttType.suback:
        if (f.body.length >= 3 && f.body[2] == 0x80) {
          lastError = 'subscription refused';
          _running = false;
          _teardown();
          _set(LiveState.refused);
        }
        break;
      case MqttType.publish:
        final m = parsePublish(f);
        if (m == null) return;
        if (m.qos == 1 && m.packetId != null) {
          _transport?.add(encodePuback(m.packetId!));
        }
        if (!_messages.isClosed) _messages.add(m);
        break;
      default:
        break; // PINGRESP and anything else needs no answer
    }
  }

  void _drop(String why) {
    lastError = why;
    _teardown();
    if (!_running) return;
    _set(LiveState.waiting);
    _attempt++;
    // 1 s, 2 s, 4 s … up to a minute, with jitter so phones do not all
    // reconnect at the same instant after an outage.
    final base = min(60, pow(2, min(_attempt - 1, 6)).toInt());
    final delay = Duration(milliseconds: base * 1000 + _random.nextInt(1000));
    _retry?.cancel();
    _retry = Timer(delay, _open);
  }

  void _teardown() {
    _ping?.cancel();
    _ping = null;
    _sub?.cancel();
    _sub = null;
    final t = _transport;
    _transport = null;
    t?.close();
  }

  /// Reconnects at once if the link is waiting to retry (the app came back
  /// to the foreground, or the network returned).
  void reconnectNow() {
    if (!_running ||
        state == LiveState.connected ||
        state == LiveState.connecting) {
      return;
    }
    _retry?.cancel();
    _retry = null;
    _open();
  }

  /// Closes the link and stops reconnecting.
  Future<void> stop() async {
    _running = false;
    _retry?.cancel();
    _retry = null;
    final t = _transport;
    if (t != null) {
      try {
        t.add(encodeDisconnect());
      } catch (_) {
        // The socket may already be gone; closing below is enough.
      }
    }
    _teardown();
    if (state != LiveState.off) _set(LiveState.off);
  }

  Future<void> dispose() async {
    await stop();
    await _messages.close();
    await _states.close();
  }
}
