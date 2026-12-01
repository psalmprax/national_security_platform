import 'package:community_alert_app/services/api_service.dart';
import 'package:community_alert_app/services/push_service.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

void main() {
  test('without a Firebase project, push stays off and calls nothing',
      () async {
    var calls = 0;
    final client = MockClient((request) async {
      calls++;
      return http.Response('{}', 200);
    });
    final push = PushService(ApiService(baseUrl: 'https://api.test'),
        configured: false);
    await http.runWithClient(() async {
      await push.start(
          sessionToken: 'session-token', duress: false, onMessage: () {});
      await push.stop('session-token');
    }, () => client);
    expect(push.enabled, isFalse);
    expect(calls, 0);
  });

  test('push tokens and language are sent with the session', () async {
    final sent = <String>[];
    final client = MockClient((request) async {
      expect(request.headers['Authorization'], 'Bearer session-token');
      sent.add('${request.method} ${request.url.path} ${request.body}');
      return http.Response('{"success":true}', 200);
    });
    final api = ApiService(baseUrl: 'https://api.test');
    await http.runWithClient(() async {
      expect(await api.registerPushToken('session-token', 'fcm-1', 'android'),
          isTrue);
      expect(await api.removePushToken('session-token', 'fcm-1'), isTrue);
      expect(await api.setLanguage('session-token', 'fr'), isTrue);
    }, () => client);
    expect(sent, [
      'POST /api/v1/auth/device-token {"token":"fcm-1","platform":"android"}',
      'DELETE /api/v1/auth/device-token {"token":"fcm-1"}',
      'PUT /api/v1/me/language {"language":"fr"}',
    ]);
  });
}
