import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../theme/app_theme.dart';
import 'web_config.dart';

/// On the website: a short note that a feature works fully only in the app,
/// with a link to download it. In the apps it shows nothing.
class AppOnlyNote extends StatelessWidget {
  const AppOnlyNote({super.key, required this.message, this.margin = const EdgeInsets.only(top: 16)});

  final String message;
  final EdgeInsetsGeometry margin;

  @override
  Widget build(BuildContext context) {
    if (!kIsWeb) return const SizedBox.shrink();
    return Container(
      margin: margin,
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: const Color(0xFFFFF4EE),
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: const Color(0xFFFFD3C2)),
      ),
      child: Row(children: [
        const Icon(Icons.phone_android_rounded, color: AppTheme.primaryOrange),
        const SizedBox(width: 12),
        Expanded(child: Text(message, style: AppTheme.sans(fontSize: 13, color: AppTheme.darkNavy))),
        TextButton(
          onPressed: () => launchUrl(Uri.parse(WebConfig.apkUrl), mode: LaunchMode.externalApplication),
          child: const Text('Get the app'),
        ),
      ]),
    );
  }
}
