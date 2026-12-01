import 'dart:convert';

import 'package:community_alert_app/services/api_service.dart';
import 'package:community_alert_app/services/inbox_service.dart';
import 'package:community_alert_app/services/live/mqtt_link.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'live/mqtt_link_test.dart' show FakeTransport, settle;

const topic = 'nsp/v1/ng/users/u1/inbox';

List<int> publish(Map<String, dynamic> msg) {
  final t = utf8.encode(topic);
  final p = utf8.encode(jsonEncode(msg));
  final body = [0, t.length, ...t, 0, 1, ...p];
  final len = <int>[];
  var n = body.length;
  do {
    var d = n % 128;
    n ~/= 128;
    if (n > 0) d |= 0x80;
    len.add(d);
  } while (n > 0);
  return [0x32, ...len, ...body];
}

void main() {
  test('loads the inbox, then receives new messages live', () async {
    final requests = <String>[];
    final client = MockClient((request) async {
      requests.add('${request.method} ${request.url.path}');
      expect(request.headers['Authorization'], 'Bearer session-token');
      switch (request.url.path) {
        case '/api/v1/inbox':
          return http.Response(
              jsonEncode([
                {
                  'id': 'm1',
                  'kind': 'report_status',
                  'title': 'Update on your report 6f982850',
                  'body': 'Help has been dispatched to your report.',
                  'status': 'HELP_DISPATCHED',
                  'created_at': '2026-12-01T09:00:00Z',
                }
              ]),
              200);
        case '/api/v1/inbox/live':
          return http.Response(
              jsonEncode({
                'enabled': true,
                'host': 'broker.test',
                'port': 8883,
                'tls': true,
                'username': 'user:u1',
                'topic': topic,
              }),
              200);
        default:
          return http.Response('{"success":true}', 200);
      }
    });

    final t = FakeTransport();
    final inbox = InboxService(ApiService(baseUrl: 'https://api.test'),
        transport: (host, port, tls) async {
      expect([host, port, tls], ['broker.test', 8883, true]);
      return t;
    });

    await http.runWithClient(() async {
      await inbox.start(token: 'session-token');
      expect(inbox.messages.single.id, 'm1');
      expect(inbox.unread, 1);

      t.incoming.add([0x20, 2, 0, 0]);
      await settle();
      expect(inbox.live, LiveState.connected);

      final live = {
        'id': 'm2',
        'kind': 'report_status',
        'title': 'Update on your report 6f982850',
        'body': 'Responders have reached the location of your report.',
        'status': 'RESPONDERS_ON_SITE',
        'created_at': '2026-12-01T09:20:00Z',
      };
      t.incoming.add(publish(live));
      t.incoming.add(publish(live)); // delivered twice: kept once
      await settle();
      expect(inbox.messages.map((m) => m.id), ['m2', 'm1']);
      expect(inbox.unread, 2);

      await inbox.markRead(inbox.messages.first);
      expect(inbox.unread, 1);
      expect(requests, contains('POST /api/v1/inbox/m2/read'));

      await inbox.stop();
      expect(inbox.messages, isEmpty);
      expect(inbox.live, LiveState.off);
    }, () => client);
    inbox.dispose();
  });

  test('catches up after the link drops and comes back', () async {
    var inboxFetches = 0;
    final client = MockClient((request) async {
      switch (request.url.path) {
        case '/api/v1/inbox':
          inboxFetches++;
          return http.Response('[]', 200);
        case '/api/v1/inbox/live':
          return http.Response(
              jsonEncode({
                'enabled': true,
                'host': 'broker.test',
                'port': 8883,
                'tls': true,
                'username': 'user:u1',
                'topic': topic,
              }),
              200);
        default:
          return http.Response('{"success":true}', 200);
      }
    });
    final transports = <FakeTransport>[];
    late InboxService inbox;
    await http.runWithClient(() async {
      // Created inside the zone, so the catch-up its listeners trigger uses
      // the mock client too.
      inbox = InboxService(ApiService(baseUrl: 'https://api.test'),
          transport: (host, port, tls) async {
        transports.add(FakeTransport());
        return transports.last;
      });
      await inbox.start(token: 'session-token', language: 'fr');
      transports.last.incoming.add([0x20, 2, 0, 0]);
      await settle();
      expect(inboxFetches, 1);

      // The phone loses its connection (or the app went to the background).
      await transports.last.incoming.close();
      await settle();
      expect(inbox.live, LiveState.waiting);

      // Back in the foreground: reconnect at once and fetch what was missed.
      await inbox.resume();
      expect(transports.length, 2);
      transports.last.incoming.add([0x20, 2, 0, 0]);
      await settle();
      await settle();
      expect(inbox.live, LiveState.connected);
      expect(inboxFetches, greaterThanOrEqualTo(3));
      await inbox.stop();
    }, () => client);
    inbox.dispose();
  });

  test('in duress mode nothing is loaded or opened', () async {
    var calls = 0;
    final client = MockClient((request) async {
      calls++;
      return http.Response('[]', 200);
    });
    final inbox = InboxService(ApiService(baseUrl: 'https://api.test'),
        transport: (host, port, tls) async =>
            throw StateError('must not connect'));
    await http.runWithClient(
        () => inbox.start(token: 'session-token', duress: true), () => client);
    expect(calls, 0);
    expect(inbox.messages, isEmpty);
    inbox.dispose();
  });
}
