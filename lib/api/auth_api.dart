import '../config/consents.dart';
import 'api_client.dart';
import 'models.dart';

/// Sign-up, sign-in and the account (identity module of the API).
class AuthApi {
  AuthApi(this._api);
  final ApiClient _api;

  Map<String, dynamic> _map(dynamic d) => (d as Map).cast<String, dynamic>();

  Future<AuthResponse> register({
    required String displayName,
    required String email,
    required String password,
    required String role,
    String? phone,
  }) async =>
      AuthResponse.fromJson(_map(await _api.post('/v1/auth/register', auth: false, body: {
        'displayName': displayName,
        'email': email,
        'password': password,
        'role': role,
        if (phone != null && phone.isNotEmpty) 'phone': phone,
        'consents': Consents.current,
      })));

  Future<AuthResponse> login(String email, String password) async => AuthResponse.fromJson(
      _map(await _api.post('/v1/auth/login', auth: false, body: {'email': email, 'password': password})));

  /// purpose: verify_email | verify_phone | login_phone.
  Future<CodeChallenge> sendCode(String purpose, {String? destination}) async =>
      CodeChallenge.fromJson(_map(await _api.post('/v1/auth/otp/send',
          auth: purpose != 'login_phone',
          body: {'purpose': purpose, 'destination': ?destination})));

  /// Returns the user (verify_email, verify_phone) or a new session (login_phone).
  Future<({User? user, AuthResponse? auth})> verifyCode(String challengeId, String code, {required bool signIn}) async {
    final j = _map(await _api.post('/v1/auth/otp/verify',
        auth: !signIn, body: {'challengeId': challengeId, 'code': code}));
    return (
      user: j['user'] is Map ? User.fromJson(_map(j['user'])) : null,
      auth: j['auth'] is Map ? AuthResponse.fromJson(_map(j['auth'])) : null,
    );
  }

  /// Phone verification through Firebase: [idToken] is what Firebase
  /// Authentication returned after the SMS code. purpose: verify_phone
  /// (signed in) or login_phone. Same reply as [verifyCode].
  Future<({User? user, AuthResponse? auth})> firebasePhone(String purpose, String idToken) async {
    final j = _map(await _api.post('/v1/auth/phone/firebase',
        auth: purpose != 'login_phone', body: {'purpose': purpose, 'idToken': idToken}));
    return (
      user: j['user'] is Map ? User.fromJson(_map(j['user'])) : null,
      auth: j['auth'] is Map ? AuthResponse.fromJson(_map(j['auth'])) : null,
    );
  }

  Future<CodeChallenge> forgotPassword(String identifier) async => CodeChallenge.fromJson(
      _map(await _api.post('/v1/auth/password/forgot', auth: false, body: {'identifier': identifier})));

  Future<void> resetPassword(String challengeId, String code, String newPassword) => _api.post(
      '/v1/auth/password/reset',
      auth: false,
      body: {'challengeId': challengeId, 'code': code, 'newPassword': newPassword});

  Future<User> me() async => User.fromJson(_map(await _api.get('/v1/me')));

  Future<User> updateMe({String? displayName, String? locale}) async => User.fromJson(_map(await _api.patch(
      '/v1/me',
      body: {'displayName': ?displayName, 'locale': ?locale})));

  Future<User> addRole(String role) async => User.fromJson(_map(await _api.post('/v1/me/roles', body: {'role': role})));

  Future<void> logout(String refreshToken) =>
      _api.post('/v1/auth/logout', auth: false, body: {'refreshToken': refreshToken});

  Future<void> logoutEverywhere() => _api.post('/v1/auth/logout-all');

  Future<Map<String, dynamic>> exportData() async => _map(await _api.get('/v1/me/export'));

  Future<void> deleteAccount({String? password}) =>
      _api.delete('/v1/me', body: {'password': ?password});
}
