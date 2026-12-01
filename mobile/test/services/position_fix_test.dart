import 'dart:convert';

import 'package:community_alert_app/models/alert_model.dart';
import 'package:community_alert_app/services/api_service.dart';
import 'package:community_alert_app/services/position_fix.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

void main() {
  group('PositionFix', () {
    test('a fresh fix is GPS', () {
      final fix =
          PositionFix.resolve(freshLatitude: 5.6037, freshLongitude: -0.187);
      expect(fix.source, 'GPS');
      expect(fix.describe(), '5.6037° N, 0.1870° W');
    });

    test('without a fresh fix the last known position is used and marked', () {
      final last = PositionFix.fromReading(-1.2921, 36.8219);
      final fix = PositionFix.resolve(lastKnown: last);
      expect(fix.source, 'LAST_KNOWN');
      expect(fix.lat, -1.2921);
      expect(fix.describe(), '1.2921° S, 36.8219° E (LAST KNOWN)');
    });

    test('with no position at all nothing is made up', () {
      final fix = PositionFix.resolve(freshLatitude: 0, freshLongitude: 0);
      expect(fix.isKnown, isFalse);
      expect(fix.source, 'UNKNOWN');
      expect(fix.latitude, isNull);
      expect(fix.describe(), 'NO FIX');
      expect(PositionFix.fromReading(null, 3), isNull);
      expect(PositionFix.fromReading(95, 3), isNull);
    });
  });

  test('an alert keeps how its position was obtained', () {
    final a = AlertModel(
      id: 'a1',
      userId: 'u1',
      alertType: 'FIRE',
      latitude: 0,
      longitude: 0,
      content: 'x',
      status: 'PENDING',
      timestamp: 't',
      updatedAt: 't',
      locationSource: 'UNKNOWN',
    );
    expect(AlertModel.fromMap(a.toMap()).locationSource, 'UNKNOWN');
    final old = a.toMap()..remove('location_source');
    expect(AlertModel.fromMap(old).locationSource, 'GPS');
  });

  group('ApiService.triggerSOS', () {
    Future<Map<String, dynamic>> sosBody(double? lat, double? lng,
        {String source = 'GPS'}) async {
      late http.Request sent;
      final ok = await http.runWithClient(
        () => ApiService(baseUrl: 'https://api.test')
            .triggerSOS(lat, lng, 'tok', locationSource: source),
        () => MockClient((r) async {
          sent = r;
          return http.Response('{}', 201);
        }),
      );
      expect(ok, isTrue);
      return jsonDecode(sent.body) as Map<String, dynamic>;
    }

    test('sends the position and how it was obtained', () async {
      expect(await sosBody(5.6, -0.19, source: 'LAST_KNOWN'), {
        'latitude': 5.6,
        'longitude': -0.19,
        'location_source': 'LAST_KNOWN'
      });
    });

    test('still goes out without a position', () async {
      expect(await sosBody(null, null), {'location_source': 'UNKNOWN'});
    });
  });
}
