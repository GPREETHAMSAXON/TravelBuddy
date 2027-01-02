import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:http/http.dart' as http;

import '../models/buddy_package.dart';
import '../supabase/supabase_config.dart';

/// What travellers said about a buddy. Anyone can read these.
class BuddyReviews {
  BuddyReviews._();

  /// The newest reviews first. Throws if they cannot be loaded.
  static Future<List<BuddyReview>> Function(String buddyId) load = fetch;

  @visibleForTesting
  static Future<List<BuddyReview>> fetch(String buddyId) async {
    if (!SupabaseEnvConfig.isConfigured) {
      throw StateError('Supabase is not configured.');
    }
    final response = await http.get(
      Uri.parse('${SupabaseEnvConfig.url}/rest/v1/app_buddy_reviews')
          .replace(queryParameters: {
        'select': 'reviewer_name,rating,comment,created_at',
        'buddy_id': 'eq.$buddyId',
        'order': 'created_at.desc',
        'limit': '50',
      }),
      headers: {'apikey': SupabaseEnvConfig.anonKey},
    ).timeout(const Duration(seconds: 15));
    if (response.statusCode != 200) {
      throw http.ClientException('Reviews returned ${response.statusCode}');
    }
    return [
      for (final row in jsonDecode(utf8.decode(response.bodyBytes)) as List)
        BuddyReview.fromJson(row as Map<String, dynamic>),
    ];
  }
}
