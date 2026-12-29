import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:http/http.dart' as http;
import 'package:url_launcher/url_launcher.dart';

import '../theme/app_theme.dart';

/// Tells the traveller when a newer APK has been published.
///
/// Every push to `main` makes GitHub Actions build the app and publish it as
/// a GitHub release tagged `app-v<build number>` (see
/// .github/workflows/android.yml). That build passes its number in APP_BUILD.
/// On start the app asks GitHub for the latest release; if its number is
/// higher, it offers to download it. Android then installs it over this one
/// (the CI builds are all signed with the same key).
///
/// Builds made on a PC have APP_BUILD 0 and never ask.
class AppUpdate {
  AppUpdate._();

  static const int currentBuild = int.fromEnvironment('APP_BUILD');
  static const String repo = String.fromEnvironment('UPDATE_REPO', defaultValue: 'GPREETHAMSAXON/TravelBuddy');

  static bool _checked = false;

  /// The release build number in a tag like `app-v42`, else null.
  @visibleForTesting
  static int? buildOf(String tag) {
    final m = RegExp(r'^app-v(\d+)$').firstMatch(tag.trim());
    return m == null ? null : int.parse(m.group(1)!);
  }

  /// Checks once per app run and shows a dialog if an update exists. Never
  /// throws: no network or no release simply means no dialog.
  static Future<void> checkAndPrompt(BuildContext context, {http.Client? client}) async {
    if (_checked || currentBuild == 0 || kIsWeb || defaultTargetPlatform != TargetPlatform.android) return;
    _checked = true;
    final c = client ?? http.Client();
    try {
      final res = await c
          .get(Uri.parse('https://api.github.com/repos/$repo/releases/latest'),
              headers: const {'Accept': 'application/vnd.github+json'})
          .timeout(const Duration(seconds: 8));
      if (res.statusCode != 200) return;
      final j = jsonDecode(res.body) as Map<String, dynamic>;
      final latest = buildOf(j['tag_name'] as String? ?? '');
      if (latest == null || latest <= currentBuild) return;
      String? apkUrl;
      for (final a in (j['assets'] as List? ?? const [])) {
        final name = (a as Map)['name'] as String? ?? '';
        if (name.endsWith('.apk')) {
          apkUrl = a['browser_download_url'] as String?;
          if (name == 'TravelBuddy.apk') break;
        }
      }
      apkUrl ??= j['html_url'] as String?;
      if (apkUrl == null || !context.mounted) return;
      final notes = (j['body'] as String? ?? '').trim();
      final update = await showDialog<bool>(
        context: context,
        builder: (ctx) => AlertDialog(
          title: Text('Update available', style: AppTheme.serif(fontSize: 20)),
          content: Text(
            'Version ${j['name'] ?? latest} is ready (you have build $currentBuild).'
            '${notes.isEmpty ? '' : '\n\n${notes.length > 400 ? '${notes.substring(0, 400)}…' : notes}'}',
            style: AppTheme.sans(fontSize: 14, color: AppTheme.slateText),
          ),
          actions: [
            TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Later')),
            FilledButton(
              style: FilledButton.styleFrom(backgroundColor: AppTheme.primaryOrange),
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Download'),
            ),
          ],
        ),
      );
      if (update == true) {
        await launchUrl(Uri.parse(apkUrl), mode: LaunchMode.externalApplication);
      }
    } catch (_) {
      // Offline, rate-limited or no release yet: try again next app start.
    } finally {
      if (client == null) c.close();
    }
  }
}
