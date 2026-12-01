import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:uuid/uuid.dart';

import 'api_service.dart';
import 'live/mqtt_link.dart';
import 'live/transport.dart';
import 'live/transport_stub.dart' if (dart.library.io) 'live/transport_io.dart'
    as platform;

/// One message for the signed-in user: a new assignment, or what is
/// happening with a report they sent.
class InboxMessage {
  final String id;
  final String kind;
  final String title;
  final String body;
  final String? alertId;
  final String? missionId;
  final String? status;
  final DateTime createdAt;
  bool read;

  InboxMessage({
    required this.id,
    required this.kind,
    required this.title,
    required this.body,
    required this.createdAt,
    this.alertId,
    this.missionId,
    this.status,
    this.read = false,
  });

  static InboxMessage? fromJson(Map<String, dynamic> j) {
    final id = j['id'];
    final created = DateTime.tryParse('${j['created_at']}');
    if (id is! String || created == null) return null;
    return InboxMessage(
      id: id,
      kind: '${j['kind'] ?? ''}',
      title: '${j['title'] ?? ''}',
      body: '${j['body'] ?? ''}',
      alertId: j['alert_id'] as String?,
      missionId: j['mission_id'] as String?,
      status: j['status'] as String?,
      createdAt: created,
      read: j['read_at'] != null,
    );
  }
}

/// Keeps the inbox: loads it over HTTP, then receives new messages live over
/// MQTT on the user's own topic. The broker lets each user see only their
/// own topic, signed in with their session token.
class InboxService extends ChangeNotifier {
  final ApiService _api;
  final MqttLink _link;
  StreamSubscription<dynamic>? _messagesSub;
  StreamSubscription<LiveState>? _statesSub;
  Timer? _poll;

  String? _token;
  // One client ID per app run, so two phones of the same user do not push
  // each other off the broker.
  final String _clientId =
      'app${const Uuid().v4().replaceAll('-', '').substring(0, 20)}';
  final List<InboxMessage> _messages = [];
  LiveState _live = LiveState.off;
  bool _hadLink = false;

  /// Receives public warnings arriving on the same link.
  void Function(Map<String, dynamic>)? onWarning;
  String? _warningsTopic;

  InboxService(this._api, {TransportFactory? transport})
      : _link = MqttLink(transport ?? platform.connectTransport) {
    _messagesSub = _link.messages.listen((m) {
      try {
        final data = jsonDecode(utf8.decode(m.payload));
        if (data is Map<String, dynamic> &&
            _warningsTopic != null &&
            m.topic == _warningsTopic) {
          onWarning?.call(data);
        } else if (data is Map<String, dynamic>) {
          final msg = InboxMessage.fromJson(data);
          if (msg != null) receive(msg);
        }
      } catch (e) {
        debugPrint('Inbox message unreadable: $e');
      }
    });
    _statesSub = _link.states.listen((s) {
      final reconnected = s == LiveState.connected && _hadLink;
      if (s == LiveState.connected) _hadLink = true;
      _live = s;
      notifyListeners();
      // Messages sent while the link was down were not delivered over it;
      // fetch them now.
      if (reconnected) refresh();
    });
  }

  List<InboxMessage> get messages => List.unmodifiable(_messages);
  int get unread => _messages.where((m) => !m.read).length;
  LiveState get live => _live;
  String? get liveError => _link.lastError;

  /// Adds a message unless it is already here, newest first.
  void receive(InboxMessage m) {
    if (_messages.any((x) => x.id == m.id)) return;
    _messages.add(m);
    _messages.sort((a, b) => b.createdAt.compareTo(a.createdAt));
    if (_messages.length > 200) _messages.removeRange(200, _messages.length);
    notifyListeners();
  }

  /// Starts for a signed-in user. In duress mode nothing is shown or
  /// opened: whoever is holding the phone must not see official traffic.
  Future<void> start(
      {required String token, bool duress = false, String? language}) async {
    await stop();
    if (duress) return;
    _token = token;
    if (language != null) _api.setLanguage(token, language);
    await refresh();
    final live = await _api.fetchInboxLive(token);
    if (_token != token) return; // signed out meanwhile
    final host = live?['host'];
    final topic = live?['topic'];
    final username = live?['username'];
    final warnings = live?['warnings_topic'];
    _warningsTopic = warnings is String ? warnings : null;
    if (platform.liveLinkSupported &&
        live?['enabled'] == true &&
        host is String &&
        topic is String &&
        username is String) {
      await _link.start(
        host: host,
        port: (live?['port'] as num?)?.toInt() ?? 8883,
        tls: live?['tls'] != false,
        username: username,
        password: token,
        topic: topic,
        clientId: _clientId,
        extraTopics: [if (_warningsTopic != null) _warningsTopic!],
      );
    } else {
      // No live link here (web build, or not configured): poll instead.
      _poll = Timer.periodic(const Duration(minutes: 1), (_) => refresh());
    }
  }

  /// The app came back to the foreground: catch up, and reconnect at once
  /// if the operating system closed the link while it was in the background.
  Future<void> resume() async {
    if (_token == null) return;
    _link.reconnectNow();
    await refresh();
  }

  /// Catches up over HTTP (after start, or when the app returns to view).
  Future<void> refresh() async {
    final token = _token;
    if (token == null) return;
    final rows = await _api.fetchInbox(token);
    if (rows == null || _token != token) return;
    for (final r in rows) {
      final m = InboxMessage.fromJson(r);
      if (m == null) continue;
      final existing = _messages.indexWhere((x) => x.id == m.id);
      if (existing >= 0) {
        _messages[existing].read = _messages[existing].read || m.read;
      } else {
        _messages.add(m);
      }
    }
    _messages.sort((a, b) => b.createdAt.compareTo(a.createdAt));
    notifyListeners();
  }

  Future<void> markRead(InboxMessage m) async {
    if (m.read) return;
    m.read = true;
    notifyListeners();
    final token = _token;
    if (token != null) await _api.markInboxRead(m.id, token);
  }

  /// Signs out of the live link and forgets the messages.
  Future<void> stop() async {
    _token = null;
    _hadLink = false;
    _poll?.cancel();
    _poll = null;
    await _link.stop();
    if (_messages.isNotEmpty) {
      _messages.clear();
      notifyListeners();
    }
  }

  @override
  void dispose() {
    _poll?.cancel();
    _messagesSub?.cancel();
    _statesSub?.cancel();
    _link.dispose();
    super.dispose();
  }
}
