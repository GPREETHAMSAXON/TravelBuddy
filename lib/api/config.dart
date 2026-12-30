import 'package:flutter/foundation.dart';

/// Build-time settings. Set them with --dart-define, for example:
///
///   flutter run --dart-define=API_BASE_URL=http://192.168.1.20:8080
///   flutter build apk --dart-define=API_BASE_URL=https://api.travelbuddy.app
///
/// Without API_BASE_URL a debug build talks to the local backend
/// (`make up` in backend/): 10.0.2.2 is the PC as seen from the Android
/// emulator; the iOS simulator, web and desktop use localhost.
class AppConfig {
  static const String _apiBaseUrl = String.fromEnvironment('API_BASE_URL');

  static String get apiBaseUrl {
    if (_apiBaseUrl.isNotEmpty) return _apiBaseUrl;
    if (!kIsWeb && defaultTargetPlatform == TargetPlatform.android) {
      return 'http://10.0.2.2:8080';
    }
    return 'http://localhost:8080';
  }

  /// Versions of the Terms and the Privacy policy the sign-up screen shows.
  /// They must match TERMS_VERSION and PRIVACY_VERSION on the server, which
  /// refuses sign-ups that accepted an older version.
  static const String termsVersion =
      String.fromEnvironment('TERMS_VERSION', defaultValue: '2026-12-01');
  static const String privacyVersion =
      String.fromEnvironment('PRIVACY_VERSION', defaultValue: '2026-12-01');

  /// Log requests (method, path, status; never bodies or headers) in debug builds.
  static const bool logHttp = kDebugMode;

  /// Legal pages and support, linked from the Account screen (both stores
  /// require them inside the app).
  static const String termsUrl =
      String.fromEnvironment('TERMS_URL', defaultValue: 'https://travelbuddy.app/terms');
  static const String privacyUrl =
      String.fromEnvironment('PRIVACY_URL', defaultValue: 'https://travelbuddy.app/privacy');
  static const String grievanceEmail =
      String.fromEnvironment('GRIEVANCE_EMAIL', defaultValue: 'travelbuddy0421@gmail.com');
  static const String supportEmail =
      String.fromEnvironment('SUPPORT_EMAIL', defaultValue: 'travelbuddy0421@gmail.com');

  /// A release build must talk to the real server over HTTPS. Returns a
  /// message when it is misconfigured, else null.
  static String? releaseProblem() {
    if (!kReleaseMode) return null;
    if (_apiBaseUrl.isEmpty) return 'Built without API_BASE_URL. Rebuild with --dart-define=API_BASE_URL=https://api.<domain>.';
    if (!_apiBaseUrl.startsWith('https://')) return 'API_BASE_URL must use https:// in release builds.';
    return null;
  }
}
