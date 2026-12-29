import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../services/deep_links.dart';
import '../../theme/app_theme.dart';

/// An offer from a notification: picture, discount, text and its code.
/// Everything comes with the notification, so it opens without a request.
class OfferScreen extends StatelessWidget {
  const OfferScreen({super.key, required this.data});

  final Map<String, dynamic> data;

  String? _s(String key) {
    final v = data[key];
    return v is String && v.isNotEmpty ? v : null;
  }

  @override
  Widget build(BuildContext context) {
    final image = _s('tb_image') ?? _s('image');
    final title = _s('offerTitle') ?? _s('tb_title') ?? 'Offer';
    final body = _s('offerBody') ?? _s('tb_body') ?? '';
    final discount = _s('discount');
    final code = _s('code');
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(backgroundColor: AppTheme.creamBg, foregroundColor: AppTheme.darkNavy, title: const Text('Offer')),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 4, 16, 24),
        children: [
          if (image != null)
            ClipRRect(
              borderRadius: BorderRadius.circular(18),
              child: AspectRatio(
                aspectRatio: 16 / 9,
                child: Image.network(image, fit: BoxFit.cover,
                    errorBuilder: (_, _, _) => Container(color: AppTheme.iconBoxBg)),
              ),
            ),
          const SizedBox(height: 16),
          if (discount != null)
            Align(
              alignment: Alignment.centerLeft,
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
                decoration: BoxDecoration(color: AppTheme.primaryOrange, borderRadius: BorderRadius.circular(999)),
                child: Text(discount, style: AppTheme.sans(color: Colors.white, fontWeight: FontWeight.w800, fontSize: 12)),
              ),
            ),
          const SizedBox(height: 10),
          Text(title, style: AppTheme.serif(fontSize: 24, fontWeight: FontWeight.bold)),
          const SizedBox(height: 8),
          Text(body, style: AppTheme.sans(fontSize: 15, color: AppTheme.slateText)),
          if (code != null) ...[
            const SizedBox(height: 20),
            Container(
              padding: const EdgeInsets.fromLTRB(16, 10, 8, 10),
              decoration: BoxDecoration(
                color: Colors.white,
                borderRadius: BorderRadius.circular(14),
                border: Border.all(color: AppTheme.softBorder),
              ),
              child: Row(children: [
                const Icon(Icons.local_offer_outlined, color: AppTheme.primaryOrange),
                const SizedBox(width: 10),
                Expanded(child: Text(code, style: AppTheme.sans(fontSize: 18, fontWeight: FontWeight.w800, letterSpacing: 1.5))),
                TextButton(
                  onPressed: () {
                    Clipboard.setData(ClipboardData(text: code));
                    ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('Code copied')));
                  },
                  child: const Text('Copy'),
                ),
              ]),
            ),
          ],
          const SizedBox(height: 24),
          FilledButton.icon(
            style: FilledButton.styleFrom(backgroundColor: AppTheme.primaryOrange, minimumSize: const Size.fromHeight(50)),
            onPressed: () => DeepLinks.open('tb://buddies'),
            icon: const Icon(Icons.person_search_outlined),
            label: const Text('Find a buddy'),
          ),
          const SizedBox(height: 10),
          OutlinedButton.icon(
            style: OutlinedButton.styleFrom(minimumSize: const Size.fromHeight(50)),
            onPressed: () => DeepLinks.open('tb://explore'),
            icon: const Icon(Icons.map_outlined),
            label: const Text('Explore places'),
          ),
        ],
      ),
    );
  }
}
