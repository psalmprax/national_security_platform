import 'dart:convert';

/// The claims of a session token (a JWT), read without verifying it: the
/// app only needs to know who it is signed in as. The server verifies the
/// token on every request.
Map<String, dynamic>? tokenClaims(String? token) {
  if (token == null) return null;
  final parts = token.split('.');
  if (parts.length != 3) return null;
  try {
    final payload =
        utf8.decode(base64Url.decode(base64Url.normalize(parts[1])));
    final claims = jsonDecode(payload);
    return claims is Map<String, dynamic> ? claims : null;
  } catch (_) {
    return null;
  }
}

/// When the token expires, if it says.
DateTime? tokenExpiry(String? token) {
  final exp = tokenClaims(token)?['exp'];
  return exp is num
      ? DateTime.fromMillisecondsSinceEpoch(exp.toInt() * 1000, isUtc: true)
      : null;
}
