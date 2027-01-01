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
import '../web/web_config.dart';
import 'deep_links.dart';
import 'notifier.dart';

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
    if (kIsWeb) return _initWeb();
    if (kIsWeb || !(defaultTargetPlatform == TargetPlatform.android || defaultTargetPlatform == TargetPlatform.iOS)) return;
    try {
      await Firebase.initializeApp();
      _ready = true;
      await Notifier.init();
      Notifier.onOpen = _opened;
      // Pushes drawn by the system (iOS): the data is the same.
      FirebaseMessaging.onMessageOpenedApp.listen((m) {
        final d = pushData(m.data, m.notification);
        _opened(d, null, d['tb_link'] as String?);
      });
      final initial = await FirebaseMessaging.instance.getInitialMessage();
      if (initial != null) {
        // Let the first screen settle before navigating.
        final d = pushData(initial.data, initial.notification);
        Future.delayed(const Duration(seconds: 1), () => _opened(d, null, d['tb_link'] as String?));
      }
      // While the app is open, show it like any other notification.
      // Messages sent from the Firebase console carry a plain notification;
      // pushData turns them into the app's own format.
      FirebaseMessaging.onMessage.listen((m) => Notifier.show(pushData(m.data, m.notification)));
      await Notifier.handleLaunch();
    } catch (e) {
      if (kDebugMode) debugPrint('Push notifications are off: Firebase is not configured ($e)');
    }
  }

  /// The website: the browser shows pushes while the tab is closed or hidden
  /// (web/firebase-messaging-sw.js); while it is open, a bar at the bottom.
  Future<void> _initWeb() async {
    if (WebConfig.vapidKey.isEmpty || !await WebConfig.initFirebase()) return;
    _ready = true;
    FirebaseMessaging.onMessageOpenedApp.listen((m) {
      final d = pushData(m.data, m.notification);
      _opened(d, null, d['tb_link'] as String?);
    });
    FirebaseMessaging.onMessage.listen((m) {
      final d = pushData(m.data, m.notification);
      final context = appNavigatorKey.currentContext;
      final title = d['tb_title'] as String?;
      if (context == null || title == null) return;
      final body = d['tb_body'] as String?;
      ScaffoldMessenger.maybeOf(context)?.showSnackBar(SnackBar(
        content: Text(body == null || body.isEmpty ? title : '$title\n$body'),
        duration: const Duration(seconds: 6),
        action: d['tb_link'] == null
            ? null
            : SnackBarAction(label: 'Open', onPressed: () => _opened(d, null, d['tb_link'] as String?)),
      ));
    });
  }

  /// After sign-in: ask permission (Android 13+, iOS) and register this device.
  Future<void> register(ApiClient api) async {
    _api = api;
    await _init();
    if (!_ready) return;
    try {
      if (!kIsWeb) await Notifier.askPermission();
      final settings = await FirebaseMessaging.instance.requestPermission();
      if (settings.authorizationStatus == AuthorizationStatus.denied) return;
      final token = await FirebaseMessaging.instance.getToken(vapidKey: kIsWeb ? WebConfig.vapidKey : null);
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
        platform: kIsWeb ? 'web' : (defaultTargetPlatform == TargetPlatform.iOS ? 'ios' : 'android'),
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

  /// A notification or one of its buttons was tapped.
  void _opened(Map<String, dynamic> data, String? action, String? link) {
    final id = data['tb_id'] as String?;
    final api = _api;
    if (id != null && api != null && api.hasAccessToken) {
      MessagingApi(api).notificationOpened(id, action: action).catchError((_) {});
    }
    DeepLinks.open(link, data: data);
  }
}

/// Pushes that arrive while the app is in the background or closed. Ours
/// carry data only, so the app draws them (pictures and buttons).
@pragma('vm:entry-point')
Future<void> firebaseBackgroundMessage(RemoteMessage m) async {
  await Firebase.initializeApp();
  if (m.notification == null) await Notifier.show(m.data);
}

/// The app's notification data (tb_title, tb_body, ...) for any push.
/// Ours already carry it. A message sent from the Firebase console has a
/// plain notification instead: its title, text and picture are used, with
/// an optional custom-data key "link" (or "tb_link") for where a tap goes,
/// and it shows under "Offers and ideas" unless "channel" says otherwise.
Map<String, dynamic> pushData(Map<String, dynamic> data, RemoteNotification? n) {
  if (data['tb_title'] != null || n == null || (n.title ?? '').isEmpty) return data;
  final image = n.android?.imageUrl ?? n.apple?.imageUrl;
  return {
    ...data,
    'tb_title': n.title,
    if ((n.body ?? '').isNotEmpty) 'tb_body': n.body,
    if (image != null && image.isNotEmpty) 'tb_image': image,
    'tb_channel': data['channel'] ?? 'offers',
    if (data['link'] != null && data['tb_link'] == null) 'tb_link': data['link'],
    'tb_id': data['tb_id'] ?? 'fcm-${n.title}-${n.body}'.hashCode.toString(),
  };
}
