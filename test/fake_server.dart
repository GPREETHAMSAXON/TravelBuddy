import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';

/// A scripted backend for tests: each handler gets the request and returns
/// (status, json body).
typedef Handler = Future<(int, Object?)> Function(RequestOptions r);

class FakeServer implements HttpClientAdapter {
  final List<RequestOptions> requests = [];
  final Map<String, Handler> routes = {};
  bool offline = false;

  /// Register a handler for "METHOD /path".
  void on(String route, Handler h) => routes[route] = h;

  int count(String route) => requests.where((r) => '${r.method} ${r.path}' == route).length;

  @override
  Future<ResponseBody> fetch(RequestOptions options, Stream<Uint8List>? requestStream, Future<void>? cancelFuture) async {
    requests.add(options);
    if (offline) {
      throw DioException.connectionError(requestOptions: options, reason: 'offline');
    }
    final h = routes['${options.method} ${options.path}'];
    final (status, body) = h == null ? (404, {'type': 'https://api.travelbuddy.app/problems/not-found', 'title': 'Not Found', 'status': 404}) : await h(options);
    return ResponseBody.fromString(
      body == null ? '' : jsonEncode(body),
      status,
      headers: {
        Headers.contentTypeHeader: [status >= 400 ? 'application/problem+json' : Headers.jsonContentType],
      },
    );
  }

  @override
  void close({bool force = false}) {}
}

Map<String, dynamic> userJson({List<String> roles = const ['traveller']}) => {
      'id': '0190f000-0000-7000-8000-000000000001',
      'displayName': 'Saxon',
      'email': 'saxon@example.com',
      'emailVerified': true,
      'phone': null,
      'phoneVerified': false,
      'hasPassword': true,
      'roles': roles,
      'createdAt': '2026-12-10T10:00:00Z',
    };

Map<String, dynamic> authJson(String access, String refresh) => {
      'accessToken': access,
      'accessTokenExpiresAt': '2026-12-10T10:15:00Z',
      'refreshToken': refresh,
      'refreshTokenExpiresAt': '2027-01-10T10:00:00Z',
      'tokenType': 'Bearer',
      'user': userJson(),
      'newUser': false,
    };
