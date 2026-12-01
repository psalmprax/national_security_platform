import 'dart:async';

import 'package:firebase_core/firebase_core.dart';
import 'package:firebase_messaging/firebase_messaging.dart';
import 'package:flutter/foundation.dart';

import 'api_service.dart';

/// Push notifications, so new messages reach a phone whose app is closed.
///
/// The notification only says a message is waiting; what it is about is
/// fetched from the platform when the app opens. Push is on only when the
/// app was built with a Firebase project:
///
///   flutter build apk --dart-define=FIREBASE_API_KEY=... \
///     --dart-define=FIREBASE_APP_ID=... \
///     --dart-define=FIREBASE_SENDER_ID=... \
///     --dart-define=FIREBASE_PROJECT_ID=...
class PushService {
  static const _apiKey = String.fromEnvironment('FIREBASE_API_KEY');
  static const _appId = String.fromEnvironment('FIREBASE_APP_ID');
  static const _senderId = String.fromEnvironment('FIREBASE_SENDER_ID');
  static const _projectId = String.fromEnvironment('FIREBASE_PROJECT_ID');

  final ApiService _api;
  final bool _configured;
  bool _initialised = false;
  String? _pushToken;
  final List<StreamSubscription<dynamic>> _subs = [];

  PushService(this._api, {bool? configured})
      : _configured = configured ??
            (_apiKey.isNotEmpty &&
                _appId.isNotEmpty &&
                _senderId.isNotEmpty &&
                _projectId.isNotEmpty &&
                !kIsWeb);

  bool get enabled => _configured;

  /// Registers this phone for the signed-in user. [onMessage] runs when a
  /// notification arrives or is tapped (the inbox refreshes). In duress mode
  /// the phone is removed from push instead: whoever holds it must not be
  /// shown official traffic.
  Future<void> start({
    required String sessionToken,
    required bool duress,
    required VoidCallback onMessage,
  }) async {
    if (!_configured) return;
    try {
      await _init();
      final messaging = FirebaseMessaging.instance;
      if (duress) {
        await stop(sessionToken);
        await messaging.deleteToken();
        return;
      }
      await messaging.requestPermission();
      _pushToken = await messaging.getToken();
      final platform = defaultTargetPlatform.name;
      if (_pushToken != null) {
        await _api.registerPushToken(sessionToken, _pushToken!, platform);
      }
      for (final s in _subs) {
        await s.cancel();
      }
      _subs
        ..clear()
        ..add(messaging.onTokenRefresh.listen((t) {
          _pushToken = t;
          _api.registerPushToken(sessionToken, t, platform);
        }))
        ..add(FirebaseMessaging.onMessage.listen((_) => onMessage()))
        ..add(FirebaseMessaging.onMessageOpenedApp.listen((_) => onMessage()));
    } catch (e) {
      debugPrint('Push notifications unavailable: $e');
    }
  }

  /// Stops push to this phone (sign-out).
  Future<void> stop(String? sessionToken) async {
    if (!_configured) return;
    for (final s in _subs) {
      await s.cancel();
    }
    _subs.clear();
    final t = _pushToken;
    _pushToken = null;
    if (t != null && sessionToken != null) {
      await _api.removePushToken(sessionToken, t);
    }
  }

  Future<void> _init() async {
    if (_initialised) return;
    await Firebase.initializeApp(
      options: const FirebaseOptions(
        apiKey: _apiKey,
        appId: _appId,
        messagingSenderId: _senderId,
        projectId: _projectId,
      ),
    );
    _initialised = true;
  }
}
