import 'package:flutter/material.dart';

import '../../api/catalog_api.dart';
import '../../api/reference.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import '../bookings/booking_request_screen.dart';
import 'add_to_trip_sheet.dart';

/// A verified buddy's public profile: about, languages, areas, weekly hours
/// and what travellers said. From here the traveller requests a trip.
class BuddyProfileScreen extends StatefulWidget {
  const BuddyProfileScreen({
    super.key,
    required this.buddyId,
    this.preview,
    this.date,
    this.start,
    this.duration,
    this.placeId,
    this.experienceId,
    this.cartItemId,
  });
  final String buddyId;
  final BuddyCard? preview;
  final DateTime? date;
  final String? start;
  final String? duration;
  final String? placeId;
  final String? experienceId;
  final String? cartItemId;

  @override
  State<BuddyProfileScreen> createState() => _BuddyProfileScreenState();
}

class _BuddyProfileScreenState extends State<BuddyProfileScreen> {
  late final Future<(BuddyCard, ReviewPage, Reference)> _future;

  @override
  void initState() {
    super.initState();
    final s = Session.of(context, listen: false);
    final api = CatalogApi(s.api);
    _future = () async {
      final results = await Future.wait([
        api.buddy(widget.buddyId),
        api.buddyReviews(widget.buddyId),
        Reference.load(s.api),
      ]);
      return (results[0] as BuddyCard, results[1] as ReviewPage, results[2] as Reference);
    }();
  }

  static const _days = {'mon': 'Mon', 'tue': 'Tue', 'wed': 'Wed', 'thu': 'Thu', 'fri': 'Fri', 'sat': 'Sat', 'sun': 'Sun'};

  Widget _chips(List<String> labels) => Wrap(
        spacing: 6,
        runSpacing: 6,
        children: [
          for (final l in labels)
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
              decoration: BoxDecoration(color: const Color(0xFFF3ECE4), borderRadius: BorderRadius.circular(12)),
              child: Text(l, style: AppTheme.sans(fontSize: 12, fontWeight: FontWeight.w600, color: AppTheme.darkNavy)),
            ),
        ],
      );

  Widget _section(String title, Widget child) => Padding(
        padding: const EdgeInsets.only(top: 20),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(title, style: AppTheme.serif(fontSize: 17, fontWeight: FontWeight.bold, color: AppTheme.darkNavy)),
            const SizedBox(height: 8),
            child,
          ],
        ),
      );

  @override
  Widget build(BuildContext context) {
    final user = Session.of(context).user;
    final isMe = user?.id == widget.buddyId;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(backgroundColor: AppTheme.creamBg, foregroundColor: AppTheme.darkNavy, title: Text(widget.preview?.displayName ?? 'Buddy')),
      body: FutureBuilder<(BuddyCard, ReviewPage, Reference)>(
        future: _future,
        builder: (context, snap) {
          if (snap.hasError) {
            return LoadError(message: 'This profile could not be loaded.', onRetry: () => Navigator.of(context).pop());
          }
          if (!snap.hasData) return const Center(child: CircularProgressIndicator());
          final (b, reviews, ref) = snap.data!;
          final byDay = <String, List<WeeklySlot>>{};
          for (final s in b.weekly) {
            byDay.putIfAbsent(s.day, () => []).add(s);
          }
          return ListView(
            padding: const EdgeInsets.fromLTRB(20, 8, 20, 120),
            children: [
              Row(
                children: [
                  PersonAvatar(name: b.displayName, url: b.avatar?.large, size: 84),
                  const SizedBox(width: 16),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(children: [
                          Flexible(
                            child: Text(b.displayName, style: AppTheme.serif(fontSize: 22, fontWeight: FontWeight.bold, color: AppTheme.darkNavy)),
                          ),
                          if (b.verified) ...[
                            const SizedBox(width: 6),
                            const Tooltip(message: 'Identity verified', child: Icon(Icons.verified_rounded, color: Color(0xFF2563EB))),
                          ],
                        ]),
                        const SizedBox(height: 4),
                        Text(
                          [
                            if (b.age != null) '${b.age}',
                            if (ref.label('experience', b.experience) != null) '${ref.label('experience', b.experience)} guiding',
                          ].join(' · '),
                          style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText),
                        ),
                        const SizedBox(height: 4),
                        RatingLine(rating: b.rating, count: b.reviewCount, fontSize: 13),
                        const SizedBox(height: 4),
                        Text('${b.hourlyRate.label} per hour',
                            style: AppTheme.sans(fontSize: 14, fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
                      ],
                    ),
                  ),
                ],
              ),
              if (b.matchReasons.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(top: 14),
                  child: Container(
                    padding: const EdgeInsets.all(12),
                    decoration: BoxDecoration(color: const Color(0xFFECFDF5), borderRadius: BorderRadius.circular(14)),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        for (final r in b.matchReasons)
                          Text('✓ $r', style: AppTheme.sans(fontSize: 12.5, color: const Color(0xFF047857))),
                      ],
                    ),
                  ),
                ),
              if (b.about.isNotEmpty) _section('About', Text(b.about, style: AppTheme.sans(fontSize: 14, height: 1.5))),
              if (b.languages.isNotEmpty) _section('Speaks', _chips(ref.labels('languages', b.languages))),
              if (b.interests.isNotEmpty)
                _section('Loves showing', _chips([for (final i in b.interests) ref.label('interests', i) ?? i])),
              if (b.areas.isNotEmpty) _section('Areas', _chips(b.areas)),
              if (byDay.isNotEmpty)
                _section(
                  'Usual hours${b.timezone == null ? '' : ' (${b.timezone})'}',
                  Column(
                    children: [
                      for (final d in _days.entries)
                        if (byDay[d.key] != null)
                          Padding(
                            padding: const EdgeInsets.symmetric(vertical: 2),
                            child: Row(children: [
                              SizedBox(width: 48, child: Text(d.value, style: AppTheme.sans(fontWeight: FontWeight.w700))),
                              Text(byDay[d.key]!.map((s) => '${s.start}–${s.end}').join(', '), style: AppTheme.sans()),
                            ]),
                          ),
                    ],
                  ),
                ),
              _section(
                reviews.count == 0 ? 'Reviews' : 'Reviews (${reviews.count})',
                reviews.items.isEmpty
                    ? Text('No reviews yet.', style: AppTheme.sans(color: AppTheme.slateText))
                    : Column(children: [for (final r in reviews.items.take(10)) ReviewTile(review: r)]),
              ),
            ],
          );
        },
      ),
      bottomNavigationBar: isMe
          ? null
          : SafeArea(
              child: Padding(
                padding: const EdgeInsets.fromLTRB(20, 8, 20, 12),
                child: Row(
                  children: [
                    Expanded(
                      child: OutlinedButton(
                        style: OutlinedButton.styleFrom(minimumSize: const Size.fromHeight(50)),
                        onPressed: () async {
                          final name = widget.preview?.displayName;
                          final ok = await showAddToTripSheet(
                            context,
                            title: 'A trip',
                            buddyId: widget.buddyId,
                            buddyName: name,
                            placeId: widget.placeId,
                            experienceId: widget.experienceId,
                          );
                          if (ok && context.mounted) {
                            ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('Added to your trip cart')));
                          }
                        },
                        child: const Text('Add to trip'),
                      ),
                    ),
                    const SizedBox(width: 10),
                    Expanded(
                      child: FilledButton(
                        style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(50), backgroundColor: AppTheme.primaryOrange),
                        onPressed: () => Navigator.of(context).push(MaterialPageRoute(
                          builder: (_) => BookingRequestScreen(
                            buddyId: widget.buddyId,
                            buddyName: widget.preview?.displayName ?? 'your buddy',
                            date: widget.date,
                            start: widget.start,
                            duration: widget.duration,
                            placeId: widget.placeId,
                            experienceId: widget.experienceId,
                            cartItemId: widget.cartItemId,
                          ),
                        )),
                        child: const Text('Request a trip'),
                      ),
                    ),
                  ],
                ),
              ),
            ),
    );
  }
}

class ReviewTile extends StatelessWidget {
  const ReviewTile({super.key, required this.review});
  final Review review;

  @override
  Widget build(BuildContext context) {
    final d = review.createdAt;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 8),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          PersonAvatar(name: review.authorName, url: review.authorAvatar, size: 36),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(children: [
                  Expanded(child: Text(review.authorName, style: AppTheme.sans(fontWeight: FontWeight.w700))),
                  Text('${d.day}/${d.month}/${d.year}', style: AppTheme.sans(fontSize: 11, color: AppTheme.slateText)),
                ]),
                Row(children: [
                  for (var i = 1; i <= 5; i++)
                    Icon(i <= review.rating ? Icons.star_rounded : Icons.star_border_rounded, size: 15, color: const Color(0xFFF59E0B)),
                ]),
                if (review.body.isNotEmpty) ...[
                  const SizedBox(height: 4),
                  Text(review.body, style: AppTheme.sans(fontSize: 13, height: 1.4)),
                ],
              ],
            ),
          ),
        ],
      ),
    );
  }
}
