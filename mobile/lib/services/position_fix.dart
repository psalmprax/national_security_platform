/// Where a report was sent from, and how that position was obtained.
///
/// A report is never placed at a made-up spot: without a current fix the
/// device's last known position is used and marked as such, and without any
/// fix the report goes out with no position (the server stores it as
/// UNKNOWN and responders contact the reporter).
class PositionFix {
  final double? latitude;
  final double? longitude;

  /// GPS (a current fix), LAST_KNOWN or UNKNOWN.
  final String source;

  const PositionFix._(this.latitude, this.longitude, this.source);

  const PositionFix.unknown() : this._(null, null, 'UNKNOWN');

  bool get isKnown => source != 'UNKNOWN';

  /// Coordinates to send: 0, 0 when unknown (the server ignores them).
  double get lat => latitude ?? 0;
  double get lng => longitude ?? 0;

  /// Picks the best position available: a fresh fix, else the last known
  /// one, else none.
  static PositionFix resolve({
    double? freshLatitude,
    double? freshLongitude,
    PositionFix? lastKnown,
  }) {
    if (_valid(freshLatitude, freshLongitude)) {
      return PositionFix._(freshLatitude, freshLongitude, 'GPS');
    }
    final last = lastKnown;
    if (last != null && _valid(last.latitude, last.longitude)) {
      return PositionFix._(last.latitude, last.longitude, 'LAST_KNOWN');
    }
    return const PositionFix.unknown();
  }

  /// A live reading from the device, kept as the last known position.
  static PositionFix? fromReading(double? latitude, double? longitude) =>
      _valid(latitude, longitude)
          ? PositionFix._(latitude, longitude, 'GPS')
          : null;

  static bool _valid(double? lat, double? lng) =>
      lat != null &&
      lng != null &&
      lat.isFinite &&
      lng.isFinite &&
      lat >= -90 &&
      lat <= 90 &&
      lng >= -180 &&
      lng <= 180 &&
      !(lat == 0 && lng == 0);

  /// e.g. "5.6037° N, 0.1870° W", or "NO FIX".
  String describe() {
    if (!isKnown) return 'NO FIX';
    final ns = lat >= 0 ? 'N' : 'S';
    final ew = lng >= 0 ? 'E' : 'W';
    final last = source == 'LAST_KNOWN' ? ' (LAST KNOWN)' : '';
    return '${lat.abs().toStringAsFixed(4)}° $ns, ${lng.abs().toStringAsFixed(4)}° $ew$last';
  }
}
