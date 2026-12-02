import 'package:community_alert_app/services/ads_service.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('ads only for the public, and only in a build that allows them', () {
    expect(adsAllowed(build: true, role: 'CITIZEN'), isTrue);
    for (final role in [
      'TACTICAL_COMMAND',
      'STRATEGIC_PLANNER',
      'CYBER_ANALYST',
      'TRADITIONAL_RULER',
      'SYSTEM_ADMIN',
      null,
    ]) {
      expect(adsAllowed(build: true, role: role), isFalse, reason: '$role');
    }
    expect(adsAllowed(build: false, role: 'CITIZEN'), isFalse);
  });

  test('builds have no ads unless they opt in', () {
    expect(buildAllowsAds, isFalse);
  });
}
