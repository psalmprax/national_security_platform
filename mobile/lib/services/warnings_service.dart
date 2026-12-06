import 'package:flutter/foundation.dart';

import 'api_service.dart';
import 'position_fix.dart';

/// A public warning for an area of the country (CAP 1.2 fields).
class PublicWarning {
  final String id;
  final String event;
  final String headline;
  final String instruction;
  final String description;
  final String severity;
  final String urgency;
  final String areaDesc;
  final String senderName;
  final DateTime sent;
  final DateTime expires;

  /// The area as GeoJSON (Polygon or MultiPolygon), for telling whether
  /// the phone is in it.
  final Map<String, dynamic>? area;

  /// Whether the phone is in the area; null when its position is unknown.
  bool? here;

  PublicWarning({
    required this.id,
    required this.event,
    required this.headline,
    required this.instruction,
    required this.description,
    required this.severity,
    required this.urgency,
    required this.areaDesc,
    required this.senderName,
    required this.sent,
    required this.expires,
    this.area,
    this.here,
  });

  static PublicWarning? fromJson(Map<String, dynamic> j) {
    final id = j['id'];
    final sent = DateTime.tryParse('${j['sent']}');
    final expires = DateTime.tryParse('${j['expires']}');
    if (id is! String || sent == null || expires == null) return null;
    String text(String k) => j[k] is String ? j[k] as String : '';
    return PublicWarning(
      id: id,
      event: text('event'),
      headline: text('headline').isNotEmpty ? text('headline') : text('event'),
      instruction: text('instruction'),
      description: text('description'),
      severity: text('severity'),
      urgency: text('urgency'),
      areaDesc: text('area_desc'),
      senderName: text('sender_name'),
      sent: sent,
      expires: expires,
      area: j['area'] is Map<String, dynamic>
          ? j['area'] as Map<String, dynamic>
          : null,
      here: j['here'] is bool ? j['here'] as bool : null,
    );
  }

  bool get active => expires.isAfter(DateTime.now());

  /// Extreme first, then Severe, Moderate, Minor.
  int get rank =>
      const {'Extreme': 0, 'Severe': 1, 'Moderate': 2, 'Minor': 3}[severity] ??
      4;
}

/// Whether a point is inside a GeoJSON Polygon or MultiPolygon (even-odd
/// rule; holes count as outside).
bool pointInArea(Map<String, dynamic>? area, double lat, double lon) {
  if (area == null) return false;
  final type = area['type'];
  final coords = area['coordinates'];
  if (coords is! List) return false;
  final polygons = type == 'Polygon'
      ? [coords]
      : type == 'MultiPolygon'
          ? coords
          : const [];
  for (final p in polygons) {
    if (p is! List) continue;
    var inside = false;
    for (final ring in p) {
      if (ring is! List) continue;
      for (var i = 0, j = ring.length - 1; i < ring.length; j = i++) {
        final a = ring[i], b = ring[j];
        if (a is! List || b is! List || a.length < 2 || b.length < 2) continue;
        final xi = (a[0] as num).toDouble(), yi = (a[1] as num).toDouble();
        final xj = (b[0] as num).toDouble(), yj = (b[1] as num).toDouble();
        if ((yi > lat) != (yj > lat) &&
            lon < (xj - xi) * (lat - yi) / (yj - yi) + xi) {
          inside = !inside;
        }
      }
    }
    if (inside) return true;
  }
  return false;
}

/// Keeps the country's public warnings: loaded over HTTP (no sign-in
/// needed), then kept current from the live link while the app is open.
/// Warnings for where the phone is come first.
class WarningsService extends ChangeNotifier {
  final ApiService _api;
  final Future<PositionFix> Function()? _position;
  final Map<String, PublicWarning> _byId = {};
  PositionFix _fix = const PositionFix.unknown();

  WarningsService(this._api, {Future<PositionFix> Function()? position})
      : _position = position;

  /// Warnings in force: here first, then by severity, then newest.
  List<PublicWarning> get active {
    final list = _byId.values.where((w) => w.active).toList()
      ..sort((a, b) {
        final h = (b.here == true ? 1 : 0) - (a.here == true ? 1 : 0);
        if (h != 0) return h;
        final r = a.rank - b.rank;
        if (r != 0) return r;
        return b.sent.compareTo(a.sent);
      });
    return list;
  }

  /// How many warnings in force cover where the phone is.
  int get hereCount => active.where((w) => w.here == true).length;

  Future<void> load() async {
    if (_position != null) {
      try {
        _fix = await _position!();
      } catch (_) {
        // Without a position every warning is shown, none as "here".
      }
    }
    final rows = await _api.fetchActiveWarnings(
        latitude: _fix.latitude, longitude: _fix.longitude);
    if (rows == null) return;
    _byId.clear();
    for (final r in rows) {
      final w = PublicWarning.fromJson(r);
      if (w != null) _byId[w.id] = w;
    }
    notifyListeners();
  }

  /// A message from the live link: a new warning, or a withdrawal.
  void receive(Map<String, dynamic> msg) {
    final w = msg['warning'] is Map<String, dynamic>
        ? PublicWarning.fromJson(msg['warning'] as Map<String, dynamic>)
        : null;
    if (w == null) return;
    if (msg['kind'] == 'cancel') {
      if (_byId.remove(w.id) != null) notifyListeners();
      return;
    }
    final lat = _fix.latitude, lon = _fix.longitude;
    if (lat != null && lon != null) w.here = pointInArea(w.area, lat, lon);
    _byId[w.id] = w;
    notifyListeners();
  }
}
