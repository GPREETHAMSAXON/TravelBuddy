import 'dart:typed_data';

import 'package:dio/dio.dart';

import 'api_client.dart';
import 'api_error.dart';

/// Traveller and buddy profiles, photos and emergency contacts.
class ProfileApi {
  ProfileApi(this._api);
  final ApiClient _api;

  /// Tests swap the storage connection for a fake one.
  static HttpClientAdapter? storageAdapterForTests;

  Map<String, dynamic> _map(dynamic d) => (d as Map).cast<String, dynamic>();

  static String isoDate(DateTime d) =>
      '${d.year.toString().padLeft(4, '0')}-${d.month.toString().padLeft(2, '0')}-${d.day.toString().padLeft(2, '0')}';

  // ---- traveller

  Future<Map<String, dynamic>> traveller() async => _map(await _api.get('/v1/travellers/me'));

  Future<Map<String, dynamic>> putTravellerBasics({
    required String nationality,
    required DateTime dateOfBirth,
    String? gender,
  }) async =>
      _map(await _api.put('/v1/travellers/me', body: {
        'nationality': nationality,
        'dateOfBirth': isoDate(dateOfBirth),
        'gender': gender,
      }));

  Future<Map<String, dynamic>> putTravellerPreferences({
    required List<String> languages,
    required int ageMin,
    required int ageMax,
    String? gender,
    String? background,
    required List<String> interests,
  }) async =>
      _map(await _api.put('/v1/travellers/me/preferences', body: {
        'languages': languages,
        'ageMin': ageMin,
        'ageMax': ageMax,
        'gender': gender,
        'background': background,
        'interests': interests,
      }));

  Future<Map<String, dynamic>> putTripIntent({String? purpose, String? stayDuration}) async =>
      _map(await _api.put('/v1/travellers/me/trip-intent', body: {'purpose': purpose, 'stayDuration': stayDuration}));

  // ---- buddy

  Future<Map<String, dynamic>> buddy() async => _map(await _api.get('/v1/buddies/me'));

  Future<Map<String, dynamic>> putBuddyBasics({
    required String citySlug,
    required DateTime dateOfBirth,
    required String experience,
    String about = '',
    String? gender,
  }) async =>
      _map(await _api.put('/v1/buddies/me', body: {
        'citySlug': citySlug,
        'dateOfBirth': isoDate(dateOfBirth),
        'experience': experience,
        'about': about,
        'gender': gender,
      }));

  Future<void> putBuddyLanguages(List<String> codes) => _api.put('/v1/buddies/me/languages', body: {'languages': codes});

  Future<void> putBuddyInterests(List<String> codes) => _api.put('/v1/buddies/me/interests', body: {'interests': codes});

  Future<void> putBuddyAreas(List<String> areas) => _api.put('/v1/buddies/me/areas', body: {'areas': areas});

  /// Hourly rate in rupees (₹50 to ₹5,000).
  Future<void> putBuddyRate(int rupees) =>
      _api.put('/v1/buddies/me/rate', body: {'amountMinor': rupees * 100, 'currency': 'INR'});

  /// slots: [{day: mon, start: 09:00, end: 17:00}, …]
  Future<void> putWeeklyAvailability(List<Map<String, String>> slots) =>
      _api.put('/v1/buddies/me/availability/weekly', body: {'slots': slots});

  Future<Map<String, dynamic>> availability() async => _map(await _api.get('/v1/buddies/me/availability'));

  // ---- photo

  /// Uploads a profile photo and makes it the user's avatar. Returns the
  /// avatar URLs ({large, small}).
  Future<Map<String, dynamic>> setAvatar(Uint8List bytes) async {
    final uploadId = await upload('avatar', bytes);
    final r = _map(await _api.put('/v1/me/avatar', body: {'uploadId': uploadId}));
    return _map(r['avatar']);
  }

  Future<void> removeAvatar() => _api.delete('/v1/me/avatar');

  /// Uploads a file straight to storage with a one-time link from the API
  /// and returns its upload ID. [purpose]: avatar, kyc_document, kyc_selfie,
  /// passport_page.
  Future<String> upload(String purpose, Uint8List bytes) async {
    final type = imageType(bytes);
    if (type == null) {
      throw ApiException(status: 0, code: 'local', message: 'Please choose a JPEG, PNG or WebP photo.');
    }
    if (bytes.length > 10 * 1024 * 1024) {
      throw ApiException(status: 0, code: 'local', message: 'That photo is larger than 10 MB. Please choose a smaller one.');
    }
    final ticket = _map(await _api.post('/v1/uploads', body: {
      'purpose': purpose,
      'contentType': type,
      'sizeBytes': bytes.length,
    }));
    // The storage link is pre-signed: no Authorization header, and the
    // headers the API asked for. Content-Length is left to the HTTP client
    // (browsers refuse to let apps set it); it equals sizeBytes anyway.
    final headers = <String, dynamic>{
      for (final e in (ticket['headers'] as Map? ?? const {}).entries)
        if (e.key.toString().toLowerCase() != 'content-length') e.key.toString(): e.value.toString(),
    };
    final storage = Dio(BaseOptions(validateStatus: (_) => true));
    if (storageAdapterForTests != null) storage.httpClientAdapter = storageAdapterForTests!;
    try {
      final r = await storage.put<dynamic>(
        ticket['url'] as String,
        data: bytes,
        options: Options(headers: headers, contentType: type),
      );
      if ((r.statusCode ?? 0) >= 300) {
        throw ApiException(status: r.statusCode ?? 0, code: 'upload-failed', message: 'The photo could not be uploaded. Please try again.');
      }
    } on DioException catch (e) {
      throw ApiException.network(e);
    }
    return ticket['uploadId'] as String;
  }

  /// The image type from the file's first bytes.
  static String? imageType(Uint8List b) {
    if (b.length > 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF) return 'image/jpeg';
    if (b.length > 8 && b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4E && b[3] == 0x47) return 'image/png';
    if (b.length > 12 && b[0] == 0x52 && b[1] == 0x49 && b[2] == 0x46 && b[3] == 0x46 && b[8] == 0x57 && b[9] == 0x45 && b[10] == 0x42 && b[11] == 0x50) {
      return 'image/webp';
    }
    return null;
  }

  // ---- emergency contacts

  Future<List<Map<String, dynamic>>> emergencyContacts() async =>
      ((_map(await _api.get('/v1/me/emergency-contacts'))['items'] as List?) ?? const []).map(_map).toList();

  Future<List<Map<String, dynamic>>> putEmergencyContacts(List<Map<String, String>> items) async =>
      ((_map(await _api.put('/v1/me/emergency-contacts', body: {'items': items}))['items'] as List?) ?? const [])
          .map(_map)
          .toList();
}
