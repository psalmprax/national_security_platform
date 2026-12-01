import 'dart:convert';
import 'dart:typed_data';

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
    final push =
        PushService(ApiService(baseUrl: 'https://api.test'), configured: false);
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

  group('UnifiedPush', () {
    late List<String> sent;
    late FakeUnifiedPush up;
    late FakeNotifier shown;
    MockClient server({bool unifiedPush = true}) => MockClient((request) async {
          sent.add('${request.method} ${request.url.path} ${request.body}');
          if (request.url.path == '/api/v1/push/config') {
            return http.Response(
                jsonEncode({
                  'firebase': false,
                  'unifiedpush': unifiedPush,
                  'vapid_public_key': 'BVapid',
                }),
                200);
          }
          return http.Response('{"success":true}', 200);
        });

    setUp(() {
      sent = [];
      up = FakeUnifiedPush();
      shown = FakeNotifier();
    });

    test('registers through the deployment\'s push server, with its keys',
        () async {
      var refreshed = 0;
      final push = PushService(ApiService(baseUrl: 'https://api.test'),
          configured: false, unifiedPush: up, notifier: shown);
      await http.runWithClient(() async {
        await push.start(
            sessionToken: 's', duress: false, onMessage: () => refreshed++);
        expect(up.registeredWith, 'BVapid');
        expect(push.viaUnifiedPush, isTrue);
        // The distributor hands over an endpoint and the phone's keys.
        await up.endpoint('https://push.gov.example/upAbc', 'BPub', 'Auth');
        // A notification arrives (decrypted by the plugin).
        await up.message(utf8.encode(jsonEncode(
            {'title': 'Flood warning', 'body': 'Move to higher ground'})));
        await push.stop('s');
      }, () => server());
      expect(sent, [
        'GET /api/v1/push/config ',
        'POST /api/v1/auth/device-token {"token":"https://push.gov.example/upAbc","platform":"android-unifiedpush","keys":{"p256dh":"BPub","auth":"Auth"}}',
        'DELETE /api/v1/auth/device-token {"token":"https://push.gov.example/upAbc"}',
      ]);
      expect(shown.items, ['Flood warning: Move to higher ground']);
      expect(refreshed, 1);
      expect(up.unregistered, isTrue);
    });

    test('an unreadable notification still says a message is waiting',
        () async {
      final push = PushService(ApiService(baseUrl: 'https://api.test'),
          configured: false, unifiedPush: up, notifier: shown);
      await http.runWithClient(() async {
        await push.start(sessionToken: 's', duress: false, onMessage: () {});
        await up.message(Uint8List(0));
      }, () => server());
      expect(shown.items, ['New message: Open the app to read it.']);
    });

    test('a phone without a distributor stays off UnifiedPush', () async {
      up.hasDistributor = false;
      final push = PushService(ApiService(baseUrl: 'https://api.test'),
          configured: false, unifiedPush: up, notifier: shown);
      await http.runWithClient(() async {
        await push.start(sessionToken: 's', duress: false, onMessage: () {});
      }, () => server());
      expect(up.registeredWith, isNull);
      expect(push.viaUnifiedPush, isFalse);
    });

    test('a deployment without UnifiedPush is not registered with', () async {
      final push = PushService(ApiService(baseUrl: 'https://api.test'),
          configured: false, unifiedPush: up, notifier: shown);
      await http.runWithClient(() async {
        await push.start(sessionToken: 's', duress: false, onMessage: () {});
      }, () => server(unifiedPush: false));
      expect(up.registeredWith, isNull);
    });

    test('duress mode leaves push', () async {
      final push = PushService(ApiService(baseUrl: 'https://api.test'),
          configured: false, unifiedPush: up, notifier: shown);
      await http.runWithClient(() async {
        await push.start(sessionToken: 's', duress: true, onMessage: () {});
      }, () => server());
      expect(up.registeredWith, isNull);
      expect(up.unregistered, isTrue);
      expect(sent, isEmpty);
    });
  });
}

class FakeUnifiedPush implements UnifiedPushLink {
  bool hasDistributor = true;
  String? registeredWith;
  bool unregistered = false;
  late void Function(String url, String? p256dh, String? auth) _onEndpoint;
  late void Function(Uint8List content) _onMessage;

  Future<void> endpoint(String url, String? p256dh, String? auth) async {
    _onEndpoint(url, p256dh, auth);
    await Future<void>.delayed(const Duration(milliseconds: 20));
  }

  Future<void> message(List<int> content) async {
    _onMessage(Uint8List.fromList(content));
    await Future<void>.delayed(const Duration(milliseconds: 20));
  }

  @override
  Future<bool> initialize({
    required void Function(String url, String? p256dh, String? auth)
        onEndpoint,
    required void Function(Uint8List content) onMessage,
    required void Function() onUnregistered,
  }) async {
    _onEndpoint = onEndpoint;
    _onMessage = onMessage;
    return false;
  }

  @override
  Future<bool> useDistributor() async => hasDistributor;

  @override
  Future<void> register({String? vapid}) async {
    registeredWith = vapid ?? '';
  }

  @override
  Future<void> unregister() async {
    unregistered = true;
  }
}

class FakeNotifier implements LocalNotifier {
  final items = <String>[];

  @override
  Future<void> show(String title, String body) async {
    items.add('$title: $body');
  }
}
