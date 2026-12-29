import 'dart:async';

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import 'api_error.dart';
import 'models.dart';
import 'token_store.dart';

/// The one HTTP client the app uses.
///
/// - Adds `Authorization` and `Accept-Language` to every request.
/// - On a 401 it refreshes the session once and retries the request. When
///   several requests fail at the same time they share one refresh
///   ("single-flight"): sending the same refresh token twice makes the
///   server treat it as stolen and sign the user out everywhere.
/// - Every 4xx/5xx becomes an [ApiException]; so does a network failure.
class ApiClient {
  ApiClient({
    required String baseUrl,
    required this.tokens,
    Dio? dio,
    this.logHttp = false,
  }) : _dio = dio ?? Dio() {
    _dio.options
      ..baseUrl = baseUrl
      ..connectTimeout = const Duration(seconds: 10)
      ..receiveTimeout = const Duration(seconds: 30)
      ..sendTimeout = const Duration(seconds: 30)
      ..responseType = ResponseType.json
      ..validateStatus = (_) => true;
  }

  final Dio _dio;
  final TokenStore tokens;
  final bool logHttp;

  String? _accessToken;
  Future<bool>? _refreshing;

  /// The language sent as Accept-Language (en, hi or te).
  String locale = 'en';

  /// Called when the server rejects the refresh token: the user is signed out.
  VoidCallback? onSignedOut;

  /// Called after a refresh with the new tokens' user.
  void Function(User user)? onUserChanged;

  bool get hasAccessToken => _accessToken != null;
  String? get accessToken => _accessToken;
  String get baseUrl => _dio.options.baseUrl;

  Future<void> setSession(AuthResponse auth) async {
    _accessToken = auth.accessToken;
    await tokens.writeRefreshToken(auth.refreshToken);
  }

  Future<void> clearSession() async {
    _accessToken = null;
    await tokens.clear();
  }

  // ---------------------------------------------------------------- verbs

  Future<dynamic> get(String path, {Map<String, dynamic>? query, bool auth = true}) =>
      send('GET', path, query: query, auth: auth);

  Future<dynamic> post(String path, {Object? body, Map<String, String>? headers, bool auth = true}) =>
      send('POST', path, body: body, headers: headers, auth: auth);

  Future<dynamic> put(String path, {Object? body, bool auth = true}) => send('PUT', path, body: body, auth: auth);

  Future<dynamic> patch(String path, {Object? body}) => send('PATCH', path, body: body);

  Future<dynamic> delete(String path, {Object? body}) => send('DELETE', path, body: body);

  /// Sends a request and returns the decoded JSON body (null for 204).
  Future<dynamic> send(
    String method,
    String path, {
    Object? body,
    Map<String, dynamic>? query,
    Map<String, String>? headers,
    bool auth = true,
  }) async {
    final usedToken = auth ? _accessToken : null;
    var r = await _raw(method, path, body: body, query: query, headers: headers, token: usedToken);
    if (r.statusCode == 401 && auth) {
      // Another request may have refreshed while this one was in flight.
      final fresh = _accessToken != null && _accessToken != usedToken ? true : await refresh();
      if (fresh) {
        r = await _raw(method, path, body: body, query: query, headers: headers, token: _accessToken);
      }
    }
    final status = r.statusCode ?? 0;
    if (status >= 400) throw ApiException.fromResponse(r);
    final data = r.data;
    return (data is String && data.isEmpty) ? null : data;
  }

  Future<Response<dynamic>> _raw(
    String method,
    String path, {
    Object? body,
    Map<String, dynamic>? query,
    Map<String, String>? headers,
    String? token,
  }) async {
    final h = <String, dynamic>{'Accept-Language': locale, ...?headers};
    if (token != null) h['Authorization'] = 'Bearer $token';
    final started = DateTime.now();
    try {
      final r = await _dio.request<dynamic>(
        path,
        data: body,
        queryParameters: query,
        options: Options(method: method, headers: h),
      );
      if (logHttp) {
        debugPrint('HTTP $method $path -> ${r.statusCode} (${DateTime.now().difference(started).inMilliseconds} ms)');
      }
      return r;
    } on DioException catch (e) {
      if (logHttp) debugPrint('HTTP $method $path failed: ${e.type}');
      throw ApiException.network(e);
    }
  }

  // ---------------------------------------------------------------- refresh

  /// Gets a new access token with the stored refresh token. Returns false
  /// when there is no session (or the server ended it). Concurrent callers
  /// share one request.
  Future<bool> refresh() => _refreshing ??= _doRefresh().whenComplete(() => _refreshing = null);

  Future<bool> _doRefresh() async {
    for (var attempt = 0; attempt < 2; attempt++) {
      final rt = await tokens.readRefreshToken();
      if (rt == null) return false;
      final r = await _raw('POST', '/v1/auth/refresh', body: {'refreshToken': rt});
      final status = r.statusCode ?? 0;
      if (status == 200) {
        final a = AuthResponse.fromJson((r.data as Map).cast<String, dynamic>());
        await setSession(a);
        onUserChanged?.call(a.user);
        return true;
      }
      if (status == 409 && attempt == 0) {
        // The token was rotated a moment ago (e.g. by another copy of the
        // app); wait for the newest one to be saved and try once more.
        await Future<void>.delayed(const Duration(milliseconds: 800));
        continue;
      }
      if (status == 400 || status == 401 || status == 403 || status == 409) {
        await clearSession();
        onSignedOut?.call();
        return false;
      }
      // Server trouble: keep the session and let the caller show the error.
      throw ApiException.fromResponse(r);
    }
    return false;
  }
}
