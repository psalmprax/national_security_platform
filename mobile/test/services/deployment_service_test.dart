import 'dart:convert';

import 'package:community_alert_app/services/api_service.dart';
import 'package:community_alert_app/services/deployment_service.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:shared_preferences/shared_preferences.dart';

const ghana = {
  'country': {'iso2': 'GH', 'iso3': 'GHA', 'name': 'Ghana'},
  'labels': {'level1': 'Region', 'level2': 'District'},
  'calling_code': 233,
  'privacy': {
    'law': 'Data Protection Act, 2012',
    'authority': 'Data Protection Commission'
  },
  'traditional_rulers': false,
};

const nigeria = {
  'country': {'iso2': 'NG', 'iso3': 'NGA', 'name': 'Nigeria'},
  'labels': {'level1': 'State', 'level2': 'LGA'},
  'calling_code': 234,
  'identity': {
    'code': 'NIN',
    'label': 'National Identification Number',
    'length': 11
  },
  'traditional_rulers': true,
};

void main() {
  test('reads each country from the server', () {
    final gh = DeploymentInfo.fromJson(ghana)!;
    expect(gh.name, 'Ghana');
    expect(gh.phoneHint, '+233 …');
    expect(gh.level2, 'District');
    expect(gh.hasIdCheck, isFalse);
    expect(gh.traditionalRulers, isFalse);
    expect(gh.privacyLaw, 'Data Protection Act, 2012');

    final ng = DeploymentInfo.fromJson(nigeria)!;
    expect(ng.level2, 'LGA');
    expect(ng.hasIdCheck, isTrue);
    expect(ng.idCode, 'NIN');
    expect(ng.idLength, 11);
    expect(ng.traditionalRulers, isTrue);

    expect(ng.idHint, '11 digits');
    expect(ng.idNumeric, isTrue);

    final ghCard = DeploymentInfo.fromJson({
      ...ghana,
      'identity': {
        'code': 'Ghana Card PIN',
        'label': 'Ghana Card Personal Identification Number',
        'example': 'GHA-123456789-1',
        'numeric': false,
        'pattern': r'^[A-Z]{3}-\d{8,9}-\d$',
        'max_length': 15,
        'length': 0,
      },
    })!;
    expect(ghCard.hasIdCheck, isTrue);
    expect(ghCard.idHint, 'GHA-123456789-1');
    expect(ghCard.idNumeric, isFalse);

    expect(DeploymentInfo.fromJson(null), isNull);
    expect(DeploymentInfo.fromJson({'country': 'x'}), isNull);
    final bare = DeploymentInfo.fromJson({
      'country': {'name': 'Somewhere'}
    })!;
    expect(bare.phoneHint, '+…');
    expect(bare.level1, 'Region');
  });

  test('loads, keeps a copy for offline starts, and lists areas', () async {
    SharedPreferences.setMockInitialValues({});
    final svc = DeploymentService(ApiService(baseUrl: 'https://api.test'));
    final areas = await http.runWithClient(() async {
      await svc.load();
      return svc.areas(2);
    },
        () => MockClient((r) async {
              if (r.url.path == '/api/v1/deployment') {
                return http.Response(jsonEncode(ghana), 200);
              }
              expect(r.url.queryParameters['level'], '2');
              return http.Response(
                  jsonEncode({
                    'areas': [
                      {'id': 'd1', 'name': 'Ho Municipal', 'parent_id': 'r1'},
                      {'bad': true},
                    ]
                  }),
                  200);
            }));
    expect(svc.info?.name, 'Ghana');
    expect(areas, hasLength(1));
    expect(areas.single.parentId, 'r1');

    // Offline next time: the kept copy still says Ghana.
    final offline = DeploymentService(ApiService(baseUrl: 'https://api.test'));
    await http.runWithClient(offline.load,
        () => MockClient((r) async => throw http.ClientException('offline')));
    expect(offline.info?.name, 'Ghana');
  });
}
