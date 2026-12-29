import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/api/api_client.dart';
import 'package:travelbuddy/api/kyc_api.dart';
import 'package:travelbuddy/api/models.dart';
import 'package:travelbuddy/api/profile_api.dart';
import 'package:travelbuddy/api/token_store.dart';

import 'fake_server.dart';

void main() {
  late FakeServer server;
  late FakeServer storage;
  late ApiClient api;
  final jpeg = Uint8List.fromList([0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3, 4]);

  setUp(() async {
    server = FakeServer();
    storage = FakeServer();
    ProfileApi.storageAdapterForTests = storage;
    api = ApiClient(baseUrl: 'http://api.test', tokens: MemoryTokenStore(), dio: Dio()..httpClientAdapter = server);
    await api.setSession(AuthResponse.fromJson(authJson('a1', 'r1')));
    var n = 0;
    server.on('POST /v1/uploads', (r) async {
      n++;
      final purpose = (r.data as Map)['purpose'];
      return (201, {
        'uploadId': 'up-$n-$purpose',
        'url': 'http://storage.test/bucket/obj$n',
        'method': 'PUT',
        'headers': {'Content-Type': 'image/jpeg', 'Content-Length': '8'},
      });
    });
    storage.on('PUT http://storage.test/bucket/obj1', (r) async => (200, null));
    storage.on('PUT http://storage.test/bucket/obj2', (r) async => (200, null));
    storage.on('PUT http://storage.test/bucket/obj3', (r) async => (200, null));
  });

  tearDown(() => ProfileApi.storageAdapterForTests = null);

  test('document verification uploads the photos then opens a case', () async {
    server.on('POST /v1/kyc/cases', (r) async {
      expect(r.data, {
        'idType': 'voter_id',
        'idNumber': 'ABC1234567',
        'frontUploadId': 'up-1-kyc_document',
        'backUploadId': 'up-2-kyc_document',
        'selfieUploadId': 'up-3-kyc_selfie',
      });
      return (201, {
        'id': 'k1',
        'kind': 'buddy_identity',
        'idType': 'voter_id',
        'status': 'manual_review',
        'nextStep': 'A reviewer will check your documents within a day.',
        'idLast4': '4567',
      });
    });
    final c = await KycApi(api).submitDocument(
      idType: 'voter_id',
      idNumber: 'ABC1234567',
      front: jpeg,
      back: jpeg,
      selfie: jpeg,
    );
    expect(c.pending, isTrue);
    expect(c.statusLabel, 'Being reviewed');
    expect(storage.requests.length, 3);
    expect(storage.requests.first.headers.containsKey('Authorization'), isFalse);
  });

  test('status reads both cases and the badges', () async {
    server.on('GET /v1/kyc/me', (r) async => (200, {
          'buddyIdentity': {'id': 'k1', 'kind': 'buddy_identity', 'idType': 'aadhaar', 'status': 'resubmission_required', 'nextStep': 'Take the selfie again.'},
          'travellerPassport': null,
          'badges': [
            {'badge': 'verified_explorer', 'grantedAt': '2026-12-10T10:00:00Z'},
          ],
        }));
    final s = await KycApi(api).status();
    expect(s.buddyIdentity!.needsNewSubmission, isTrue);
    expect(s.travellerPassport, isNull);
    expect(s.verifiedExplorer, isTrue);
    expect(s.verifiedBuddy, isFalse);
  });

  test('passport submission sends the country code and ISO expiry date', () async {
    server.on('POST /v1/kyc/passport', (r) async {
      expect(r.data, {
        'passportNumber': 'N1234567',
        'issuingCountry': 'in',
        'expiryDate': '2031-04-09',
        'pageUploadId': 'up-1-passport_page',
      });
      return (201, {'id': 'p1', 'kind': 'traveller_passport', 'idType': 'passport', 'status': 'approved', 'nextStep': ''});
    });
    final c = await KycApi(api).submitPassport(
      passportNumber: 'N1234567',
      issuingCountry: 'in',
      expiryDate: DateTime(2031, 4, 9),
      page: jpeg,
    );
    expect(c.approved, isTrue);
  });
}
