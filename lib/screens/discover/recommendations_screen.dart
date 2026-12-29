import 'package:flutter/material.dart';

import '../../api/catalog_api.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import 'place_screen.dart';

/// "For you": places and trips ranked for this traveller, each with why.
class RecommendationsScreen extends StatelessWidget {
  const RecommendationsScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final api = CatalogApi(Session.of(context).api);
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(backgroundColor: AppTheme.creamBg, foregroundColor: AppTheme.darkNavy, title: const Text('For you')),
      body: Loader<(List<Recommendation>, String)>(
        load: () => api.recommendations(CatalogApi.citySlug),
        builder: (context, data, _) {
          final (items, basis) = data;
          if (items.isEmpty) {
            return const EmptyState(icon: Icons.auto_awesome_rounded, title: 'No suggestions yet');
          }
          return ListView(
            padding: const EdgeInsets.only(bottom: 40),
            children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 4, 16, 8),
                child: Text(
                  switch (basis) {
                    'personal' => 'Picked from what you saved and booked.',
                    'editors' => "Our editors' picks.",
                    _ => 'Popular with travellers right now.',
                  },
                  style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText),
                ),
              ),
              for (final r in items) ...[
                if (r.place != null)
                  PlaceRow(place: r.place!, onTap: () => openPlace(context, r.place!))
                else if (r.experience != null)
                  ExperienceRow(experience: r.experience!, onTap: () => openExperience(context, r.experience!)),
                if (r.reasonText.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(104, 0, 16, 8),
                    child: Text(r.reasonText, style: AppTheme.sans(fontSize: 11.5, color: AppTheme.successGreen)),
                  ),
              ],
            ],
          );
        },
      ),
    );
  }
}
