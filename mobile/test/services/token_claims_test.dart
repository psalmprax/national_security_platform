import 'dart:convert';

import 'package:community_alert_app/services/token_claims.dart';
import 'package:flutter_test/flutter_test.dart';

String token(Map<String, dynamic> claims) {
  String part(Object o) =>
      base64Url.encode(utf8.encode(jsonEncode(o))).replaceAll('=', '');
  return '${part({'alg': 'HS256'})}.${part(claims)}.sig';
}

void main() {
  test('reads who the session belongs to', () {
    final t = token({
      'user_id': '6f982850-1111-2222-3333-444455556666',
      'role': 'AGENCY_OFFICER',
      'exp': 1796116364,
    });
    expect(tokenClaims(t)?['user_id'], '6f982850-1111-2222-3333-444455556666');
    expect(tokenClaims(t)?['role'], 'AGENCY_OFFICER');
    expect(tokenExpiry(t), DateTime.utc(2026, 12, 1, 9, 12, 44));
  });

  test('anything that is not a token gives nothing', () {
    expect(tokenClaims(null), isNull);
    expect(tokenClaims('not-a-token'), isNull);
    expect(tokenClaims('a.!!!.c'), isNull);
    expect(tokenExpiry('a.b.c'), isNull);
  });
}
