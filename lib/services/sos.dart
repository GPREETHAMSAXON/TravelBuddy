import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:geolocator/geolocator.dart';
import 'package:url_launcher/url_launcher.dart';

import '../api/api_client.dart';
import '../api/api_error.dart';
import '../api/ids.dart';
import '../api/token_store.dart';

Map<String, dynamic> _m(Object? o) => (o as Map).cast<String, dynamic>();

class SosAlert {
  SosAlert(Map<String, dynamic> j)
      : name = j['name'] as String? ?? '',
        phone = j['phone'] as String? ?? '',
        channel = j['channel'] as String? ?? '',
        kind = j['kind'] as String? ?? '',
        status = j['status'] as String? ?? '';
  final String name;
  final String phone;
  final String channel;
  final String kind;
  final String status;
}

class SosIncident {
  SosIncident(Map<String, dynamic> j)
      : id = j['id'] as String,
        status = j['status'] as String? ?? 'open',
        openedAt = DateTime.tryParse(j['openedAt'] as String? ?? '')?.toLocal() ?? DateTime.now(),
        trackingUrl = j['trackingUrl'] as String? ?? '',
        acknowledged = j['acknowledged'] as bool? ?? false,
        alerts = [for (final a in (j['alerts'] as List?) ?? const []) if (a is Map) SosAlert(a.cast<String, dynamic>())],
        pingEverySeconds = (j['pingEverySeconds'] as num?)?.toInt() ?? 10,
        emergencyNumber = j['emergencyNumber'] as String? ?? '112';
  final String id;
  final String status;
  final DateTime openedAt;
  final String trackingUrl;
  final bool acknowledged;
  final List<SosAlert> alerts;
  final int pingEverySeconds;
  final String emergencyNumber;
  bool get open => status == 'open';
}

/// The SOS lifecycle: open with a location, send fixes every few seconds
/// while open (even in the background, with a visible notification on
/// Android), resume after a restart, and close with "I'm safe".
///
/// Opening is retried with the same clientId, so a flaky network never
/// creates two incidents.
class SosController extends ChangeNotifier {
  SosController._();
  static final SosController instance = SosController._();

  static const _clientKey = 'tb.sosClientId';

  ApiClient? _api;
  SosIncident? incident;
  bool opening = false;
  String? error;
  DateTime? lastSent;
  int queued = 0;

  StreamSubscription<Position>? _positions;
  Timer? _flush;
  Timer? _refresh;
  final List<Map<String, dynamic>> _pending = [];

  bool get active => incident?.open ?? false;

  Map<String, dynamic> _fix(Position p) => {
        'lat': p.latitude,
        'lng': p.longitude,
        'accuracyM': p.accuracy,
        'at': p.timestamp.toUtc().toIso8601String(),
      };

  /// After a restart: picks up an open incident and starts tracking again.
  Future<SosIncident?> resume(ApiClient api) async {
    _api = api;
    try {
      final j = await api.get('/v1/sos/active');
      if (j is! Map) return null;
      incident = SosIncident(j.cast<String, dynamic>());
      notifyListeners();
      if (incident!.open) await _startTracking();
      return incident;
    } on ApiException {
      return null;
    }
  }

  /// Presses SOS. [first] is a location fix if one is already known.
  Future<void> open(ApiClient api, {Position? first, String? note}) async {
    _api = api;
    opening = true;
    error = null;
    notifyListeners();
    // The same clientId until the incident exists, so retries are safe.
    var clientId = await SecureTokenStore.readExtra(_clientKey);
    if (clientId == null) {
      clientId = newUuid();
      await SecureTokenStore.writeExtra(_clientKey, clientId);
    }
    Position? fix = first;
    try {
      fix ??= await Geolocator.getCurrentPosition(
        locationSettings: const LocationSettings(accuracy: LocationAccuracy.high, timeLimit: Duration(seconds: 8)),
      );
    } catch (_) {
      // Open without a fix; the stream adds one as soon as it can.
    }
    for (var attempt = 0; attempt < 3; attempt++) {
      try {
        final j = await api.post('/v1/sos', body: {
          'clientId': clientId,
          'location': ?(fix == null ? null : _fix(fix)),
          'note': ?note,
        });
        incident = SosIncident(_m(j));
        await SecureTokenStore.deleteExtra(_clientKey);
        opening = false;
        notifyListeners();
        await _startTracking();
        return;
      } on ApiException catch (e) {
        error = e.isNetwork ? 'No connection. Retrying…' : e.message;
        notifyListeners();
        if (!e.isNetwork) break;
        await Future<void>.delayed(Duration(seconds: 2 << attempt));
      }
    }
    opening = false;
    error ??= 'SOS could not be sent. Call ${incident?.emergencyNumber ?? '112'} now.';
    notifyListeners();
  }

  Future<void> _startTracking() async {
    await _stopTracking();
    final every = Duration(seconds: incident?.pingEverySeconds ?? 10);
    final LocationSettings settings;
    if (!kIsWeb && defaultTargetPlatform == TargetPlatform.android) {
      settings = AndroidSettings(
        accuracy: LocationAccuracy.high,
        distanceFilter: 0,
        intervalDuration: every,
        foregroundNotificationConfig: const ForegroundNotificationConfig(
          notificationTitle: 'SOS is on',
          notificationText: 'Sharing your location with your emergency contacts until you say you are safe.',
          enableWakeLock: true,
          setOngoing: true,
        ),
      );
    } else if (!kIsWeb && defaultTargetPlatform == TargetPlatform.iOS) {
      settings = AppleSettings(
        accuracy: LocationAccuracy.high,
        distanceFilter: 0,
        allowBackgroundLocationUpdates: true,
        showBackgroundLocationIndicator: true,
        pauseLocationUpdatesAutomatically: false,
      );
    } else {
      settings = const LocationSettings(accuracy: LocationAccuracy.high, distanceFilter: 0);
    }
    try {
      _positions = Geolocator.getPositionStream(locationSettings: settings).listen(
        (p) => _pending.add(_fix(p)),
        onError: (_) {},
      );
    } catch (_) {
      // No location permission: the incident stays open without a trail.
    }
    _flush = Timer.periodic(every, (_) => _send());
    _refresh = Timer.periodic(const Duration(seconds: 15), (_) => refresh());
  }

  Future<void> _stopTracking() async {
    await _positions?.cancel();
    _positions = null;
    _flush?.cancel();
    _refresh?.cancel();
  }

  Future<void> _send() async {
    final inc = incident;
    final api = _api;
    if (inc == null || api == null || _pending.isEmpty) return;
    // Keep at most the latest 50 fixes if we have been offline for a while.
    if (_pending.length > 50) _pending.removeRange(0, _pending.length - 50);
    final batch = List<Map<String, dynamic>>.of(_pending);
    try {
      await api.post('/v1/sos/${inc.id}/location', body: {'pings': batch});
      _pending.removeRange(0, batch.length);
      lastSent = DateTime.now();
    } on ApiException catch (e) {
      if (e.status == 409 || e.status == 404) {
        // Closed elsewhere (support, another device).
        await refresh();
      }
    }
    queued = _pending.length;
    notifyListeners();
  }

  Future<void> refresh() async {
    final inc = incident;
    final api = _api;
    if (inc == null || api == null) return;
    try {
      incident = SosIncident(_m(await api.get('/v1/sos/${inc.id}')));
      if (!incident!.open) await _stopTracking();
      notifyListeners();
    } on ApiException {
      // Next tick.
    }
  }

  /// "I'm safe" or "False alarm". Contacts are told.
  Future<void> resolve(String outcome, {String? note}) async {
    final inc = incident;
    final api = _api;
    if (inc == null || api == null) return;
    await _send();
    incident = SosIncident(_m(await api.post('/v1/sos/${inc.id}/resolve', body: {'outcome': outcome, 'note': ?note})));
    await _stopTracking();
    _pending.clear();
    notifyListeners();
  }

  void clear() {
    if (active) return;
    incident = null;
    error = null;
    notifyListeners();
  }

  /// Opens the dialler, then records the call (linked to an open incident).
  static Future<void> callEmergency(ApiClient api, {String number = '112', Position? at}) async {
    await launchUrl(Uri(scheme: 'tel', path: number));
    try {
      await api.post('/v1/sos/emergency-calls', body: {
        'number': number,
        'at': DateTime.now().toUtc().toIso8601String(),
        'location': ?(at == null ? null : {'lat': at.latitude, 'lng': at.longitude, 'accuracyM': at.accuracy}),
      });
    } on ApiException {
      // Recording the call must never get in the way of making it.
    }
  }
}
