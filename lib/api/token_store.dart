import 'package:flutter_secure_storage/flutter_secure_storage.dart';

/// Keeps the refresh token between app launches. The access token lives
/// only in memory.
abstract class TokenStore {
  Future<String?> readRefreshToken();
  Future<void> writeRefreshToken(String token);
  Future<void> clear();
}

/// Keychain on iOS, Keystore-backed storage on Android.
class SecureTokenStore implements TokenStore {
  static const _key = 'tb.refreshToken';
  final FlutterSecureStorage _storage = const FlutterSecureStorage();

  @override
  Future<String?> readRefreshToken() => _storage.read(key: _key);

  @override
  Future<void> writeRefreshToken(String token) => _storage.write(key: _key, value: token);

  @override
  Future<void> clear() => _storage.delete(key: _key);

  // Other small values that must survive restarts (push device ID, an open
  // SOS incident). Errors are swallowed: these are conveniences.
  static const FlutterSecureStorage _extra = FlutterSecureStorage();

  static Future<String?> readExtra(String key) async {
    try {
      return await _extra.read(key: key);
    } catch (_) {
      return null;
    }
  }

  static Future<void> writeExtra(String key, String value) async {
    try {
      await _extra.write(key: key, value: value);
    } catch (_) {}
  }

  static Future<void> deleteExtra(String key) async {
    try {
      await _extra.delete(key: key);
    } catch (_) {}
  }
}

/// For tests.
class MemoryTokenStore implements TokenStore {
  String? token;

  @override
  Future<String?> readRefreshToken() async => token;

  @override
  Future<void> writeRefreshToken(String t) async => token = t;

  @override
  Future<void> clear() async => token = null;
}
