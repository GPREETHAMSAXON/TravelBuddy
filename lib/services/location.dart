import 'package:flutter/material.dart';
import 'package:geolocator/geolocator.dart';

import '../api/catalog_api.dart';

/// The phone's location, asked for only when a feature needs it, with a
/// sentence first explaining why.
class LocationService {
  static LatLng? last;

  /// Whether permission is already granted (no prompt).
  static Future<bool> granted() async {
    final p = await Geolocator.checkPermission();
    return p == LocationPermission.always || p == LocationPermission.whileInUse;
  }

  /// Asks (after showing [why] in a dialog) and returns one position, or
  /// null when the user says no or location is off.
  static Future<LatLng?> current(BuildContext context, {required String why, bool accurate = false}) async {
    try {
      if (!await Geolocator.isLocationServiceEnabled()) {
        if (context.mounted) {
          ScaffoldMessenger.of(context).showSnackBar(
            const SnackBar(content: Text('Location is switched off on this device.')),
          );
        }
        return null;
      }
      var p = await Geolocator.checkPermission();
      if (p == LocationPermission.denied) {
        if (!context.mounted) return null;
        final ok = await showDialog<bool>(
          context: context,
          builder: (ctx) => AlertDialog(
            title: const Text('Use your location?'),
            content: Text(why),
            actions: [
              TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Not now')),
              FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('Continue')),
            ],
          ),
        );
        if (ok != true) return null;
        p = await Geolocator.requestPermission();
      }
      if (p == LocationPermission.denied || p == LocationPermission.deniedForever) {
        if (p == LocationPermission.deniedForever && context.mounted) {
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(
              content: const Text('Location permission is off for TravelBuddy.'),
              action: SnackBarAction(label: 'Settings', onPressed: Geolocator.openAppSettings),
            ),
          );
        }
        return null;
      }
      return await position(accurate: accurate);
    } catch (_) {
      return null;
    }
  }

  /// A position without any prompt; permission must already be granted.
  static Future<LatLng?> position({bool accurate = false}) async {
    try {
      final pos = await Geolocator.getCurrentPosition(
        locationSettings: LocationSettings(
          accuracy: accurate ? LocationAccuracy.high : LocationAccuracy.medium,
          timeLimit: const Duration(seconds: 15),
        ),
      );
      return last = LatLng(pos.latitude, pos.longitude);
    } catch (_) {
      try {
        final known = await Geolocator.getLastKnownPosition();
        if (known == null) return last;
        return last = LatLng(known.latitude, known.longitude);
      } catch (_) {
        return last;
      }
    }
  }
}
