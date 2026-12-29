import 'package:flutter/material.dart';

import '../../api/catalog_api.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import 'place_screen.dart';

/// The Wishlist tab: saved places and experiences, newest first.
class WishlistTab extends StatefulWidget {
  const WishlistTab({super.key});

  @override
  State<WishlistTab> createState() => _WishlistTabState();
}

class _WishlistTabState extends State<WishlistTab> {
  Key _key = UniqueKey();

  @override
  Widget build(BuildContext context) {
    final api = CatalogApi(Session.of(context).api);
    return Loader<List<SavedItem>>(
      key: _key,
      load: () async {
        final items = await api.wishlist();
        CatalogApi.savedIds
          ..clear()
          ..addAll(items.map((i) => i.id));
        return items;
      },
      builder: (context, items, reload) {
        if (items.isEmpty) {
          return const EmptyState(
            icon: Icons.favorite_border_rounded,
            title: 'Nothing saved yet',
            message: 'Tap the heart on a place or trip to keep it here.',
          );
        }
        return RefreshIndicator(
          onRefresh: reload,
          child: ListView(
            padding: const EdgeInsets.only(top: 8, bottom: 120),
            children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 0, 16, 4),
                child: Text('Saved', style: AppTheme.serif(fontSize: 22, fontWeight: FontWeight.bold)),
              ),
              for (final i in items)
                if (i.place != null)
                  PlaceRow(
                    place: i.place!,
                    onTap: () async {
                      await Navigator.of(context).push(
                        MaterialPageRoute(builder: (_) => PlaceScreen(placeId: i.place!.id, preview: i.place)),
                      );
                      setState(() => _key = UniqueKey());
                    },
                  )
                else
                  ExperienceRow(
                    experience: i.experience!,
                    onTap: () async {
                      await Navigator.of(context).push(
                        MaterialPageRoute(builder: (_) => ExperienceScreen(experienceId: i.experience!.id, preview: i.experience)),
                      );
                      setState(() => _key = UniqueKey());
                    },
                  ),
            ],
          ),
        );
      },
    );
  }
}
