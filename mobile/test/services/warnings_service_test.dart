import 'dart:convert';

import 'package:community_alert_app/services/api_service.dart';
import 'package:community_alert_app/services/inbox_service.dart';
import 'package:community_alert_app/services/position_fix.dart';
import 'package:community_alert_app/services/warnings_service.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'live/mqtt_link_test.dart' show FakeTransport, settle;

const warningsTopic = 'nsp/v1/gh/warnings';

// A square district around Accra (lon -0.3…-0.1, lat 5.5…5.7).
const district = {
  'type': 'MultiPolygon',
  'coordinates': [
    [
      [
        [-0.3, 5.5],
        [-0.1, 5.5],
        [-0.1, 5.7],
        [-0.3, 5.7],
        [-0.3, 5.5]
      ]
    ]
  ]
};

Map<String, dynamic> warning(String id, String severity, {bool? here}) => {
      'id': id,
      'event': 'Flooding',
      'headline': 'Flooding $id',
      'severity': severity,
      'urgency': 'Immediate',
      'area_desc': 'Accra Metropolitan',
      'sent': '2026-12-01T09:00:00Z',
      'expires': DateTime.now().add(const Duration(hours: 3)).toIso8601String(),
      'area': district,
      if (here != null) 'here': here,
    };

List<int> publishOn(String topic, Map<String, dynamic> msg) {
  final t = utf8.encode(topic);
  final p = utf8.encode(jsonEncode(msg));
  final body = [0, t.length, ...t, ...p];
  final len = <int>[];
  var n = body.length;
  do {
    var d = n % 128;
    n ~/= 128;
    if (n > 0) d |= 0x80;
    len.add(d);
  } while (n > 0);
  return [0x30, ...len, ...body];
}

void main() {
  test('tells whether a point is in an area', () {
    expect(pointInArea(district, 5.6, -0.2), isTrue);
    expect(pointInArea(district, 6.6, 0.47), isFalse);
    expect(pointInArea(null, 5.6, -0.2), isFalse);
    expect(
        pointInArea({
          'type': 'Point',
          'coordinates': [0, 0]
        }, 0, 0),
        isFalse);
  });

  test('loads warnings and puts those for where the phone is first', () async {
    final client = MockClient((request) async {
      expect(request.url.path, '/api/v1/warnings/active');
      expect(request.url.queryParameters['lat'], '5.6');
      expect(request.headers['Authorization'], isNull);
      return http.Response(
          jsonEncode({
            'warnings': [
              warning('far', 'Extreme', here: false),
              warning('mine', 'Moderate', here: true),
              {'id': 'broken'},
            ]
          }),
          200);
    });
    final svc = WarningsService(ApiService(baseUrl: 'https://api.test'),
        position: () async => PositionFix.fromReading(5.6, -0.2)!);
    await http.runWithClient(svc.load, () => client);
    expect(svc.active.map((w) => w.id), ['mine', 'far']);
    expect(svc.hereCount, 1);

    // Live: a new warning is placed with the phone's position; a
    // withdrawal removes it.
    svc.receive({'kind': 'warning', 'warning': warning('live', 'Extreme')});
    expect(svc.active.first.id, 'live');
    expect(svc.active.first.here, isTrue);
    svc.receive({'kind': 'cancel', 'warning': warning('live', 'Extreme')});
    expect(svc.active.map((w) => w.id), ['mine', 'far']);
  });

  test('warnings arrive on the inbox link', () async {
    final client = MockClient((request) async {
      switch (request.url.path) {
        case '/api/v1/inbox':
          return http.Response('[]', 200);
        case '/api/v1/inbox/live':
          return http.Response(
              jsonEncode({
                'enabled': true,
                'host': 'broker.test',
                'port': 8883,
                'tls': true,
                'username': 'user:u1',
                'topic': 'nsp/v1/gh/users/u1/inbox',
                'warnings_topic': warningsTopic,
              }),
              200);
        default:
          return http.Response('{"success":true}', 200);
      }
    });
    final t = FakeTransport();
    final inbox = InboxService(ApiService(baseUrl: 'https://api.test'),
        transport: (host, port, tls) async => t);
    final got = <Map<String, dynamic>>[];
    inbox.onWarning = got.add;
    await http.runWithClient(() async {
      await inbox.start(token: 'session-token');
      t.incoming.add([0x20, 2, 0, 0]);
      await settle();
      t.incoming.add(publishOn(warningsTopic,
          {'kind': 'warning', 'warning': warning('w1', 'Severe')}));
      await settle();
    }, () => client);
    expect(got.single['warning']['id'], 'w1');
    expect(inbox.messages, isEmpty);
    // The SUBSCRIBE named both topics.
    final sub = t.sent.firstWhere((b) => b[0] >> 4 == 8);
    expect(utf8.decode(sub, allowMalformed: true), contains(warningsTopic));
    inbox.dispose();
  });
}
