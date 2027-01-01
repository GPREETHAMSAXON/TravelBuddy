import 'package:firebase_core/firebase_core.dart';
import 'package:flutter/foundation.dart';

/// Settings that only the website (Flutter web build) uses. The Android and
/// iOS apps never read them.
///
/// The Firebase web app's config is public by design: every website that
/// uses Firebase ships it in its pages. It is not a secret. Fill it in from
/// Firebase console > Project settings > Your apps > Web app, or pass the
/// values with --dart-define at build time (.github/workflows/web.yml).
class WebConfig {
  WebConfig._();

  static const _apiKey = String.fromEnvironment('FIREBASE_WEB_API_KEY');
  static const _appId = String.fromEnvironment('FIREBASE_WEB_APP_ID');
  static const _senderId = String.fromEnvironment('FIREBASE_MESSAGING_SENDER_ID', defaultValue: '157123273414');
  static const _projectId = String.fromEnvironment('FIREBASE_PROJECT_ID', defaultValue: 'travelbuddy-80059');

  /// Firebase Cloud Messaging > Web Push certificates > Key pair (public).
  static const vapidKey = String.fromEnvironment('FIREBASE_WEB_VAPID_KEY');

  /// Null until the web app is registered in Firebase: then phone codes and
  /// web push are off and the site still works with email sign-in.
  static FirebaseOptions? get firebase => _apiKey.isEmpty || _appId.isEmpty
      ? null
      : const FirebaseOptions(
          apiKey: _apiKey,
          appId: _appId,
          messagingSenderId: _senderId,
          projectId: _projectId,
          authDomain: '$_projectId.firebaseapp.com',
          storageBucket: '$_projectId.firebasestorage.app',
        );

  /// Where the website sends people for what only the app does.
  static const apkUrl = String.fromEnvironment(
    'APK_URL',
    defaultValue: 'https://github.com/GPREETHAMSAXON/TravelBuddy/releases/latest/download/TravelBuddy.apk',
  );

  static bool? _firebaseReady;

  /// Starts Firebase on the website. False when it isn't configured.
  static Future<bool> initFirebase() async {
    if (!kIsWeb) return false;
    if (_firebaseReady != null) return _firebaseReady!;
    final options = firebase;
    if (options == null) return _firebaseReady = false;
    try {
      if (Firebase.apps.isEmpty) await Firebase.initializeApp(options: options);
      return _firebaseReady = true;
    } catch (e) {
      if (kDebugMode) debugPrint('Firebase on the web is off: $e');
      return _firebaseReady = false;
    }
  }
}
