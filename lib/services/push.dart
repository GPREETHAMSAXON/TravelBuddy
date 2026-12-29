import 'dart:async';

import 'package:firebase_core/firebase_core.dart';
import 'package:firebase_messaging/firebase_messaging.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../api/api_client.dart';
import '../api/api_error.dart';
import '../api/messaging_api.dart';
import '../api/token_store.dart';
import '../app_nav.dart';
import '../screens/bookings/booking_screen.dart';
import '../screens/bookings/chat_screen.dart';

/// Push notifications through Firebase Cloud Messaging.
///
/// Needs the Firebase project files, which are not in the repository:
/// android/app/google-services.json and ios/Runner/GoogleService-Info.plist
/// (run `flutterfire configure`). Without them the app runs normally and
/// simply gets no pushes; the bell and live updates still work.
class PushService {
  PushService._();
  static final PushService instance = PushService._();

  bool _ready = false;
  String? _deviceId;
  ApiClient? _api;
  StreamSubscription<String>? _tokenSub;
  static const _deviceKey = 'tb.pushDeviceId';

  bool get available => _ready;

  Future<void> _init() async {
    if (_ready) return;
    if (kIsWeb || !(defaultTargetPlatform == TargetPlatform.android || defaultTargetPlatform == TargetPlatform.iOS)) return;
    try {
      await Firebase.initializeApp();
      _ready = true;
      FirebaseMessaging.onMessageOpenedApp.listen(_open);
      final initial = await FirebaseMessaging.instance.getInitialMessage();
      if (initial != null) {
        // Let the first screen settle before navigating.
        Future.delayed(const Duration(seconds: 1), () => _open(initial));
      }
      FirebaseMessaging.onMessage.listen((m) {
        final ctx = appNavigatorKey.currentContext;
        final n = m.notification;
        if (ctx == null || n == null) return;
        ScaffoldMessenger.maybeOf(ctx)?.showSnackBar(SnackBar(
          content: Text([n.title, n.body].whereType<String>().join(': ')),
          action: SnackBarAction(label: 'Open', onPressed: () => _open(m)),
        ));
      });
    } catch (e) {
      if (kDebugMode) debugPrint('Push notifications are off: Firebase is not configured ($e)');
    }
  }

  /// After sign-in: ask permission (Android 13+, iOS) and register this device.
  Future<void> register(ApiClient api) async {
    _api = api;
    await _init();
    if (!_ready) return;
    try {
      final settings = await FirebaseMessaging.instance.requestPermission();
      if (settings.authorizationStatus == AuthorizationStatus.denied) return;
      final token = await FirebaseMessaging.instance.getToken();
      if (token != null) await _send(token);
      _tokenSub ??= FirebaseMessaging.instance.onTokenRefresh.listen(_send);
    } catch (e) {
      if (kDebugMode) debugPrint('Push registration failed: $e');
    }
  }

  Future<void> _send(String token) async {
    final api = _api;
    if (api == null || !api.hasAccessToken) return;
    try {
      _deviceId = await MessagingApi(api).registerDevice(
        platform: defaultTargetPlatform == TargetPlatform.iOS ? 'ios' : 'android',
        fcmToken: token,
      );
      await SecureTokenStore.writeExtra(_deviceKey, _deviceId!);
    } on ApiException catch (e) {
      if (kDebugMode) debugPrint('Push registration failed: ${e.message}');
    }
  }

  /// Before sign-out, while the session is still valid.
  Future<void> unregister() async {
    final api = _api;
    final id = _deviceId ?? await SecureTokenStore.readExtra(_deviceKey);
    if (api == null || id == null) return;
    try {
      await MessagingApi(api).unregisterDevice(id);
    } on ApiException {
      // The server drops stale tokens on its own.
    }
    _deviceId = null;
    await SecureTokenStore.deleteExtra(_deviceKey);
    try {
      if (_ready) await FirebaseMessaging.instance.deleteToken();
    } catch (_) {}
  }

  void _open(RemoteMessage m) {
    final nav = appNavigatorKey.currentState;
    if (nav == null) return;
    final conversationId = m.data['conversationId'] as String?;
    final bookingId = m.data['bookingId'] as String?;
    if (conversationId != null) {
      nav.push(MaterialPageRoute(builder: (_) => ChatScreen(conversationId: conversationId)));
    } else if (bookingId != null) {
      nav.push(MaterialPageRoute(builder: (_) => BookingScreen(bookingId: bookingId)));
    }
  }
}
