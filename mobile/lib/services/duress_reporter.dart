import 'package:uuid/uuid.dart';

import '../models/alert_model.dart';
import 'api_service.dart';
import 'position_fix.dart';

/// Sends the silent duress alert when the app is unlocked under duress
/// (for example after repeated failed fingerprint attempts).
///
/// Nothing on the device shows it happened: no logs, no notifications, no
/// permission prompts, no entry in any list. If the network is down the
/// alert waits in the offline queue, marked as duress, and goes with the
/// next sync. The server treats it as SECRET and never confirms it back to
/// the device.
class DuressReporter {
  final ApiService _api;
  final Future<PositionFix> Function() _position;
  final Future<void> Function(AlertModel alert)? _queue;
  final String Function() _newId;
  final Duration _sendTimeout;

  DuressReporter(this._api, this._position,
      {Future<void> Function(AlertModel alert)? queue,
      String Function()? newId,
      Duration sendTimeout = const Duration(seconds: 10)})
      : _queue = queue,
        _newId = newId ?? (() => const Uuid().v4()),
        _sendTimeout = sendTimeout;

  /// Sends (or queues) the alert. Returns whether it reached the server.
  Future<bool> report({required String token, required String userId}) async {
    PositionFix fix;
    try {
      fix = await _position();
    } catch (_) {
      fix = const PositionFix.unknown();
    }
    final now = DateTime.now().toUtc().toIso8601String();
    final alert = AlertModel(
      id: _newId(),
      userId: userId,
      alertType: 'DURESS',
      latitude: fix.lat,
      longitude: fix.lng,
      locationSource: fix.source,
      content: '',
      status: 'PENDING',
      timestamp: now,
      updatedAt: now,
      isDuress: true,
    );
    var sent = false;
    try {
      sent = await _api.submitAlert(alert, token).timeout(_sendTimeout);
    } catch (_) {}
    final queue = _queue;
    if (!sent && queue != null) {
      try {
        await queue(alert);
      } catch (_) {}
    }
    return sent;
  }
}
