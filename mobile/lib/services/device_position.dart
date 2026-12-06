import 'dart:async';

import 'package:location/location.dart';

import 'position_fix.dart';

/// The device's position, read without ever showing anything on screen.
///
/// [current] only asks for a reading when location is already switched on
/// and allowed: under duress a permission dialog would give the user away.
class DevicePosition {
  final Location _location;
  PositionFix? _last;

  DevicePosition([Location? location]) : _location = location ?? Location();

  /// The last reading this session, if any.
  PositionFix? get last => _last;

  Future<PositionFix> current(
      {Duration timeout = const Duration(seconds: 8)}) async {
    double? lat, lng;
    try {
      final allowed = await _location.hasPermission();
      final on = await _location.serviceEnabled();
      if (on &&
          (allowed == PermissionStatus.granted ||
              allowed == PermissionStatus.grantedLimited)) {
        final d = await _location.getLocation().timeout(timeout);
        lat = d.latitude;
        lng = d.longitude;
      }
    } catch (_) {
      // No reading: fall back to the last one, or none.
    }
    final fix = PositionFix.resolve(
        freshLatitude: lat, freshLongitude: lng, lastKnown: _last);
    if (fix.source == 'GPS') _last = fix;
    return fix;
  }
}
