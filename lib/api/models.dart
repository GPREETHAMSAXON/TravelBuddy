/// The parts of the API's JSON the app reads. Unknown fields are ignored,
/// so the server can add fields without breaking the app.
library;

class User {
  User({
    required this.id,
    required this.displayName,
    required this.email,
    required this.emailVerified,
    required this.phone,
    required this.phoneVerified,
    required this.hasPassword,
    required this.roles,
    this.locale = 'en',
  });

  final String id;
  final String displayName;
  final String? email;
  final bool emailVerified;
  final String? phone;
  final bool phoneVerified;
  final bool hasPassword;
  final List<String> roles;
  final String locale;

  bool get isTraveller => roles.contains('traveller');
  bool get isBuddy => roles.contains('buddy');
  bool get isAdmin => roles.contains('admin');

  factory User.fromJson(Map<String, dynamic> j) => User(
        id: j['id'] as String,
        displayName: j['displayName'] as String? ?? '',
        email: j['email'] as String?,
        emailVerified: j['emailVerified'] as bool? ?? false,
        phone: j['phone'] as String?,
        phoneVerified: j['phoneVerified'] as bool? ?? false,
        hasPassword: j['hasPassword'] as bool? ?? false,
        roles: ((j['roles'] as List?) ?? const []).cast<String>(),
        locale: j['locale'] as String? ?? 'en',
      );
}

class AuthResponse {
  AuthResponse({
    required this.accessToken,
    required this.refreshToken,
    required this.user,
    required this.newUser,
  });

  final String accessToken;
  final String refreshToken;
  final User user;
  final bool newUser;

  factory AuthResponse.fromJson(Map<String, dynamic> j) => AuthResponse(
        accessToken: j['accessToken'] as String,
        refreshToken: j['refreshToken'] as String,
        user: User.fromJson((j['user'] as Map).cast<String, dynamic>()),
        newUser: j['newUser'] as bool? ?? false,
      );
}

/// A code was sent by email or SMS.
class CodeChallenge {
  CodeChallenge({
    required this.challengeId,
    required this.channel,
    required this.sentTo,
    required this.resendAfter,
  });

  final String challengeId;
  final String channel; // email | sms
  final String sentTo; // masked
  final Duration resendAfter;

  factory CodeChallenge.fromJson(Map<String, dynamic> j) => CodeChallenge(
        challengeId: j['challengeId'] as String,
        channel: j['channel'] as String? ?? 'email',
        sentTo: j['sentTo'] as String? ?? '',
        resendAfter: Duration(seconds: (j['resendAfterSeconds'] as num?)?.toInt() ?? 60),
      );
}

/// Profile completeness from GET /v1/travellers/me and /v1/buddies/me.
class Completeness {
  Completeness(this.percent, this.missing);
  final int percent;
  final List<String> missing;

  factory Completeness.fromJson(Map<String, dynamic>? j) => Completeness(
        (j?['percent'] as num?)?.toInt() ?? 0,
        ((j?['missing'] as List?) ?? const []).cast<String>(),
      );
}
