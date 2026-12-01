import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:firebase_core/firebase_core.dart';
import 'package:firebase_messaging/firebase_messaging.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_local_notifications/flutter_local_notifications.dart';
import 'package:unifiedpush/unifiedpush.dart';

import 'api_service.dart';

/// Push notifications, so new messages and warnings reach a phone whose app
/// is closed.
///
/// Two ways, chosen by what the deployment offers (GET /api/v1/push/config):
///
///  * UnifiedPush (Android): notifications come through a push server the
///    deployment chooses — its own ntfy server on its own network, for
///    example — via a distributor app on the phone. No Google, no Firebase,
///    no internet needed. Preferred when the deployment offers it and the
///    phone has a distributor.
///  * Firebase, when the app was built with a Firebase project:
///
///      flutter build apk --dart-define=FIREBASE_API_KEY=... \
///        --dart-define=FIREBASE_APP_ID=... \
///        --dart-define=FIREBASE_SENDER_ID=... \
///        --dart-define=FIREBASE_PROJECT_ID=...
///
/// A notification says little ("New message", or a warning's headline); what
/// a message is about is fetched from the platform when the app opens.
class PushService {
  static const _apiKey = String.fromEnvironment('FIREBASE_API_KEY');
  static const _appId = String.fromEnvironment('FIREBASE_APP_ID');
  static const _senderId = String.fromEnvironment('FIREBASE_SENDER_ID');
  static const _projectId = String.fromEnvironment('FIREBASE_PROJECT_ID');

  final ApiService _api;
  final bool _configured;
  final UnifiedPushLink? _unifiedPush;
  final LocalNotifier _notifier;
  bool _initialised = false;
  String? _pushToken;
  String? _sessionToken;
  VoidCallback? _onMessage;
  bool _viaUnifiedPush = false;
  final List<StreamSubscription<dynamic>> _subs = [];

  PushService(
    this._api, {
    bool? configured,
    UnifiedPushLink? unifiedPush,
    LocalNotifier? notifier,
  })  : _configured = configured ??
            (_apiKey.isNotEmpty &&
                _appId.isNotEmpty &&
                _senderId.isNotEmpty &&
                _projectId.isNotEmpty &&
                !kIsWeb),
        _unifiedPush = unifiedPush,
        _notifier = notifier ?? SystemNotifier();

  /// Whether this build can receive push at all.
  bool get enabled => _configured || _unifiedPush != null;

  /// Whether notifications currently come through UnifiedPush.
  bool get viaUnifiedPush => _viaUnifiedPush;

  /// Registers this phone for the signed-in user. [onMessage] runs when a
  /// notification arrives or is tapped (the inbox refreshes). In duress mode
  /// the phone is removed from push instead: whoever holds it must not be
  /// shown official traffic.
  Future<void> start({
    required String sessionToken,
    required bool duress,
    required VoidCallback onMessage,
  }) async {
    if (!enabled) return;
    _sessionToken = sessionToken;
    _onMessage = onMessage;
    final up = _unifiedPush;
    var distributorSaved = false;
    if (up != null) {
      try {
        // Listen first: a phone woken by a notification gets it here.
        distributorSaved = await up.initialize(
          onEndpoint: _onEndpoint,
          onMessage: _onPushMessage,
          onUnregistered: () => _viaUnifiedPush = false,
        );
      } catch (e) {
        debugPrint('UnifiedPush unavailable: $e');
      }
    }
    if (duress) {
      await stop(sessionToken);
      if (_configured) {
        try {
          await _init();
          await FirebaseMessaging.instance.deleteToken();
        } catch (_) {}
      }
      return;
    }
    final config = await _api.fetchPushConfig(sessionToken);

    // UnifiedPush when the deployment sends through it (or, when it cannot
    // be asked, when this phone already uses it).
    if (up != null && (config?.unifiedPush ?? distributorSaved)) {
      try {
        final ok = distributorSaved || await up.useDistributor();
        if (ok) {
          await up.register(vapid: config?.vapidKey);
          _viaUnifiedPush = true;
          return; // the endpoint arrives in _onEndpoint
        }
        debugPrint('No UnifiedPush distributor on this phone');
      } catch (e) {
        debugPrint('UnifiedPush registration failed: $e');
      }
    }
    if (_configured && (config?.firebase ?? true)) {
      await _startFirebase(sessionToken);
    }
  }

  Future<void> _onEndpoint(String url, String? p256dh, String? auth) async {
    final session = _sessionToken;
    if (p256dh == null || auth == null) {
      // Without keys the server cannot encrypt for this phone.
      debugPrint('UnifiedPush endpoint without Web Push keys; not used');
      return;
    }
    final previous = _pushToken;
    _pushToken = url;
    if (session == null) return;
    if (previous != null && previous != url) {
      await _api.removePushToken(session, previous);
    }
    await _api.registerPushToken(session, url, 'android-unifiedpush',
        keys: {'p256dh': p256dh, 'auth': auth});
  }

  Future<void> _onPushMessage(Uint8List content) async {
    var title = 'New message';
    var body = 'Open the app to read it.';
    try {
      final j = jsonDecode(utf8.decode(content)) as Map<String, dynamic>;
      title = (j['title'] as String?)?.trim().isNotEmpty == true
          ? j['title'] as String
          : title;
      body = (j['body'] as String?) ?? body;
    } catch (_) {
      // Not ours, or not readable: still say something arrived.
    }
    try {
      await _notifier.show(title, body);
    } catch (e) {
      debugPrint('Notification not shown: $e');
    }
    _onMessage?.call();
  }

  Future<void> _startFirebase(String sessionToken) async {
    try {
      await _init();
      final messaging = FirebaseMessaging.instance;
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
        ..add(FirebaseMessaging.onMessage.listen((_) => _onMessage?.call()))
        ..add(FirebaseMessaging.onMessageOpenedApp
            .listen((_) => _onMessage?.call()));
    } catch (e) {
      debugPrint('Push notifications unavailable: $e');
    }
  }

  /// Stops push to this phone (sign-out, duress).
  Future<void> stop(String? sessionToken) async {
    if (!enabled) return;
    for (final s in _subs) {
      await s.cancel();
    }
    _subs.clear();
    if (_viaUnifiedPush || _unifiedPush != null) {
      try {
        await _unifiedPush?.unregister();
      } catch (_) {}
      _viaUnifiedPush = false;
    }
    final t = _pushToken;
    _pushToken = null;
    _sessionToken = null;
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

/// The phone's UnifiedPush connection (a distributor app such as ntfy).
abstract class UnifiedPushLink {
  /// Starts listening; true when a distributor is already chosen.
  Future<bool> initialize({
    required void Function(String url, String? p256dh, String? auth)
        onEndpoint,
    required void Function(Uint8List content) onMessage,
    required void Function() onUnregistered,
  });

  /// Uses the distributor already chosen, or the phone's default one; false
  /// when there is none.
  Future<bool> useDistributor();

  /// Asks the distributor for an endpoint (it arrives in onEndpoint).
  Future<void> register({String? vapid});

  Future<void> unregister();

  /// The link on Android; null elsewhere (iOS uses Firebase/APNs only).
  static UnifiedPushLink? forPlatform() =>
      !kIsWeb && defaultTargetPlatform == TargetPlatform.android
          ? PluginUnifiedPushLink()
          : null;
}

/// [UnifiedPushLink] through the unifiedpush plugin. Messages arrive
/// decrypted (the plugin holds the phone's Web Push keys).
class PluginUnifiedPushLink implements UnifiedPushLink {
  static const _instance = 'nsp';

  @override
  Future<bool> initialize({
    required void Function(String url, String? p256dh, String? auth)
        onEndpoint,
    required void Function(Uint8List content) onMessage,
    required void Function() onUnregistered,
  }) {
    return UnifiedPush.initialize(
      onNewEndpoint: (PushEndpoint e, String instance) {
        if (instance != _instance) return;
        onEndpoint(e.url, e.pubKeySet?.pubKey, e.pubKeySet?.auth);
      },
      onMessage: (PushMessage m, String instance) {
        if (instance != _instance) return;
        onMessage(m.decrypted ? m.content : Uint8List(0));
      },
      onUnregistered: (String instance) {
        if (instance == _instance) onUnregistered();
      },
      onRegistrationFailed: (FailedReason reason, String instance) {
        debugPrint('UnifiedPush registration failed: $reason');
      },
    );
  }

  @override
  Future<bool> useDistributor() =>
      UnifiedPush.tryUseCurrentOrDefaultDistributor();

  @override
  Future<void> register({String? vapid}) =>
      UnifiedPush.register(instance: _instance, vapid: vapid);

  @override
  Future<void> unregister() => UnifiedPush.unregister(_instance);
}

/// Shows a notification on the phone.
abstract class LocalNotifier {
  Future<void> show(String title, String body);
}

/// [LocalNotifier] through the system's notification tray.
class SystemNotifier implements LocalNotifier {
  final FlutterLocalNotificationsPlugin _plugin =
      FlutterLocalNotificationsPlugin();
  bool _ready = false;
  int _next = 1;

  @override
  Future<void> show(String title, String body) async {
    if (!_ready) {
      await _plugin.initialize(
        settings: const InitializationSettings(
          android: AndroidInitializationSettings('@mipmap/ic_launcher'),
        ),
      );
      _ready = true;
    }
    await _plugin.show(
      id: _next++,
      title: title,
      body: body,
      notificationDetails: const NotificationDetails(
        android: AndroidNotificationDetails(
          'nsp_messages',
          'Messages and warnings',
          channelDescription: 'New messages and public warnings',
          importance: Importance.max,
          priority: Priority.high,
        ),
      ),
    );
  }
}
