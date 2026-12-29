import 'package:flutter/material.dart';

import '../../api/catalog_api.dart';
import '../../services/location.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import 'add_to_trip_sheet.dart';
import 'buddies_tab.dart';
import 'partner_screens.dart';

void openPlace(BuildContext context, Place p) =>
    Navigator.of(context).push(MaterialPageRoute(builder: (_) => PlaceScreen(placeId: p.id, preview: p)));

void openExperience(BuildContext context, Experience e) =>
    Navigator.of(context).push(MaterialPageRoute(builder: (_) => ExperienceScreen(experienceId: e.id, preview: e)));

/// A place with its full description, and what you can do next: save it,
/// find a buddy who covers it, add it to the trip, or get a ride there.
class PlaceScreen extends StatelessWidget {
  const PlaceScreen({super.key, required this.placeId, this.preview});
  final String placeId;
  final Place? preview;

  @override
  Widget build(BuildContext context) {
    final api = CatalogApi(Session.of(context, listen: false).api);
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      body: Loader<Place>(
        load: () => api.place(placeId, near: LocationService.last),
        builder: (context, p, _) => CustomScrollView(
          slivers: [
            SliverAppBar(
              expandedHeight: 260,
              pinned: true,
              backgroundColor: AppTheme.creamBg,
              foregroundColor: AppTheme.darkNavy,
              actions: [Padding(padding: const EdgeInsets.only(right: 12), child: SaveHeart(placeId: p.id))],
              flexibleSpace: FlexibleSpaceBar(background: CatalogPhoto(p.image, width: double.infinity, height: 300)),
            ),
            SliverToBoxAdapter(
              child: Padding(
                padding: const EdgeInsets.fromLTRB(20, 18, 20, 120),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    if (p.featuredTag.isNotEmpty || p.category.name.isNotEmpty)
                      Text(
                        (p.featuredTag.isNotEmpty ? p.featuredTag : p.category.name).toUpperCase(),
                        style: AppTheme.sans(fontSize: 11, fontWeight: FontWeight.w700, color: AppTheme.primaryOrange, letterSpacing: 0.8),
                      ),
                    const SizedBox(height: 6),
                    Text(p.name, style: AppTheme.serif(fontSize: 26, fontWeight: FontWeight.bold, color: AppTheme.darkNavy)),
                    if (p.tagline.isNotEmpty) ...[
                      const SizedBox(height: 4),
                      Text(p.tagline, style: AppTheme.sans(fontSize: 14, color: AppTheme.slateText)),
                    ],
                    const SizedBox(height: 10),
                    Wrap(
                      spacing: 14,
                      runSpacing: 6,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      children: [
                        RatingLine(rating: p.rating, count: p.reviewCount, fontSize: 13),
                        if (p.distanceLabel != null)
                          Row(mainAxisSize: MainAxisSize.min, children: [
                            const Icon(Icons.location_on_rounded, size: 15, color: AppTheme.primaryOrange),
                            Text(' ${p.distanceLabel} away', style: AppTheme.sans(fontSize: 13)),
                          ]),
                      ],
                    ),
                    if (p.priceLine != null) ...[
                      const SizedBox(height: 12),
                      Container(
                        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                        decoration: BoxDecoration(color: AppTheme.iconBoxBg, borderRadius: BorderRadius.circular(12)),
                        child: Text(p.priceLine!, style: AppTheme.sans(fontSize: 13, fontWeight: FontWeight.w700, color: AppTheme.primaryOrange)),
                      ),
                    ],
                    const SizedBox(height: 16),
                    Text(
                      (p.description?.isNotEmpty ?? false) ? p.description! : p.shortDescription,
                      style: AppTheme.sans(fontSize: 14, height: 1.55, color: AppTheme.darkNavy),
                    ),
                    if (p.address.isNotEmpty) ...[
                      const SizedBox(height: 16),
                      Row(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          const Icon(Icons.map_outlined, size: 18, color: AppTheme.slateText),
                          const SizedBox(width: 8),
                          Expanded(child: Text(p.address, style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText))),
                        ],
                      ),
                    ],
                    const SizedBox(height: 20),
                    Wrap(
                      spacing: 10,
                      runSpacing: 10,
                      children: [
                        OutlinedButton.icon(
                          icon: const Icon(Icons.people_alt_outlined, size: 18),
                          label: const Text('Buddies who cover this'),
                          onPressed: () => Navigator.of(context).push(MaterialPageRoute(
                            builder: (_) => Scaffold(
                              appBar: AppBar(title: Text('Buddies for ${p.name}')),
                              body: BuddiesTab(placeId: p.id),
                            ),
                          )),
                        ),
                        OutlinedButton.icon(
                          icon: const Icon(Icons.local_taxi_outlined, size: 18),
                          label: const Text('Get there'),
                          onPressed: () => Navigator.of(context).push(MaterialPageRoute(
                            builder: (_) => TransportScreen(toPlace: p),
                          )),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
      bottomNavigationBar: _AddBar(
        label: 'Add to my trip',
        onPressed: (context) async {
          final p = preview;
          final ok = await showAddToTripSheet(context, title: p?.name ?? 'This place', placeId: placeId);
          if (ok && context.mounted) {
            ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('Added to your trip cart')));
          }
        },
      ),
    );
  }
}

class ExperienceScreen extends StatelessWidget {
  const ExperienceScreen({super.key, required this.experienceId, this.preview});
  final String experienceId;
  final Experience? preview;

  @override
  Widget build(BuildContext context) {
    final api = CatalogApi(Session.of(context, listen: false).api);
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      body: Loader<Experience>(
        load: () => api.experience(experienceId),
        builder: (context, e, _) => CustomScrollView(
          slivers: [
            SliverAppBar(
              expandedHeight: 240,
              pinned: true,
              backgroundColor: AppTheme.creamBg,
              foregroundColor: AppTheme.darkNavy,
              actions: [Padding(padding: const EdgeInsets.only(right: 12), child: SaveHeart(experienceId: e.id))],
              flexibleSpace: FlexibleSpaceBar(background: CatalogPhoto(e.image, width: double.infinity, height: 280)),
            ),
            SliverToBoxAdapter(
              child: Padding(
                padding: const EdgeInsets.fromLTRB(20, 18, 20, 8),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(e.title, style: AppTheme.serif(fontSize: 26, fontWeight: FontWeight.bold, color: AppTheme.darkNavy)),
                    const SizedBox(height: 4),
                    Text(e.subtitle, style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText)),
                    if (e.priceFrom != null) ...[
                      const SizedBox(height: 10),
                      Text('From ${e.priceFrom!.label} per person',
                          style: AppTheme.sans(fontSize: 15, fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
                    ],
                    const SizedBox(height: 14),
                    Text(
                      (e.description?.isNotEmpty ?? false) ? e.description! : e.summary,
                      style: AppTheme.sans(fontSize: 14, height: 1.55),
                    ),
                    if (e.stops.isNotEmpty) ...[
                      const SizedBox(height: 20),
                      Text('Stops', style: AppTheme.serif(fontSize: 18, fontWeight: FontWeight.bold)),
                    ],
                  ],
                ),
              ),
            ),
            SliverList.builder(
              itemCount: e.stops.length,
              itemBuilder: (context, i) => PlaceRow(place: e.stops[i], onTap: () => openPlace(context, e.stops[i])),
            ),
            const SliverToBoxAdapter(child: SizedBox(height: 120)),
          ],
        ),
      ),
      bottomNavigationBar: _AddBar(
        label: 'Add to my trip',
        onPressed: (context) async {
          final ok = await showAddToTripSheet(context, title: preview?.title ?? 'This experience', experienceId: experienceId);
          if (ok && context.mounted) {
            ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('Added to your trip cart')));
          }
        },
      ),
    );
  }
}

class _AddBar extends StatelessWidget {
  const _AddBar({required this.label, required this.onPressed});
  final String label;
  final Future<void> Function(BuildContext context) onPressed;

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(20, 8, 20, 12),
        child: SizedBox(
          height: 52,
          child: FilledButton.icon(
            style: FilledButton.styleFrom(
              backgroundColor: AppTheme.primaryOrange,
              shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(26)),
            ),
            icon: const Icon(Icons.add_shopping_cart_rounded),
            label: Text(label, style: AppTheme.sans(fontSize: 15, fontWeight: FontWeight.bold, color: Colors.white)),
            onPressed: () => onPressed(context),
          ),
        ),
      ),
    );
  }
}
