import 'dart:convert';
import 'package:http/http.dart' as http;
import 'package:flutter/foundation.dart' show kIsWeb, debugPrint;
import '../models/alert_model.dart';

class ApiService {
  final String _baseUrl;

  ApiService({String? baseUrl}) : _baseUrl = baseUrl ?? _getDefaultBaseUrl();

  static String _getDefaultBaseUrl() {
    if (kIsWeb) {
      // In web mode, we often use relative paths if served via gateway
      // or point to the gateway port.
      return '';
    }
    // Default for Android emulator to host machine
    return 'http://10.0.2.2:8085';
  }

  Future<Map<String, dynamic>?> login(
      String phoneNumber, String password) async {
    try {
      final url = Uri.parse('$_baseUrl/api/v1/auth/login');
      final response = await http.post(
        url,
        headers: {'Content-Type': 'application/json'},
        body: jsonEncode({
          'phone_number': phoneNumber,
          'password': password,
        }),
      );

      if (response.statusCode == 200) {
        return jsonDecode(response.body);
      }
      return null;
    } catch (e) {
      debugPrint('❌ Login error: $e');
      return null;
    }
  }

  Future<bool> requestAccess({
    required String fullName,
    required String email,
    required String phoneNumber,
    required String password,
    required String role,
    required String nin,
    required String stateId,
    required String lgaId,
    String? agencyId,
    String? rank,
    String? badgeNumber,
    String? monarchGrade,
    String? domainTerritory,
  }) async {
    try {
      final url = Uri.parse('$_baseUrl/api/v1/auth/request-access');
      final response = await http.post(
        url,
        headers: {'Content-Type': 'application/json'},
        body: jsonEncode({
          'full_name': fullName,
          'email': email,
          'phone_number': phoneNumber,
          'password': password,
          'role': role,
          'nin': nin,
          'state_id': stateId,
          'lga_id': lgaId,
          'agency_id': agencyId,
          'rank': rank,
          'badge_number': badgeNumber,
          'monarch_grade': monarchGrade,
          'domain_territory': domainTerritory,
        }),
      );

      return response.statusCode == 201;
    } catch (e) {
      debugPrint('❌ Request access error: $e');
      return false;
    }
  }

  Future<bool> onboard(String userId, String hwid, String publicKey,
      String signature, String token) async {
    try {
      final url = Uri.parse('$_baseUrl/api/v1/auth/onboard');
      final response = await http.post(
        url,
        headers: {
          'Content-Type': 'application/json',
          'Authorization': 'Bearer $token',
        },
        body: jsonEncode({
          'user_id': userId,
          'device_hwid': hwid,
          'public_key': publicKey,
          'signature': signature,
        }),
      );

      return response.statusCode == 200;
    } catch (e) {
      debugPrint('❌ Onboarding error: $e');
      return false;
    }
  }

  /// Reports that this device is alive so command can see field coverage.
  /// Returns false if the server could not be reached.
  Future<bool> sendHeartbeat({
    required String token,
    required int queuedAlerts,
    required String platform,
    required String appVersion,
  }) async {
    try {
      final response = await http
          .post(
            Uri.parse('$_baseUrl/api/v1/devices/heartbeat'),
            headers: {
              'Content-Type': 'application/json',
              'Authorization': 'Bearer $token',
            },
            body: jsonEncode({
              'platform': platform,
              'app_version': appVersion,
              'queued_alerts': queuedAlerts,
            }),
          )
          .timeout(const Duration(seconds: 10));
      return response.statusCode == 200;
    } catch (_) {
      return false;
    }
  }

  /// The deployment's country and settings (public).
  Future<Map<String, dynamic>?> fetchDeployment() async {
    try {
      final response = await http.get(Uri.parse('$_baseUrl/api/v1/deployment'));
      if (response.statusCode != 200) return null;
      final body = jsonDecode(response.body);
      return body is Map<String, dynamic> ? body : null;
    } catch (_) {
      return null;
    }
  }

  /// The names of the country's areas of one level (public).
  Future<List<dynamic>?> fetchDeploymentAreas(int level) async {
    try {
      final response = await http
          .get(Uri.parse('$_baseUrl/api/v1/deployment/areas?level=$level'));
      if (response.statusCode != 200) return null;
      final body = jsonDecode(response.body);
      return body is Map && body['areas'] is List
          ? body['areas'] as List
          : null;
    } catch (_) {
      return null;
    }
  }

  Future<bool> submitAlert(AlertModel alert, String token) async {
    try {
      final url = Uri.parse('$_baseUrl/api/v1/alerts');

      final payload = {
        'user_id': alert.userId,
        'alert_type': alert.alertType,
        'latitude': alert.latitude,
        'longitude': alert.longitude,
        'location_source': alert.locationSource,
        'content': alert.content,
      };

      final response = await http.post(
        url,
        headers: {
          'Content-Type': 'application/json',
          'Authorization': 'Bearer $token',
        },
        body: jsonEncode(payload),
      );

      // A duress alert leaves no trace in the device's logs.
      final quiet = alert.isDuress;
      if (response.statusCode == 201 || response.statusCode == 200) {
        if (!quiet) debugPrint('✅ Alert synchronized: ${alert.id}');
        return true;
      } else {
        if (!quiet) {
          debugPrint(
              '❌ Sync failed: ${response.statusCode} - ${response.body}');
        }
        return false;
      }
    } catch (e) {
      if (!alert.isDuress) debugPrint('❌ Network error during sync: $e');
      return false;
    }
  }

  Future<Map<String, dynamic>?> verifyNIN(String nin, String token) async {
    try {
      final url = Uri.parse('$_baseUrl/api/v1/auth/verify-id');
      final response = await http.post(
        url,
        headers: {
          'Content-Type': 'application/json',
          'Authorization': 'Bearer $token',
        },
        body: jsonEncode({'nin': nin}),
      );

      if (response.statusCode == 200) {
        return jsonDecode(response.body);
      }
      debugPrint(
          '❌ NIN Verification failed: ${response.statusCode} - ${response.body}');
      return null;
    } catch (e) {
      debugPrint('❌ NIN verification error: $e');
      return null;
    }
  }

  /// Sends an SOS. Without a position (no fix at all) it still goes out,
  /// marked UNKNOWN, so responders are told and can call the person.
  Future<bool> triggerSOS(double? latitude, double? longitude, String token,
      {String locationSource = 'GPS'}) async {
    final known = latitude != null && longitude != null;
    try {
      final url = Uri.parse('$_baseUrl/api/v1/sos');
      final response = await http.post(
        url,
        headers: {
          'Content-Type': 'application/json',
          'Authorization': 'Bearer $token',
        },
        body: jsonEncode({
          if (known) ...{'latitude': latitude, 'longitude': longitude},
          'location_source': known ? locationSource : 'UNKNOWN',
        }),
      );

      return response.statusCode == 201 || response.statusCode == 200;
    } catch (e) {
      debugPrint('❌ SOS trigger error: $e');
      return false;
    }
  }

  /// The signed-in user's messages, newest first. Null if unreachable.
  Future<List<Map<String, dynamic>>?> fetchInbox(String token,
      {int limit = 50}) async {
    try {
      final response = await http.get(
        Uri.parse('$_baseUrl/api/v1/inbox?limit=$limit'),
        headers: {'Authorization': 'Bearer $token'},
      );
      if (response.statusCode != 200) return null;
      final data = jsonDecode(response.body);
      if (data is! List) return null;
      return data.whereType<Map<String, dynamic>>().toList();
    } catch (e) {
      debugPrint('Inbox fetch error: $e');
      return null;
    }
  }

  /// Where and how to open the live link (MQTT) for the signed-in user.
  Future<Map<String, dynamic>?> fetchInboxLive(String token) async {
    try {
      final response = await http.get(
        Uri.parse('$_baseUrl/api/v1/inbox/live'),
        headers: {'Authorization': 'Bearer $token'},
      );
      if (response.statusCode != 200) return null;
      final data = jsonDecode(response.body);
      return data is Map<String, dynamic> ? data : null;
    } catch (e) {
      debugPrint('Live link settings error: $e');
      return null;
    }
  }

  /// Public warnings in force (no sign-in needed); with a position, each
  /// says whether the position is in its area.
  Future<List<Map<String, dynamic>>?> fetchActiveWarnings(
      {double? latitude, double? longitude}) async {
    try {
      final q = latitude != null && longitude != null
          ? '?lat=$latitude&lon=$longitude'
          : '';
      final response =
          await http.get(Uri.parse('$_baseUrl/api/v1/warnings/active$q'));
      if (response.statusCode != 200) return null;
      final data = jsonDecode(response.body);
      final list = data is Map ? data['warnings'] : null;
      if (list is! List) return null;
      return list.whereType<Map<String, dynamic>>().toList();
    } catch (e) {
      debugPrint('Warnings error: $e');
      return null;
    }
  }

  Future<bool> markInboxRead(String id, String token) async {
    try {
      final response = await http.post(
        Uri.parse('$_baseUrl/api/v1/inbox/$id/read'),
        headers: {'Authorization': 'Bearer $token'},
      );
      return response.statusCode == 200;
    } catch (e) {
      debugPrint('Inbox read error: $e');
      return false;
    }
  }

  /// How the deployment sends push notifications (Firebase, UnifiedPush or
  /// both), or null when it cannot be asked.
  Future<PushConfig?> fetchPushConfig(String token) async {
    try {
      final response = await http.get(
        Uri.parse('$_baseUrl/api/v1/push/config'),
        headers: {'Authorization': 'Bearer $token'},
      );
      if (response.statusCode != 200) return null;
      return PushConfig.fromJson(
          jsonDecode(response.body) as Map<String, dynamic>);
    } catch (e) {
      debugPrint('Push config error: $e');
      return null;
    }
  }

  /// Registers this install for push notifications: a Firebase token, or a
  /// UnifiedPush endpoint URL with the [keys] its messages are encrypted
  /// with (`p256dh` and `auth`).
  Future<bool> registerPushToken(
      String token, String pushToken, String platform,
      {Map<String, String>? keys}) async {
    try {
      final response = await http.post(
        Uri.parse('$_baseUrl/api/v1/auth/device-token'),
        headers: {
          'Content-Type': 'application/json',
          'Authorization': 'Bearer $token',
        },
        body: jsonEncode({
          'token': pushToken,
          'platform': platform,
          if (keys != null) 'keys': keys,
        }),
      );
      return response.statusCode == 200;
    } catch (e) {
      debugPrint('Push token registration error: $e');
      return false;
    }
  }

  /// Stops push notifications to this install.
  Future<bool> removePushToken(String token, String pushToken) async {
    try {
      final response = await http.delete(
        Uri.parse('$_baseUrl/api/v1/auth/device-token'),
        headers: {
          'Content-Type': 'application/json',
          'Authorization': 'Bearer $token',
        },
        body: jsonEncode({'token': pushToken}),
      );
      return response.statusCode == 200;
    } catch (e) {
      debugPrint('Push token removal error: $e');
      return false;
    }
  }

  /// Sets the language the user's messages are written in.
  Future<bool> setLanguage(String token, String language) async {
    try {
      final response = await http.put(
        Uri.parse('$_baseUrl/api/v1/me/language'),
        headers: {
          'Content-Type': 'application/json',
          'Authorization': 'Bearer $token',
        },
        body: jsonEncode({'language': language}),
      );
      return response.statusCode == 200;
    } catch (e) {
      debugPrint('Language update error: $e');
      return false;
    }
  }
}

/// How a deployment sends push notifications (GET /api/v1/push/config).
class PushConfig {
  final bool firebase;
  final bool unifiedPush;

  /// The deployment's VAPID public key, given to the UnifiedPush server.
  final String? vapidKey;

  const PushConfig(
      {this.firebase = false, this.unifiedPush = false, this.vapidKey});

  factory PushConfig.fromJson(Map<String, dynamic> j) => PushConfig(
        firebase: j['firebase'] == true,
        unifiedPush: j['unifiedpush'] == true,
        vapidKey: (j['vapid_public_key'] as String?)?.isNotEmpty == true
            ? j['vapid_public_key'] as String
            : null,
      );
}
