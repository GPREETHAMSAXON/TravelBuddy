import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/api/api_client.dart';
import 'package:travelbuddy/api/models.dart';
import 'package:travelbuddy/api/profile_api.dart';
import 'package:travelbuddy/api/reference.dart';
import 'package:travelbuddy/api/token_store.dart';

import 'fake_server.dart';

void main() {
  late FakeServer server;
  late ApiClient api;

  setUp(() async {
    server = FakeServer();
    api = ApiClient(baseUrl: 'http://api.test', tokens: MemoryTokenStore(), dio: Dio()..httpClientAdapter = server);
    await api.setSession(AuthResponse.fromJson(authJson('a1', 'r1')));
  });

  test('reference lists translate screen labels to API codes', () async {
    server.on('GET /v1/reference/onboarding', (r) async {
      expect(r.queryParameters['lang'], 'en');
      return (200, {
        'experience': [
          {'code': 'one_to_three_years', 'label': '1 – 3 Years', 'audiences': ['buddy']},
        ],
        'stayDurations': [
          {'code': 'two_three_days', 'label': '2–3 days', 'audiences': ['traveller']},
        ],
        'languages': [
          {'code': 'te', 'label': 'Telugu', 'audiences': ['traveller', 'buddy']},
          {'code': 'hi', 'label': 'Hindi', 'audiences': ['traveller', 'buddy']},
        ],
        'cities': [
          {'id': 'c1', 'slug': 'visakhapatnam', 'name': 'Visakhapatnam', 'state': 'AP', 'timezone': 'Asia/Kolkata', 'isActive': true},
        ],
      });
    });
    final ref = await Reference.load(api);
    expect(ref.code('experience', '1 - 3 years'), 'one_to_three_years'); // loose dash and case
    expect(ref.code('stayDurations', '2–3 days'), 'two_three_days');
    expect(ref.codes('languages', ['Telugu', 'Klingon', 'Hindi']), ['te', 'hi']);
    expect(ref.code('cities', 'Visakhapatnam'), 'visakhapatnam');
    expect(ref.label('languages', 'te'), 'Telugu');
  });

  test('photo type is read from the file itself', () async {
    final jpeg = Uint8List.fromList([0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3, 4]);
    expect(ProfileApi.imageType(jpeg), 'image/jpeg');
    expect(ProfileApi.imageType(Uint8List.fromList([0x89, 0x50, 0x4E, 0x47, 0, 0, 0, 0, 0])), 'image/png');
    expect(ProfileApi.imageType(Uint8List.fromList([1, 2, 3, 4])), isNull);
  });

  test('profile saves send codes and ISO dates', () async {
    server.on('PUT /v1/travellers/me', (r) async {
      expect(r.data, {'nationality': 'in', 'dateOfBirth': '1999-03-07', 'gender': 'female'});
      return (200, {'nationality': 'in'});
    });
    server.on('PUT /v1/buddies/me/rate', (r) async {
      expect(r.data, {'amountMinor': 25000, 'currency': 'INR'});
      return (200, {});
    });
    final p = ProfileApi(api);
    await p.putTravellerBasics(nationality: 'in', dateOfBirth: DateTime(1999, 3, 7), gender: 'female');
    await p.putBuddyRate(250);
    expect(server.requests.map((r) => r.headers['Authorization']).toSet(), {'Bearer a1'});
  });
}
