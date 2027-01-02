import 'dart:convert';

import 'package:firebase_auth/firebase_auth.dart';
import 'package:http/http.dart' as http;

import '../supabase/supabase_config.dart';

/// The server understood the request, but something it needs has changed.
class AppFunctionConflict implements Exception {
  const AppFunctionConflict([this.message]);

  /// The server's explanation, written for the user.
  final String? message;
}

/// Calls one of the project's Supabase Edge Functions as the signed-in user.
/// Throws if it cannot be reached or does not accept the request.
class AppFunctions {
  AppFunctions._();

  static const _limit = Duration(seconds: 15);

  static Future<Map<String, dynamic>> post(
    String function,
    Map<String, Object?> body, {
    Duration? limit,
  }) async {
    if (!SupabaseEnvConfig.isConfigured) {
      throw StateError('Supabase is not configured.');
    }
    var response = await _send(function, body, limit);
    // The saved token may be from before the user verified their email.
    if (response.statusCode == 403) {
      response = await _send(function, body, limit, newToken: true);
    }
    if (response.statusCode == 409) {
      throw AppFunctionConflict(_errorIn(response));
    }
    if (response.statusCode != 200) {
      throw http.ClientException('$function returned ${response.statusCode}');
    }
    return jsonDecode(utf8.decode(response.bodyBytes)) as Map<String, dynamic>;
  }

  static Future<http.Response> _send(
    String function,
    Map<String, Object?> body,
    Duration? limit, {
    bool newToken = false,
  }) async {
    final token = await FirebaseAuth.instance.currentUser
        ?.getIdToken(newToken)
        .timeout(_limit);
    if (token == null) throw StateError('Not signed in.');
    return http
        .post(
          Uri.parse('${SupabaseEnvConfig.url}/functions/v1/$function'),
          headers: {
            'apikey': SupabaseEnvConfig.anonKey,
            'Authorization': 'Bearer $token',
            'Content-Type': 'application/json',
          },
          body: jsonEncode(body),
        )
        .timeout(limit ?? _limit);
  }

  static String? _errorIn(http.Response response) {
    try {
      final body = jsonDecode(utf8.decode(response.bodyBytes));
      return (body as Map<String, dynamic>)['error'] as String?;
    } catch (_) {
      return null;
    }
  }
}
