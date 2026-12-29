import 'package:flutter/material.dart';

import '../api/api_error.dart';
import '../api/catalog_api.dart';
import '../l10n/app_locale.dart';
import '../session/session.dart';
import '../theme/app_theme.dart';

/// A catalog photo: the bundled asset when the seed names one, else the
/// image URL, else a soft placeholder.
class CatalogPhoto extends StatelessWidget {
  const CatalogPhoto(this.image, {super.key, this.width, this.height, this.radius = 0, this.thumb = false});
  final CatalogImage image;
  final double? width;
  final double? height;
  final double radius;
  final bool thumb;

  @override
  Widget build(BuildContext context) {
    Widget placeholder() => Container(
          width: width,
          height: height,
          color: const Color(0xFFE9DED3),
          child: const Center(child: Icon(Icons.landscape_outlined, color: AppTheme.slateText)),
        );
    final url = (thumb ? image.thumbUrl : null) ?? image.url;
    Widget network() => url == null
        ? placeholder()
        : Image.network(url, width: width, height: height, fit: BoxFit.cover, errorBuilder: (_, _, _) => placeholder());
    final asset = image.asset;
    final child = asset != null && asset.isNotEmpty
        ? Image.asset(asset, width: width, height: height, fit: BoxFit.cover, errorBuilder: (_, _, _) => network())
        : network();
    return radius == 0 ? child : ClipRRect(borderRadius: BorderRadius.circular(radius), child: child);
  }
}

/// Round profile photo with initials when there is none.
class PersonAvatar extends StatelessWidget {
  const PersonAvatar({super.key, required this.name, this.url, this.size = 44});
  final String name;
  final String? url;
  final double size;

  @override
  Widget build(BuildContext context) {
    final initials = name.trim().split(RegExp(r'\s+')).where((s) => s.isNotEmpty).take(2).map((s) => s[0].toUpperCase()).join();
    return CircleAvatar(
      radius: size / 2,
      backgroundColor: AppTheme.iconBoxBg,
      foregroundImage: url == null ? null : NetworkImage(url!),
      child: Text(initials, style: AppTheme.sans(fontSize: size * 0.34, fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
    );
  }
}

/// "★ 4.8 (2,400)". Nothing at all when there are no ratings yet.
class RatingLine extends StatelessWidget {
  const RatingLine({super.key, required this.rating, required this.count, this.fontSize = 11, this.color});
  final double? rating;
  final int count;
  final double fontSize;
  final Color? color;

  @override
  Widget build(BuildContext context) {
    final r = rating;
    if (r == null) return const SizedBox.shrink();
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(Icons.star_rounded, size: fontSize + 3, color: const Color(0xFFF59E0B)),
        const SizedBox(width: 2),
        Text(
          count > 0 ? '${r.toStringAsFixed(1)} ($count)' : r.toStringAsFixed(1),
          style: AppTheme.sans(fontSize: fontSize, fontWeight: FontWeight.bold, color: color ?? AppTheme.darkNavy),
        ),
      ],
    );
  }
}

/// Heart that saves or removes a place or experience from the wishlist.
class SaveHeart extends StatefulWidget {
  const SaveHeart({super.key, this.placeId, this.experienceId, this.size = 20, this.onChanged});
  final String? placeId;
  final String? experienceId;
  final double size;
  final VoidCallback? onChanged;

  @override
  State<SaveHeart> createState() => _SaveHeartState();
}

class _SaveHeartState extends State<SaveHeart> {
  bool _busy = false;
  String get _id => widget.placeId ?? widget.experienceId!;

  Future<void> _toggle() async {
    if (_busy) return;
    final api = CatalogApi(Session.of(context).api);
    final messenger = ScaffoldMessenger.of(context);
    final saved = CatalogApi.savedIds.contains(_id);
    setState(() {
      _busy = true;
      saved ? CatalogApi.savedIds.remove(_id) : CatalogApi.savedIds.add(_id);
    });
    try {
      if (saved) {
        await api.unsave(placeId: widget.placeId, experienceId: widget.experienceId);
      } else {
        await api.save(placeId: widget.placeId, experienceId: widget.experienceId);
      }
      widget.onChanged?.call();
      messenger.showSnackBar(SnackBar(content: Text(saved ? 'Removed from your wishlist' : 'Saved to your wishlist'), duration: const Duration(seconds: 1)));
    } on ApiException catch (e) {
      setState(() => saved ? CatalogApi.savedIds.add(_id) : CatalogApi.savedIds.remove(_id));
      messenger.showSnackBar(SnackBar(content: Text(e.message)));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final saved = CatalogApi.savedIds.contains(_id);
    return InkResponse(
      onTap: _toggle,
      radius: widget.size,
      child: Container(
        padding: const EdgeInsets.all(6),
        decoration: BoxDecoration(color: Colors.white.withValues(alpha: 0.92), shape: BoxShape.circle),
        child: Icon(
          saved ? Icons.favorite_rounded : Icons.favorite_border_rounded,
          size: widget.size,
          color: saved ? AppTheme.primaryRed : AppTheme.darkNavy,
        ),
      ),
    );
  }
}

class SectionHeader extends StatelessWidget {
  const SectionHeader(this.title, {super.key, this.icon, this.onSeeAll});
  final String title;
  final IconData? icon;
  final VoidCallback? onSeeAll;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16),
      child: Row(
        children: [
          if (icon != null) ...[
            Icon(icon, color: AppTheme.primaryOrange, size: 16),
            const SizedBox(width: 5),
          ],
          Expanded(
            child: Text(title, style: AppTheme.serif(fontSize: 17, fontWeight: FontWeight.bold, color: AppTheme.darkNavy)),
          ),
          if (onSeeAll != null)
            GestureDetector(
              onTap: onSeeAll,
              child: Row(
                children: [
                  Text(tr('see_all'), style: AppTheme.sans(fontSize: 12, fontWeight: FontWeight.w600, color: AppTheme.primaryOrange)),
                  const SizedBox(width: 2),
                  const Icon(Icons.arrow_forward_rounded, size: 12, color: AppTheme.primaryOrange),
                ],
              ),
            ),
        ],
      ),
    );
  }
}

/// Shown when a screen's data could not load.
class LoadError extends StatelessWidget {
  const LoadError({super.key, required this.message, required this.onRetry});
  final String message;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(32),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Icon(Icons.cloud_off_rounded, size: 40, color: AppTheme.slateText),
            const SizedBox(height: 12),
            Text(message, textAlign: TextAlign.center, style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText)),
            const SizedBox(height: 12),
            OutlinedButton(onPressed: onRetry, child: Text(tr('try_again'))),
          ],
        ),
      ),
    );
  }
}

class EmptyState extends StatelessWidget {
  const EmptyState({super.key, required this.icon, required this.title, this.message, this.action});
  final IconData icon;
  final String title;
  final String? message;
  final Widget? action;

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(32),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: 64,
              height: 64,
              decoration: const BoxDecoration(color: AppTheme.iconBoxBg, shape: BoxShape.circle),
              child: Icon(icon, color: AppTheme.primaryOrange, size: 30),
            ),
            const SizedBox(height: 14),
            Text(title, textAlign: TextAlign.center, style: AppTheme.serif(fontSize: 18, fontWeight: FontWeight.bold)),
            if (message != null) ...[
              const SizedBox(height: 6),
              Text(message!, textAlign: TextAlign.center, style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText, height: 1.4)),
            ],
            if (action != null) ...[const SizedBox(height: 16), action!],
          ],
        ),
      ),
    );
  }
}

/// A row for a place in lists and search results.
class PlaceRow extends StatelessWidget {
  const PlaceRow({super.key, required this.place, required this.onTap});
  final Place place;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
        child: Row(
          children: [
            CatalogPhoto(place.image, width: 76, height: 76, radius: 14, thumb: true),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(place.name, style: AppTheme.serif(fontSize: 15, fontWeight: FontWeight.bold, color: AppTheme.darkNavy)),
                  const SizedBox(height: 2),
                  Text(
                    place.tagline.isNotEmpty ? place.tagline : place.category.name,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText),
                  ),
                  const SizedBox(height: 4),
                  Wrap(
                    spacing: 10,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      RatingLine(rating: place.rating, count: place.reviewCount),
                      if (place.distanceLabel != null)
                        Text('📍 ${place.distanceLabel}', style: AppTheme.sans(fontSize: 11, color: AppTheme.slateText)),
                      if (place.priceFrom != null)
                        Text('From ${place.priceFrom!.label}',
                            style: AppTheme.sans(fontSize: 11, fontWeight: FontWeight.w700, color: AppTheme.primaryOrange)),
                    ],
                  ),
                ],
              ),
            ),
            SaveHeart(placeId: place.id, size: 18),
          ],
        ),
      ),
    );
  }
}

/// A row for an experience (multi-day package).
class ExperienceRow extends StatelessWidget {
  const ExperienceRow({super.key, required this.experience, required this.onTap});
  final Experience experience;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
        child: Row(
          children: [
            CatalogPhoto(experience.image, width: 76, height: 76, radius: 14, thumb: true),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(experience.title, style: AppTheme.serif(fontSize: 15, fontWeight: FontWeight.bold, color: AppTheme.darkNavy)),
                  const SizedBox(height: 2),
                  Text(experience.subtitle, style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
                  if (experience.priceFrom != null) ...[
                    const SizedBox(height: 4),
                    Text('From ${experience.priceFrom!.label}',
                        style: AppTheme.sans(fontSize: 12, fontWeight: FontWeight.w700, color: AppTheme.primaryOrange)),
                  ],
                ],
              ),
            ),
            SaveHeart(experienceId: experience.id, size: 18),
          ],
        ),
      ),
    );
  }
}

/// A buddy in lists: photo, name, verified tick, rating, languages, price.
class BuddyRow extends StatelessWidget {
  const BuddyRow({super.key, required this.buddy, required this.onTap, this.languageLabels = const []});
  final BuddyCard buddy;
  final VoidCallback onTap;
  final List<String> languageLabels;

  @override
  Widget build(BuildContext context) {
    final price = buddy.estimatedPrice;
    return InkWell(
      onTap: onTap,
      child: Container(
        margin: const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: Colors.white,
          borderRadius: BorderRadius.circular(18),
          border: Border.all(color: AppTheme.softBorder),
        ),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            PersonAvatar(name: buddy.displayName, url: buddy.avatar?.small, size: 52),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Flexible(
                        child: Text(buddy.displayName,
                            overflow: TextOverflow.ellipsis,
                            style: AppTheme.serif(fontSize: 15, fontWeight: FontWeight.bold, color: AppTheme.darkNavy)),
                      ),
                      if (buddy.verified) ...[
                        const SizedBox(width: 4),
                        const Icon(Icons.verified_rounded, size: 16, color: Color(0xFF2563EB)),
                      ],
                      if (buddy.age != null) Text('  ${buddy.age}', style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
                    ],
                  ),
                  const SizedBox(height: 3),
                  RatingLine(rating: buddy.rating, count: buddy.reviewCount),
                  if (languageLabels.isNotEmpty) ...[
                    const SizedBox(height: 3),
                    Text('Speaks ${languageLabels.join(', ')}',
                        maxLines: 1, overflow: TextOverflow.ellipsis, style: AppTheme.sans(fontSize: 11.5, color: AppTheme.slateText)),
                  ],
                  if (buddy.matchReasons.isNotEmpty) ...[
                    const SizedBox(height: 3),
                    Text(buddy.matchReasons.first,
                        maxLines: 1, overflow: TextOverflow.ellipsis, style: AppTheme.sans(fontSize: 11.5, color: AppTheme.successGreen)),
                  ],
                  if (buddy.windows.isNotEmpty) ...[
                    const SizedBox(height: 3),
                    Text('Free ${buddy.windows.map((w) => w.label).join(', ')}',
                        maxLines: 1, overflow: TextOverflow.ellipsis, style: AppTheme.sans(fontSize: 11.5, color: AppTheme.darkNavy)),
                  ],
                ],
              ),
            ),
            Column(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                Text('${buddy.hourlyRate.label}/hr',
                    style: AppTheme.sans(fontSize: 13, fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
                if (price != null)
                  Text('≈ ${price.label} total', style: AppTheme.sans(fontSize: 10.5, color: AppTheme.slateText)),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

/// Runs [load] and shows a spinner, the error with a retry, or [builder].
class Loader<T> extends StatefulWidget {
  const Loader({super.key, required this.load, required this.builder});
  final Future<T> Function() load;
  final Widget Function(BuildContext context, T data, Future<void> Function() reload) builder;

  @override
  State<Loader<T>> createState() => _LoaderState<T>();
}

class _LoaderState<T> extends State<Loader<T>> {
  T? _data;
  String? _error;
  bool _loading = true;
  bool _started = false;

  @override
  void initState() {
    super.initState();
    _run();
  }

  Future<void> _run() async {
    if (mounted && _started) {
      setState(() {
        _loading = _data == null;
        _error = null;
      });
    }
    _started = true;
    try {
      final d = await widget.load();
      if (mounted) setState(() => _data = d);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_loading) return const Center(child: CircularProgressIndicator());
    final d = _data;
    if (d == null) return LoadError(message: _error ?? 'Something went wrong.', onRetry: _run);
    return widget.builder(context, d, _run);
  }
}
