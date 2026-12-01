import 'dart:convert';

import 'package:community_alert_app/services/api_service.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

Future<bool> heartbeatWith(MockClient client) {
  return http.runWithClient(
    () => ApiService(baseUrl: 'https://api.test').sendHeartbeat(
      token: 'session-token',
      queuedAlerts: 3,
      platform: 'android',
      appVersion: '1.0.0',
    ),
    () => client,
  );
}

void main() {
  group('ApiService.sendHeartbeat', () {
    test('posts the check-in with the session token', () async {
      late http.Request sent;
      final ok = await heartbeatWith(MockClient((request) async {
        sent = request;
        return http.Response('{"success":true,"next_in_sec":300}', 200);
      }));

      expect(ok, isTrue);
      expect(sent.method, 'POST');
      expect(sent.url.toString(), 'https://api.test/api/v1/devices/heartbeat');
      expect(sent.headers['Authorization'], 'Bearer session-token');
      expect(jsonDecode(sent.body), {
        'platform': 'android',
        'app_version': '1.0.0',
        'queued_alerts': 3,
      });
    });

    test('reports failure when the server rejects it', () async {
      final ok = await heartbeatWith(
        MockClient((_) async => http.Response('Unauthorized', 401)),
      );
      expect(ok, isFalse);
    });

    test('reports failure instead of throwing when offline', () async {
      final ok = await heartbeatWith(
        MockClient((_) async => throw http.ClientException('offline')),
      );
      expect(ok, isFalse);
    });
  });
}
