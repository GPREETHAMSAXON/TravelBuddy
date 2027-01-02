import 'package:flutter/material.dart';

import '../models/buddy_package.dart';
import '../models/buddy_profile.dart';
import '../models/buddy_search.dart';
import '../services/buddy_reviews.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import '../widgets/app_image.dart';
import '../widgets/gradient_button.dart';
import 'book_buddy_screen.dart';

const _tick = Color(0xFF1D8CF0);
const _star = Color(0xFFF5A623);
const _card = Color(0xFFFFFBF7);

/// What the traveller did on a buddy's profile.
enum BuddyChoice {
  /// They should join the trip that is being planned.
  chosen,

  /// They were taken off that trip.
  removed,

  /// One of their packages is now in the cart.
  inCart,
}

/// Opens a buddy's profile. Gives null if it was just closed.
///
/// With [canBook], the buddy's own packages can be booked from here. Without
/// it, the profile is for choosing who joins a trip to a place.
Future<BuddyChoice?> showBuddyProfile(
  BuildContext context,
  BuddyProfile buddy, {
  required bool selected,
  bool canBook = false,
}) =>
    Navigator.of(context).push<BuddyChoice>(
      MaterialPageRoute(
        builder: (_) => BuddyProfileScreen(
          buddy,
          selected: selected,
          canBook: canBook && buddy.hasPackages,
        ),
      ),
    );

class BuddyProfileScreen extends StatefulWidget {
  const BuddyProfileScreen(
    this.buddy, {
    super.key,
    required this.selected,
    required this.canBook,
  });

  final BuddyProfile buddy;
  final bool selected;
  final bool canBook;

  @override
  State<BuddyProfileScreen> createState() => _BuddyProfileScreenState();
}

class _BuddyProfileScreenState extends State<BuddyProfileScreen> {
  BuddyProfile get _buddy => widget.buddy;

  late final List<String> _photos = _buddy.photos.isNotEmpty
      ? _buddy.photos
      : [if (_buddy.photo.startsWith('https://')) _buddy.photo];
  int _photo = 0;
  int _tab = 0;
  List<BuddyReview>? _reviews;
  bool _reviewsFailed = false;

  @override
  void initState() {
    super.initState();
    BuddySearch.instance.loadSaved();
    if (_buddy.reviewCount > 0) _loadReviews();
  }

  Future<void> _loadReviews() async {
    if (_reviewsFailed) setState(() => _reviewsFailed = false);
    try {
      final reviews = await BuddyReviews.load(_buddy.id);
      if (mounted) setState(() => _reviews = reviews);
    } catch (error) {
      debugPrint('Reviews could not be loaded: $error');
      if (mounted) setState(() => _reviewsFailed = true);
    }
  }

  Future<void> _book() async {
    final added = await Navigator.of(context).push<bool>(
      MaterialPageRoute(builder: (_) => BookBuddyScreen(_buddy)),
    );
    if (added == true && mounted) Navigator.pop(context, BuddyChoice.inCart);
  }

  void _openGallery(int first) => Navigator.of(context).push<void>(
        MaterialPageRoute(
          fullscreenDialog: true,
          builder: (_) => _Gallery(_photos, first),
        ),
      );

  @override
  Widget build(BuildContext context) {
    final top = MediaQuery.paddingOf(context).top;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      body: Column(
        children: [
          Expanded(
            child: Stack(
              children: [
                SingleChildScrollView(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      _header(top),
                      // Pulled up over the photo.
                      Transform.translate(
                        offset: const Offset(0, -22),
                        child: _details(),
                      ),
                    ],
                  ),
                ),
                Positioned(
                  top: top + 8,
                  left: 14,
                  right: 14,
                  child: Row(
                    mainAxisAlignment: MainAxisAlignment.spaceBetween,
                    children: [
                      BuddyRoundButton(
                        icon: Icons.arrow_back_rounded,
                        label: 'Back',
                        onTap: () => Navigator.pop(context),
                      ),
                      BuddyHeartButton(_buddy),
                    ],
                  ),
                ),
              ],
            ),
          ),
          _bottomBar(),
        ],
      ),
    );
  }

  Widget _header(double top) {
    final working = _buddy.worksOn(DateTime.now());
    return ConstrainedBox(
      constraints: BoxConstraints(minHeight: top + 330),
      child: Stack(
        alignment: Alignment.bottomLeft,
        children: [
          Positioned.fill(
            child: GestureDetector(
              onTap: _photos.isEmpty ? null : () => _openGallery(_photo),
              child: _photos.isEmpty
                  ? _NoPhoto(_buddy.initials)
                  : AppImage(_photos[_photo]),
            ),
          ),
          const Positioned.fill(
            child: IgnorePointer(
              child: DecoratedBox(
                decoration: BoxDecoration(
                  gradient: LinearGradient(
                    begin: Alignment.topCenter,
                    end: Alignment.bottomCenter,
                    colors: [Color(0x00000000), Color(0xD9101820)],
                    stops: [0.42, 0.9],
                  ),
                ),
              ),
            ),
          ),
          // Large text makes the photo taller.
          Padding(
            padding: EdgeInsets.fromLTRB(18, top + 64, 18, 36),
            child: IgnorePointer(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Flexible(
                        child: Text(
                          _buddy.name,
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style:
                              AppTypography.headingLarge(color: Colors.white),
                        ),
                      ),
                      const SizedBox(width: 6),
                      const Icon(
                        Icons.verified_rounded,
                        color: _tick,
                        size: 22,
                        semanticLabel: 'Verified',
                      ),
                    ],
                  ),
                  const SizedBox(height: 2),
                  Row(
                    children: [
                      Expanded(
                        child: Text(
                          _buddy.headline.isEmpty
                              ? 'Verified Travel Buddy'
                              : _buddy.headline,
                          style: AppTypography.body(color: Colors.white),
                        ),
                      ),
                      const SizedBox(width: 8),
                      _availability(working),
                    ],
                  ),
                  if (_buddy.rating != null || _buddy.tripCount > 0) ...[
                    const SizedBox(height: 6),
                    _record(),
                  ],
                  if (_buddy.place.isNotEmpty) ...[
                    const SizedBox(height: 6),
                    Row(
                      children: [
                        const Icon(
                          Icons.location_on_rounded,
                          color: Colors.white,
                          size: 17,
                        ),
                        const SizedBox(width: 6),
                        Expanded(
                          child: Text(
                            _buddy.place,
                            style: AppTypography.bodySmall(color: Colors.white),
                          ),
                        ),
                      ],
                    ),
                  ],
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }

  /// From the days the buddy chose, so it does not promise a free hour.
  Widget _availability(bool working) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
        decoration: BoxDecoration(
          color: const Color(0xFFF1F8EE),
          borderRadius: BorderRadius.circular(16),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(
              Icons.circle,
              size: 8,
              color: working ? const Color(0xFF1E9E4A) : AppTheme.lightSlate,
            ),
            const SizedBox(width: 6),
            Text(
              working ? 'Available Today' : 'Off Today',
              style: AppTypography.labelSmall(
                color: working ? const Color(0xFF1B6B36) : AppTheme.slateText,
              ),
            ),
          ],
        ),
      );

  Widget _record() => Wrap(
        crossAxisAlignment: WrapCrossAlignment.center,
        spacing: 6,
        children: [
          if (_buddy.rating case final rating?) ...[
            const Icon(Icons.star_rounded, color: _star, size: 19),
            Text(
              rating.toStringAsFixed(1),
              style: AppTypography.bodyEmphasis(color: Colors.white),
            ),
            Text(
              '(${_count(_buddy.reviewCount, 'review')})',
              style: AppTypography.bodySmall(color: Colors.white),
            ),
          ],
          if (_buddy.rating != null && _buddy.tripCount > 0)
            Text('•', style: AppTypography.bodySmall(color: Colors.white)),
          if (_buddy.tripCount > 0)
            Text(
              _count(_buddy.tripCount, 'past trip'),
              style: AppTypography.bodySmall(color: Colors.white),
            ),
        ],
      );

  static String _count(int count, String noun) =>
      '$count $noun${count == 1 ? '' : 's'}';

  Widget _details() => Container(
        padding: const EdgeInsets.fromLTRB(14, 16, 14, 4),
        decoration: const BoxDecoration(
          color: AppTheme.creamBg,
          borderRadius: BorderRadius.vertical(top: Radius.circular(24)),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (_photos.length > 1) ...[
              _thumbnails(),
              const SizedBox(height: 12),
            ],
            if (_buddy.interests.isNotEmpty) ...[
              _interests(),
              const SizedBox(height: 8),
            ],
            _tabs(),
            const SizedBox(height: 16),
            ...switch (_tab) {
              0 => _about(),
              1 => _experience(),
              _ => _reviewList(),
            },
          ],
        ),
      );

  Widget _thumbnails() {
    const shown = 5;
    final more = _photos.length - shown;
    return Row(
      children: [
        for (var i = 0; i < shown; i++) ...[
          if (i > 0) const SizedBox(width: 8),
          Expanded(
            child: i >= _photos.length
                ? const SizedBox()
                : AspectRatio(
                    aspectRatio: 1.15,
                    child: Semantics(
                      button: true,
                      label: 'Photo ${i + 1}',
                      child: GestureDetector(
                        onTap: () => i == shown - 1 && more > 0
                            ? _openGallery(i)
                            : setState(() => _photo = i),
                        child: Container(
                          padding: const EdgeInsets.all(2),
                          decoration: BoxDecoration(
                            borderRadius: BorderRadius.circular(12),
                            border: Border.all(
                              width: 1.6,
                              color: i == _photo
                                  ? AppTheme.primaryOrange
                                  : Colors.transparent,
                            ),
                          ),
                          child: ClipRRect(
                            borderRadius: BorderRadius.circular(9),
                            child: Stack(
                              fit: StackFit.expand,
                              children: [
                                AppImage(_photos[i]),
                                if (i == shown - 1 && more > 0)
                                  Container(
                                    color: Colors.black54,
                                    alignment: Alignment.center,
                                    child: Text(
                                      '+$more',
                                      style: AppTypography.bodyEmphasis(
                                        color: Colors.white,
                                      ),
                                    ),
                                  ),
                              ],
                            ),
                          ),
                        ),
                      ),
                    ),
                  ),
          ),
        ],
      ],
    );
  }

  Widget _interests() => LayoutBuilder(
        builder: (context, box) {
          final items = _buddy.interests;
          final across = items.length.clamp(3, 5);
          // A little of the next one shows that there are more.
          final width = (box.maxWidth - 8 * (across - 1)) /
              (items.length > 5 ? 5.3 : across);
          return SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Row(
              children: [
                for (final (i, item) in items.indexed)
                  Container(
                    width: width,
                    margin: EdgeInsets.only(left: i == 0 ? 0 : 8),
                    padding:
                        const EdgeInsets.symmetric(horizontal: 4, vertical: 9),
                    decoration: _box(12),
                    child: Column(
                      children: [
                        Icon(
                          _iconFor(item),
                          color: AppTheme.primaryOrange,
                          size: 22,
                        ),
                        const SizedBox(height: 5),
                        FittedBox(
                          fit: BoxFit.scaleDown,
                          child: Text(
                            item,
                            style: AppTypography.labelSmall(
                              color: AppTheme.darkNavy,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
              ],
            ),
          );
        },
      );

  static IconData _iconFor(String interest) {
    final text = interest.toLowerCase();
    for (final (word, icon) in const [
      ('beach', Icons.beach_access_outlined),
      ('trek', Icons.hiking_rounded),
      ('food', Icons.restaurant_rounded),
      ('photo', Icons.photo_camera_outlined),
      ('adventur', Icons.landscape_outlined),
      ('heritage', Icons.account_balance_outlined),
      ('cultur', Icons.theater_comedy_outlined),
      ('nature', Icons.park_outlined),
      ('night', Icons.nightlife_rounded),
    ]) {
      if (text.contains(word)) return icon;
    }
    return Icons.interests_outlined;
  }

  Widget _tabs() => Row(
        children: [
          for (final (i, title)
              in const ['About Me', 'Experience', 'Reviews'].indexed)
            Expanded(
              child: Semantics(
                button: true,
                selected: i == _tab,
                child: InkWell(
                  onTap: () => setState(() => _tab = i),
                  child: Container(
                    padding: const EdgeInsets.symmetric(vertical: 12),
                    alignment: Alignment.center,
                    decoration: BoxDecoration(
                      border: Border(
                        bottom: BorderSide(
                          width: 2,
                          color: i == _tab
                              ? AppTheme.primaryOrange
                              : AppTheme.softBorder,
                        ),
                      ),
                    ),
                    child: Text(
                      title,
                      maxLines: 1,
                      style: AppTypography.label(
                        color: i == _tab
                            ? AppTheme.primaryOrange
                            : AppTheme.darkNavy,
                      ),
                    ),
                  ),
                ),
              ),
            ),
        ],
      );

  List<Widget> _about() {
    final facts = [
      if (_buddy.age case final age?)
        (Icons.calendar_month_outlined, '$age', 'Age'),
      if (_buddy.education.isNotEmpty)
        (Icons.school_outlined, _buddy.education, 'Education'),
      if (_buddy.experience.isNotEmpty)
        (Icons.map_outlined, _buddy.experience, 'Experience'),
      if (_buddy.languages.isNotEmpty)
        (Icons.chat_outlined, _buddy.languages.join(', '), 'Languages'),
      if (_buddy.travelsWith.isNotEmpty)
        (Icons.person_outline_rounded, _buddy.travelsWith, 'Traveling With'),
    ];
    return [
      if (_buddy.about.isNotEmpty) ...[
        Text('About Me', style: AppTypography.sectionTitle()),
        const SizedBox(height: 6),
        Text(
          _buddy.about,
          style: AppTypography.body(color: AppTheme.darkBlue, height: 1.45),
        ),
        const SizedBox(height: 14),
      ],
      if (facts.isNotEmpty) ...[
        _pairs([
          for (final (icon, value, label) in facts)
            Container(
              padding: const EdgeInsets.all(11),
              decoration: _box(14),
              child: _fact(icon, value, label),
            ),
        ]),
        const SizedBox(height: 14),
      ],
      if (_buddy.highlights.isNotEmpty) ...[
        Container(
          padding: const EdgeInsets.all(14),
          decoration: _box(18),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('Why Travel with Me?', style: AppTypography.sectionTitle()),
              const SizedBox(height: 12),
              _pairs([
                for (final item in _buddy.highlights)
                  _fact(
                    _highlights[item]?.$1 ?? Icons.star_outline_rounded,
                    item,
                    _highlights[item]?.$2 ?? '',
                  ),
              ]),
            ],
          ),
        ),
        const SizedBox(height: 14),
      ],
      if (_buddy.quote.isNotEmpty) _quote(),
      if (_buddy.about.isEmpty &&
          facts.isEmpty &&
          _buddy.highlights.isEmpty &&
          _buddy.quote.isEmpty)
        _empty('${_buddy.firstName} has not written about themselves yet.'),
    ];
  }

  static const _highlights = {
    'Local Insights': (Icons.favorite_outline_rounded, 'Hidden gems & stories'),
    'Safe & Friendly': (Icons.verified_user_outlined, 'Your safety comes first'),
    'Flexible Itineraries': (Icons.tune_rounded, 'Suited to your interests'),
    'Great Photos': (Icons.photo_camera_outlined, 'Capture your moments'),
    'Food Lover': (Icons.restaurant_rounded, 'The best local food'),
    'Family Friendly': (Icons.family_restroom_rounded, 'Good with all ages'),
  };

  /// Two beside each other, as tall as the taller one.
  Widget _pairs(List<Widget> items) => Column(
        children: [
          for (var i = 0; i < items.length; i += 2)
            Padding(
              padding: EdgeInsets.only(top: i == 0 ? 0 : 10),
              child: IntrinsicHeight(
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Expanded(child: items[i]),
                    if (i + 1 < items.length) ...[
                      const SizedBox(width: 10),
                      Expanded(child: items[i + 1]),
                    ],
                  ],
                ),
              ),
            ),
        ],
      );

  Widget _fact(IconData icon, String value, String label) => Row(
        children: [
          Icon(icon, color: AppTheme.primaryOrange, size: 24),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(value, style: AppTypography.itemTitleSmall()),
                if (label.isNotEmpty)
                  Text(
                    label,
                    style: AppTypography.caption(color: AppTheme.slateText),
                  ),
              ],
            ),
          ),
        ],
      );

  Widget _quote() => ClipRRect(
        borderRadius: BorderRadius.circular(18),
        child: Stack(
          children: [
            Positioned.fill(
              child: _photos.isEmpty
                  ? const DecoratedBox(
                      decoration:
                          BoxDecoration(gradient: AppTheme.primaryGradient),
                    )
                  : AppImage(_photos.last),
            ),
            if (_photos.isNotEmpty)
              const Positioned.fill(
                child: ColoredBox(color: Color(0x8C101820)),
              ),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 24),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Text(
                    '“${_buddy.quote}”',
                    textAlign: TextAlign.center,
                    style: AppTypography.headingMedium(color: Colors.white),
                  ),
                  const SizedBox(height: 6),
                  Text(
                    '– ${_buddy.name}',
                    textAlign: TextAlign.center,
                    style: AppTypography.bodySmall(color: Colors.white),
                  ),
                ],
              ),
            ),
          ],
        ),
      );

  List<Widget> _experience() {
    final any = _buddy.experience.isNotEmpty ||
        _buddy.tripCount > 0 ||
        _buddy.areas.isNotEmpty ||
        _buddy.days.isNotEmpty;
    return [
      if (_buddy.experience.isNotEmpty) ...[
        _fact(Icons.workspace_premium_outlined, _buddy.experience,
            'Guide experience'),
        const SizedBox(height: 14),
      ],
      if (_buddy.tripCount > 0) ...[
        _fact(Icons.luggage_outlined, _count(_buddy.tripCount, 'past trip'),
            'Booked on Travel Buddy'),
        const SizedBox(height: 14),
      ],
      ..._tags('Areas Covered', _buddy.areas),
      ..._tags('Available Days', _buddy.days),
      if (!any)
        _empty('${_buddy.firstName} has not added their experience yet.'),
    ];
  }

  List<Widget> _tags(String title, List<String> items) => [
        if (items.isNotEmpty) ...[
          Text(title, style: AppTypography.sectionTitle()),
          const SizedBox(height: 8),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final item in items)
                Container(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
                  decoration: BoxDecoration(
                    color: AppTheme.iconBoxBg,
                    borderRadius: BorderRadius.circular(14),
                  ),
                  child: Text(item, style: AppTypography.label()),
                ),
            ],
          ),
          const SizedBox(height: 16),
        ],
      ];

  List<Widget> _reviewList() {
    final reviews = _reviews;
    if (_buddy.reviewCount == 0) {
      return [
        _empty('No reviews yet. Travellers can review ${_buddy.firstName} '
            'after their trip.'),
      ];
    }
    if (_reviewsFailed) {
      return [
        _empty('Reviews could not be loaded.'),
        TextButton(
          onPressed: _loadReviews,
          child: Text(
            'Try again',
            style: AppTypography.button(color: AppTheme.primaryOrange),
          ),
        ),
      ];
    }
    if (reviews == null) {
      return const [
        Padding(
          padding: EdgeInsets.all(28),
          child: Center(
            child: CircularProgressIndicator(color: AppTheme.primaryOrange),
          ),
        ),
      ];
    }
    return [
      for (final review in reviews)
        Container(
          margin: const EdgeInsets.only(bottom: 10),
          padding: const EdgeInsets.all(14),
          decoration: _box(16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Text(review.name, style: AppTypography.itemTitle()),
                  ),
                  Text(
                    BookBuddyScreen.dateLabel(review.date),
                    style: AppTypography.caption(color: AppTheme.slateText),
                  ),
                ],
              ),
              const SizedBox(height: 4),
              Semantics(
                label: '${review.rating} out of 5 stars',
                child: Row(
                  children: [
                    for (var star = 1; star <= 5; star++)
                      Icon(
                        star <= review.rating
                            ? Icons.star_rounded
                            : Icons.star_border_rounded,
                        color: _star,
                        size: 18,
                      ),
                  ],
                ),
              ),
              if (review.comment.isNotEmpty) ...[
                const SizedBox(height: 6),
                Text(
                  review.comment,
                  style: AppTypography.body(color: AppTheme.darkBlue),
                ),
              ],
            ],
          ),
        ),
    ];
  }

  Widget _empty(String text) => Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 24),
        child: Text(
          text,
          textAlign: TextAlign.center,
          style: AppTypography.body(color: AppTheme.slateText),
        ),
      );

  Widget _bottomBar() {
    final name = _buddy.firstName;
    final choose = widget.selected
        ? OutlinedButton(
            onPressed: () => Navigator.pop(context, BuddyChoice.removed),
            style: OutlinedButton.styleFrom(
              minimumSize: const Size.fromHeight(50),
              side: const BorderSide(color: AppTheme.primaryOrange),
              shape: const StadiumBorder(),
            ),
            child: Text(
              'Remove from Trip',
              style: AppTypography.buttonLarge(color: AppTheme.primaryOrange),
            ),
          )
        : widget.canBook
            ? TextButton(
                onPressed: () => Navigator.pop(context, BuddyChoice.chosen),
                child: Text(
                  'Add to a trip to a place instead',
                  style: AppTypography.button(color: AppTheme.primaryOrange),
                ),
              )
            : GradientButton(
                text: 'Choose $name',
                onPressed: () => Navigator.pop(context, BuddyChoice.chosen),
              );
    return Container(
      padding: EdgeInsets.fromLTRB(
        20,
        12,
        20,
        MediaQuery.paddingOf(context).bottom + (widget.canBook ? 6 : 14),
      ),
      decoration: const BoxDecoration(
        color: _card,
        border: Border(top: BorderSide(color: AppTheme.softBorder)),
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (widget.canBook) ...[
            GradientButton(text: 'Book with $name', onPressed: _book),
            const SizedBox(height: 4),
          ],
          choose,
        ],
      ),
    );
  }

  static BoxDecoration _box(double radius) => BoxDecoration(
        color: _card,
        borderRadius: BorderRadius.circular(radius),
        border: Border.all(color: AppTheme.softBorder),
      );
}

class _NoPhoto extends StatelessWidget {
  const _NoPhoto(this.initials);

  final String initials;

  @override
  Widget build(BuildContext context) => Container(
        decoration: const BoxDecoration(gradient: AppTheme.primaryGradient),
        alignment: const Alignment(0, -0.35),
        child: Text(
          initials,
          textScaler: TextScaler.noScaling,
          style: AppTypography.headingLarge(color: Colors.white)
              .copyWith(fontSize: 88),
        ),
      );
}

/// The round white buttons over a buddy's pages.
class BuddyRoundButton extends StatelessWidget {
  const BuddyRoundButton({
    super.key,
    required this.icon,
    required this.label,
    required this.onTap,
  });

  final IconData icon;
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Material(
        color: const Color(0xFFFFFBF7),
        shape: const CircleBorder(),
        elevation: 2,
        shadowColor: Colors.black26,
        child: IconButton(
          tooltip: label,
          onPressed: onTap,
          icon: Icon(icon, color: AppTheme.primaryRed, size: 23),
        ),
      );
}

class BuddyHeartButton extends StatelessWidget {
  const BuddyHeartButton(this.buddy, {super.key});

  final BuddyProfile buddy;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: BuddySearch.instance,
        builder: (context, _) {
          final saved = BuddySearch.instance.isSaved(buddy);
          return BuddyRoundButton(
            icon: saved ? Icons.favorite_rounded : Icons.favorite_border_rounded,
            label: saved
                ? 'Remove ${buddy.name} from saved'
                : 'Save ${buddy.name}',
            onTap: () => BuddySearch.instance.toggleSaved(buddy),
          );
        },
      );
}

class _Gallery extends StatefulWidget {
  const _Gallery(this.photos, this.first);

  final List<String> photos;
  final int first;

  @override
  State<_Gallery> createState() => _GalleryState();
}

class _GalleryState extends State<_Gallery> {
  late final _pages = PageController(initialPage: widget.first);
  late int _page = widget.first;

  @override
  void dispose() {
    _pages.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        backgroundColor: Colors.black,
        appBar: AppBar(
          backgroundColor: Colors.black,
          foregroundColor: Colors.white,
          centerTitle: true,
          title: Text(
            '${_page + 1} of ${widget.photos.length}',
            style: AppTypography.sectionTitle(color: Colors.white),
          ),
        ),
        body: PageView(
          controller: _pages,
          onPageChanged: (page) => setState(() => _page = page),
          children: [
            for (final photo in widget.photos)
              InteractiveViewer(child: AppImage(photo, fit: BoxFit.contain)),
          ],
        ),
      );
}
