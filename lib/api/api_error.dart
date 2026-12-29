import 'package:dio/dio.dart';

/// An error from the API (RFC 9457 problem JSON) or from the network.
class ApiException implements Exception {
  ApiException({
    required this.status,
    required this.code,
    required this.message,
    this.fieldErrors = const {},
    this.requestId,
    this.retryAfter,
  });

  /// HTTP status; 0 when the server could not be reached.
  final int status;

  /// The last part of the problem `type`, e.g. `invalid-credentials`;
  /// `network` when there was no response.
  final String code;

  /// Text to show the user.
  final String message;

  /// Messages per field, keyed by the server's field path (e.g. `email`).
  final Map<String, String> fieldErrors;

  /// Give this to support; it finds the request in the server logs.
  final String? requestId;

  /// For 429: how long to wait before trying again.
  final Duration? retryAfter;

  bool get isNetwork => status == 0;

  factory ApiException.network(DioException e) => ApiException(
        status: 0,
        code: 'network',
        message: "Can't reach TravelBuddy. Check your internet connection and try again.",
      );

  factory ApiException.fromResponse(Response<dynamic> r) {
    final status = r.statusCode ?? 0;
    final body = r.data is Map ? (r.data as Map).cast<String, dynamic>() : const <String, dynamic>{};
    final type = (body['type'] as String?) ?? '';
    final code = type.isEmpty ? 'http-$status' : type.split('/').last;
    final fields = <String, String>{};
    for (final e in (body['errors'] as List?) ?? const []) {
      if (e is Map && e['field'] is String && e['message'] is String) {
        fields[e['field'] as String] = e['message'] as String;
      }
    }
    Duration? retry;
    final ra = int.tryParse(r.headers.value('retry-after') ?? '');
    if (ra != null) retry = Duration(seconds: ra);
    final detail = body['detail'] as String? ?? body['title'] as String?;
    return ApiException(
      status: status,
      code: code,
      message: friendlyMessage(code, detail, retry),
      fieldErrors: fields,
      requestId: body['requestId'] as String? ?? r.headers.value('x-request-id'),
      retryAfter: retry,
    );
  }

  /// Friendlier text for codes the user is likely to meet; otherwise the
  /// server's own detail.
  static String friendlyMessage(String code, String? detail, Duration? retry) {
    switch (code) {
      case 'invalid-credentials':
        return 'That email and password don\'t match an account.';
      case 'email-taken':
        return 'An account with this email already exists. Try signing in instead.';
      case 'phone-taken':
        return 'This phone number is already used by another account.';
      case 'invalid-code':
        return 'That code is wrong or has expired. Ask for a new one.';
      case 'account-unavailable':
        return 'This account is suspended or deleted. Contact support if you think this is a mistake.';
      case 'consent-required':
        return 'Please accept the Terms and the Privacy policy to continue.';
      case 'rate-limited':
        final s = retry?.inSeconds;
        return s == null ? 'Too many attempts. Please wait a moment.' : 'Too many attempts. Try again in $s seconds.';
      case 'internal-error':
      case 'service-unavailable':
        return 'Something went wrong on our side. Please try again.';
    }
    return (detail == null || detail.isEmpty) ? 'Something went wrong. Please try again.' : _sentence(detail);
  }

  static String _sentence(String s) {
    final t = s[0].toUpperCase() + s.substring(1);
    return t.endsWith('.') ? t : '$t.';
  }

  @override
  String toString() => 'ApiException($status $code: $message)';
}
