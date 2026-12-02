import 'dart:convert';
import 'dart:async';

import 'package:community_alert_app/models/alert_model.dart';
import 'package:community_alert_app/services/api_service.dart';
import 'package:community_alert_app/services/duress_reporter.dart';
import 'package:community_alert_app/services/position_fix.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

void main() {
  final fix = PositionFix.resolve(freshLatitude: 5.6, freshLongitude: -0.19);

  test('sends a DURESS alert with the position', () async {
    late Map<String, dynamic> body;
    late String path;
    final queued = <AlertModel>[];
    final sent = await http.runWithClient(
      () => DuressReporter(
        ApiService(baseUrl: 'https://api.test'),
        () async => fix,
        queue: (a) async => queued.add(a),
        newId: () => 'd1',
      ).report(token: 'tok', userId: 'u1'),
      () => MockClient((r) async {
        path = r.url.path;
        body = jsonDecode(r.body) as Map<String, dynamic>;
        return http.Response('{"tracking_id":"x"}', 201);
      }),
    );
    expect(sent, isTrue);
    expect(path, '/api/v1/alerts');
    expect(body['alert_type'], 'DURESS');
    expect(body['user_id'], 'u1');
    expect(body['latitude'], 5.6);
    expect(body['location_source'], 'GPS');
    expect(queued, isEmpty);
  });

  test('queues it, marked as duress, when the network is down', () async {
    final queued = <AlertModel>[];
    final sent = await http.runWithClient(
      () => DuressReporter(
        ApiService(baseUrl: 'https://api.test'),
        () async => throw Exception('no location'),
        queue: (a) async => queued.add(a),
      ).report(token: 'tok', userId: 'u1'),
      () => MockClient((r) async => throw http.ClientException('offline')),
    );
    expect(sent, isFalse);
    expect(queued, hasLength(1));
    expect(queued.single.isDuress, isTrue);
    expect(queued.single.alertType, 'DURESS');
    expect(queued.single.locationSource, 'UNKNOWN');
  });

  test('queues it when the send request does not complete', () async {
    final queued = <AlertModel>[];
    final sent = await http.runWithClient(
      () => DuressReporter(
        ApiService(baseUrl: 'https://api.test'),
        () async => fix,
        queue: (a) async => queued.add(a),
        sendTimeout: const Duration(milliseconds: 1),
      ).report(token: 'tok', userId: 'u1'),
      () => MockClient((r) => Completer<http.Response>().future),
    );
    expect(sent, isFalse);
    expect(queued, hasLength(1));
    expect(queued.single.isDuress, isTrue);
  });
}
