import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/api/api_client.dart';
import 'package:travelbuddy/api/api_error.dart';
import 'package:travelbuddy/api/models.dart';
import 'package:travelbuddy/api/token_store.dart';
import 'package:travelbuddy/session/session.dart';

import 'fake_server.dart';

void main() {
  late FakeServer server;
  late MemoryTokenStore store;
  late ApiClient api;

  setUp(() {
    server = FakeServer();
    store = MemoryTokenStore();
    final dio = Dio()..httpClientAdapter = server;
    api = ApiClient(baseUrl: 'http://api.test', tokens: store, dio: dio);
  });

  test('sends the bearer token and the language', () async {
    await api.setSession(AuthResponse.fromJson(authJson('a1', 'r1')));
    api.locale = 'te';
    server.on('GET /v1/me', (r) async => (200, userJson()));
    await api.get('/v1/me');
    final h = server.requests.single.headers;
    expect(h['Authorization'], 'Bearer a1');
    expect(h['Accept-Language'], 'te');
    expect(store.token, 'r1');
  });

  test('two requests failing with 401 share one refresh, then both retry', () async {
    await api.setSession(AuthResponse.fromJson(authJson('old', 'r1')));
    server.on('GET /v1/me', (r) async => r.headers['Authorization'] == 'Bearer new' ? (200, userJson()) : (401, {'type': 'x/unauthorized', 'title': 'Unauthorized', 'status': 401}));
    server.on('POST /v1/auth/refresh', (r) async {
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect((r.data as Map)['refreshToken'], 'r1');
      return (200, authJson('new', 'r2'));
    });
    final results = await Future.wait([api.get('/v1/me'), api.get('/v1/me')]);
    expect(results, hasLength(2));
    expect(server.count('POST /v1/auth/refresh'), 1);
    expect(store.token, 'r2');
    expect(api.accessToken, 'new');
  });

  test('a rejected refresh token signs the user out', () async {
    await api.setSession(AuthResponse.fromJson(authJson('old', 'r1')));
    var signedOut = false;
    api.onSignedOut = () => signedOut = true;
    server.on('GET /v1/me', (r) async => (401, {'type': 'x/unauthorized', 'title': 'Unauthorized', 'status': 401}));
    server.on('POST /v1/auth/refresh', (r) async => (401, {'type': 'x/invalid-refresh-token', 'title': 'Unauthorized', 'status': 401, 'detail': 'sign in again'}));
    await expectLater(api.get('/v1/me'), throwsA(isA<ApiException>().having((e) => e.status, 'status', 401)));
    expect(signedOut, isTrue);
    expect(store.token, isNull);
    expect(api.hasAccessToken, isFalse);
  });

  test('problem responses become friendly errors with field messages', () async {
    server.on('POST /v1/auth/register', (r) async => (422, {
          'type': 'https://api.travelbuddy.app/problems/validation-failed',
          'title': 'Unprocessable',
          'status': 422,
          'detail': 'check the highlighted fields',
          'requestId': 'req-1',
          'errors': [
            {'field': 'email', 'message': 'not a valid email address'},
          ],
        }));
    try {
      await api.post('/v1/auth/register', auth: false, body: {});
      fail('expected an error');
    } on ApiException catch (e) {
      expect(e.code, 'validation-failed');
      expect(e.fieldErrors['email'], 'not a valid email address');
      expect(e.message, 'Check the highlighted fields.');
      expect(e.requestId, 'req-1');
    }

    server.on('POST /v1/auth/login', (r) async => (401, {'type': 'https://api.travelbuddy.app/problems/invalid-credentials', 'title': 'Unauthorized', 'status': 401}));
    await expectLater(
      api.post('/v1/auth/login', auth: false, body: {}),
      throwsA(isA<ApiException>().having((e) => e.message, 'message', contains("don't match"))),
    );
  });

  test('no connection is a network error, and the session is kept', () async {
    await api.setSession(AuthResponse.fromJson(authJson('a1', 'r1')));
    server.offline = true;
    await expectLater(api.get('/v1/me'), throwsA(isA<ApiException>().having((e) => e.isNetwork, 'isNetwork', true)));
    expect(store.token, 'r1');
  });

  group('Session', () {
    test('start resumes a saved session', () async {
      store.token = 'r1';
      server.on('POST /v1/auth/refresh', (r) async => (200, authJson('a2', 'r2')));
      server.on('GET /v1/me', (r) async => (200, userJson(roles: ['traveller', 'buddy'])));
      final s = Session(api);
      await s.start();
      expect(s.status, SessionStatus.signedIn);
      expect(s.user!.isBuddy, isTrue);
    });

    test('start without a saved session is signed out', () async {
      final s = Session(api);
      await s.start();
      expect(s.status, SessionStatus.signedOut);
      expect(server.requests, isEmpty);
    });

    test('start while offline keeps the saved session for a retry', () async {
      store.token = 'r1';
      server.offline = true;
      final s = Session(api);
      await s.start();
      expect(s.status, SessionStatus.offline);
      expect(store.token, 'r1');
    });

    test('sign out tells the server and forgets the tokens', () async {
      server.on('POST /v1/auth/logout', (r) async => (204, null));
      final s = Session(api);
      await s.signIn(AuthResponse.fromJson(authJson('a1', 'r1')));
      await s.signOut();
      expect((server.requests.single.data as Map)['refreshToken'], 'r1');
      expect(s.status, SessionStatus.signedOut);
      expect(store.token, isNull);
    });
  });
}
