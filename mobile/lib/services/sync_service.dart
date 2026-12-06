import 'dart:async';
import 'dart:io' show Platform;
import 'package:flutter/foundation.dart' show kIsWeb, debugPrint;
import 'persistence_service.dart';
import 'api_service.dart';
import 'auth_service.dart';

class SyncService {
  final PersistenceService _persistenceService;
  final ApiService _apiService;
  final AuthService _authService;
  Timer? _syncTimer;
  bool _isSyncing = false;
  DateTime? _lastHeartbeat;

  /// Check-in cadence. Command treats a device as offline after 15 minutes
  /// without one, so this tolerates two missed heartbeats.
  static const heartbeatInterval = Duration(minutes: 5);
  static const appVersion = '1.0.0';

  SyncService(this._persistenceService, this._apiService, this._authService);

  void startAutoSync() {
    _syncTimer = Timer.periodic(const Duration(seconds: 30), (_) => syncNow());
    syncNow();
  }

  void stopAutoSync() {
    _syncTimer?.cancel();
  }

  Future<void> syncNow() async {
    if (_isSyncing || !_authService.isAuthenticated) return;
    _isSyncing = true;

    try {
      final token = _authService.token;
      if (token == null) {
        _isSyncing = false;
        return;
      }

      final unsynced = await _persistenceService.getUnsyncedAlerts();
      await _maybeHeartbeat(token, unsynced.length);
      if (unsynced.isEmpty) {
        _isSyncing = false;
        return;
      }

      // Queued duress alerts are not mentioned in the device's logs.
      final visible = unsynced.where((a) => !a.isDuress).length;
      if (visible > 0) debugPrint('🔄 Syncing $visible alerts to backend...');

      for (final alert in unsynced) {
        final success = await _apiService.submitAlert(alert, token);
        if (success) {
          await _persistenceService.markAsSynced(alert.id);
        }
      }
    } catch (e) {
      debugPrint('❌ Sync loop error: $e');
    } finally {
      _isSyncing = false;
    }
  }

  Future<void> _maybeHeartbeat(String token, int queued) async {
    final now = DateTime.now();
    if (_lastHeartbeat != null &&
        now.difference(_lastHeartbeat!) < heartbeatInterval) {
      return;
    }
    final ok = await _apiService.sendHeartbeat(
      token: token,
      queuedAlerts: queued,
      platform: kIsWeb ? 'web' : Platform.operatingSystem,
      appVersion: appVersion,
    );
    // Retry on the next 30 s sync tick if the network was down.
    if (ok) _lastHeartbeat = now;
  }
}
