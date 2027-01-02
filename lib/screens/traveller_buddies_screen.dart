import 'package:flutter/material.dart';

import '../models/buddy_profile.dart';
import '../models/buddy_search.dart';
import '../services/remote_content.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import '../widgets/buddy_picker.dart';
import 'buddy_profile_screen.dart';

const _tick = Color(0xFF1D8CF0);

const _icons = {
  BuddyPreference.beaches: Icons.beach_access_outlined,
  BuddyPreference.photography: Icons.photo_camera_outlined,
  BuddyPreference.food: Icons.restaurant_rounded,
  BuddyPreference.adventure: Icons.hiking_rounded,
  BuddyPreference.heritage: Icons.account_balance_outlined,
  BuddyPreference.nightLife: Icons.nightlife_rounded,
};

BoxDecoration _box({bool selected = false, double radius = 18}) =>
    BoxDecoration(
      color: selected ? const Color(0xFFFFE9DA) : const Color(0xFFFFFBF7),
      borderRadius: BorderRadius.circular(radius),
      border: Border.all(
        color: selected ? AppTheme.primaryOrange : AppTheme.softBorder,
      ),
      boxShadow: [
        BoxShadow(
          color: const Color(0xFFDC9566).withValues(alpha: 0.12),
          blurRadius: 10,
          offset: const Offset(0, 3),
        ),
      ],
    );

/// The Buddies tab: every approved buddy, best match first.
class TravellerBuddiesScreen extends StatefulWidget {
  const TravellerBuddiesScreen({
    super.key,
    required this.onBackToHome,
    required this.onOpenCart,
  });

  final VoidCallback onBackToHome;
  final VoidCallback onOpenCart;

  @override
  State<TravellerBuddiesScreen> createState() => _TravellerBuddiesScreenState();
}

class _TravellerBuddiesScreenState extends State<TravellerBuddiesScreen> {
  final _search = BuddySearch.instance;
  bool _loading = false;

  @override
  void initState() {
    super.initState();
    _search.loadSaved();
    _load();
  }

  Future<void> _load({bool force = false}) async {
    setState(() => _loading = true);
    await RemoteContent.buddies.refresh(force: force);
    if (mounted) setState(() => _loading = false);
  }

  Future<void> _open(BuddyProfile buddy) async {
    final choice = await showBuddyProfile(
      context,
      buddy,
      selected: _search.chosen?.id == buddy.id,
      canBook: true,
    );
    // Closing the profile changes nothing.
    if (choice == null || !mounted) return;
    final inCart = choice == BuddyChoice.inCart;
    if (!inCart) {
      _search.chosen = choice == BuddyChoice.chosen ? buddy : null;
    }
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(
        SnackBar(
          content: Text(
            switch (choice) {
              BuddyChoice.inCart =>
                'Your booking with ${buddy.firstName} is in the cart.',
              BuddyChoice.chosen =>
                '${buddy.firstName} is chosen. Now pick a place to add them '
                    'to your trip.',
              BuddyChoice.removed => '${buddy.firstName} is no longer chosen.',
            },
            style: AppTypography.notification(color: Colors.white),
          ),
          backgroundColor: AppTheme.darkNavy,
          action: inCart
              ? SnackBarAction(
                  label: 'View Cart',
                  textColor: AppTheme.iconBoxBg,
                  onPressed: widget.onOpenCart,
                )
              : null,
        ),
      );
  }

  Future<T?> _sheet<T>(Widget child) => showModalBottomSheet<T>(
        context: context,
        isScrollControlled: true,
        useSafeArea: true,
        showDragHandle: true,
        backgroundColor: AppTheme.offWhite,
        shape: const RoundedRectangleBorder(
          borderRadius: BorderRadius.vertical(top: Radius.circular(28)),
        ),
        builder: (_) => child,
      );

  Future<void> _pickCity(List<BuddyProfile> buddies) async {
    final cities = {
      for (final buddy in buddies)
        if (buddy.city.isNotEmpty) buddy.city,
    }.toList()
      ..sort();
    // An empty answer is every city; null is closing the sheet.
    final city = await _sheet<String>(_OptionSheet(
      title: 'City',
      options: {'': 'All cities', for (final city in cities) city: city},
      selected: _search.city ?? '',
    ));
    if (city != null) _search.city = city.isEmpty ? null : city;
  }

  Future<void> _pickSort() async {
    final sort = await _sheet<BuddySort>(_OptionSheet(
      title: 'Sort Buddies',
      options: {for (final sort in BuddySort.values) sort: sort.label},
      selected: _search.sort,
    ));
    if (sort != null) _search.sort = sort;
  }

  void _edit(List<BuddyProfile> buddies) {
    final languages = {
      ..._search.languages,
      for (final buddy in buddies) ...buddy.languages,
    }.toList()
      ..sort();
    _sheet<void>(_PreferencesSheet(languages));
  }

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      bottom: false,
      child: ListenableBuilder(
        listenable: Listenable.merge([_search, RemoteContent.buddies.content]),
        builder: (context, _) {
          final all = RemoteContent.buddies.content.value;
          final shown = _search.apply(all ?? const []);
          return RefreshIndicator(
            color: AppTheme.primaryOrange,
            onRefresh: () => _load(force: true),
            child: ListView(
              physics: const AlwaysScrollableScrollPhysics(
                parent: BouncingScrollPhysics(),
              ),
              padding: const EdgeInsets.fromLTRB(16, 12, 16, 120),
              children: [
                _buildHeader(all ?? const []),
                const SizedBox(height: 16),
                _heading(
                  'Your Preferences',
                  action: _HeadingButton(
                    'Edit',
                    Icons.edit_outlined,
                    () => _edit(all ?? const []),
                  ),
                ),
                const SizedBox(height: 8),
                const _PreferenceGrid(),
                if (_search.languages.isNotEmpty) ...[
                  const SizedBox(height: 10),
                  Text(
                    'Speaks ${_search.languages.join(' or ')}',
                    style: AppTypography.label(color: AppTheme.primaryOrange),
                  ),
                ],
                const SizedBox(height: 20),
                _heading(
                  'Recommended Buddies',
                  action: _HeadingButton('Sort', Icons.sort_rounded, _pickSort),
                ),
                const SizedBox(height: 8),
                if (shown.isEmpty)
                  _buildEmpty(all)
                else
                  for (final buddy in shown)
                    Padding(
                      padding: const EdgeInsets.only(bottom: 12),
                      child: _BuddyRow(buddy, onOpen: () => _open(buddy)),
                    ),
              ],
            ),
          );
        },
      ),
    );
  }

  Widget _buildHeader(List<BuddyProfile> buddies) => Column(
        children: [
          Row(
            children: [
              Semantics(
                button: true,
                label: 'Back to Home',
                child: GestureDetector(
                  onTap: widget.onBackToHome,
                  child: Container(
                    width: 42,
                    height: 42,
                    decoration: _box(radius: 21),
                    child: const Icon(
                      Icons.arrow_back_rounded,
                      color: AppTheme.primaryOrange,
                      size: 20,
                    ),
                  ),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: FittedBox(
                  fit: BoxFit.scaleDown,
                  child: Text.rich(
                    const TextSpan(
                      text: 'Find Your ',
                      children: [
                        TextSpan(
                          text: 'Travel Buddy',
                          style: TextStyle(color: AppTheme.primaryOrange),
                        ),
                      ],
                    ),
                    style: AppTypography.headingLarge(color: AppTheme.darkNavy),
                  ),
                ),
              ),
              // Keeps the title in the middle.
              const SizedBox(width: 30),
            ],
          ),
          const SizedBox(height: 2),
          Text(
            'Choose your preferences and find the perfect buddy',
            textAlign: TextAlign.center,
            style: AppTypography.caption(color: AppTheme.slateText),
          ),
          InkWell(
            borderRadius: BorderRadius.circular(16),
            onTap: () => _pickCity(buddies),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const Icon(
                    Icons.location_on_rounded,
                    color: AppTheme.primaryOrange,
                    size: 17,
                  ),
                  const SizedBox(width: 5),
                  Flexible(
                    child: Text(
                      _search.city ?? 'All cities',
                      overflow: TextOverflow.ellipsis,
                      style: AppTypography.button(color: AppTheme.darkNavy),
                    ),
                  ),
                  const SizedBox(width: 3),
                  const Icon(
                    Icons.keyboard_arrow_down_rounded,
                    color: AppTheme.primaryOrange,
                    size: 18,
                  ),
                ],
              ),
            ),
          ),
        ],
      );

  Widget _heading(String text, {required Widget action}) => Row(
        children: [
          Expanded(
            child: Text(
              text,
              style: AppTypography.sectionTitle(color: AppTheme.darkNavy),
            ),
          ),
          action,
        ],
      );

  Widget _buildEmpty(List<BuddyProfile>? all) {
    if (_loading && (all == null || all.isEmpty)) {
      return const Padding(
        padding: EdgeInsets.all(32),
        child: Center(
          child: CircularProgressIndicator(color: AppTheme.primaryOrange),
        ),
      );
    }
    final (icon, text, label, action) = all == null
        ? (
            Icons.wifi_off_rounded,
            'Buddies could not be loaded.',
            'Try again',
            () => _load(force: true),
          )
        : all.isEmpty
            ? (
                Icons.groups_rounded,
                'No buddies are available yet. Please check again soon.',
                'Check again',
                () => _load(force: true),
              )
            : (
                Icons.search_off_rounded,
                'No buddies match this city and language.',
                'Show all buddies',
                () {
                  _search.city = null;
                  _search.languages.toList().forEach(_search.toggleLanguage);
                },
              );
    return Container(
      padding: const EdgeInsets.fromLTRB(20, 24, 20, 12),
      decoration: _box(),
      child: Column(
        children: [
          Icon(icon, color: AppTheme.primaryOrange, size: 32),
          const SizedBox(height: 10),
          Text(
            text,
            textAlign: TextAlign.center,
            style: AppTypography.bodySmall(color: AppTheme.slateText),
          ),
          TextButton(
            onPressed: action,
            child: Text(
              label,
              style: AppTypography.button(color: AppTheme.primaryOrange),
            ),
          ),
        ],
      ),
    );
  }
}

class _HeadingButton extends StatelessWidget {
  const _HeadingButton(this.text, this.icon, this.onTap);

  final String text;
  final IconData icon;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => TextButton.icon(
        onPressed: onTap,
        icon: Icon(icon, color: AppTheme.primaryOrange, size: 17),
        label: Text(
          text,
          style: AppTypography.button(color: AppTheme.primaryOrange),
        ),
      );
}

/// The six things to look for, two in a row.
class _PreferenceGrid extends StatelessWidget {
  const _PreferenceGrid();

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: BuddySearch.instance,
        builder: (_, _) => _buildTiles(),
      );

  Widget _buildTiles() {
    const all = BuddyPreference.values;
    return Column(
      children: [
        for (var i = 0; i < all.length; i += 2)
          Padding(
            padding: EdgeInsets.only(top: i == 0 ? 0 : 10),
            child: IntrinsicHeight(
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Expanded(child: _tile(all[i])),
                  const SizedBox(width: 10),
                  Expanded(child: _tile(all[i + 1])),
                ],
              ),
            ),
          ),
      ],
    );
  }

  Widget _tile(BuddyPreference preference) {
    final selected = BuddySearch.instance.preferences.contains(preference);
    return Semantics(
      button: true,
      selected: selected,
      child: GestureDetector(
        onTap: () => BuddySearch.instance.togglePreference(preference),
        child: Container(
          constraints: const BoxConstraints(minHeight: 52),
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
          decoration: _box(selected: selected, radius: 14),
          child: Row(
            children: [
              Icon(_icons[preference], color: AppTheme.primaryOrange, size: 22),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  preference.label,
                  style: AppTypography.label(
                    color:
                        selected ? AppTheme.primaryOrange : AppTheme.darkNavy,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _BuddyRow extends StatelessWidget {
  const _BuddyRow(this.buddy, {required this.onOpen});

  final BuddyProfile buddy;
  final VoidCallback onOpen;

  @override
  Widget build(BuildContext context) {
    final search = BuddySearch.instance;
    final saved = search.isSaved(buddy);
    final chosen = search.chosen?.id == buddy.id;
    // The ones the traveller asked for come first.
    final interests = [
      ...buddy.interests.where(search.matches),
      ...buddy.interests.where((interest) => !search.matches(interest)),
    ];
    return GestureDetector(
      onTap: onOpen,
      child: Container(
        padding: const EdgeInsets.all(12),
        decoration: _box(selected: chosen),
        child: Row(
          children: [
            BuddyAvatar(buddy, size: 76, showTick: false),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Expanded(
                        child: Row(
                          children: [
                            Flexible(
                              child: Text(
                                buddy.name,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: AppTypography.itemTitle(),
                              ),
                            ),
                            const SizedBox(width: 4),
                            const Icon(
                              Icons.verified_rounded,
                              color: _tick,
                              size: 16,
                              semanticLabel: 'Verified',
                            ),
                          ],
                        ),
                      ),
                      Semantics(
                        button: true,
                        label: saved
                            ? 'Remove ${buddy.name} from saved'
                            : 'Save ${buddy.name}',
                        child: GestureDetector(
                          behavior: HitTestBehavior.opaque,
                          onTap: () => search.toggleSaved(buddy),
                          child: Padding(
                            padding: const EdgeInsets.fromLTRB(12, 4, 2, 8),
                            child: Icon(
                              saved
                                  ? Icons.favorite_rounded
                                  : Icons.favorite_border_rounded,
                              color: AppTheme.primaryRed,
                              size: 22,
                            ),
                          ),
                        ),
                      ),
                    ],
                  ),
                  if (buddy.rating case final rating?)
                    _detail(
                      Icons.star_rounded,
                      '${rating.toStringAsFixed(1)} (${buddy.reviewCount} '
                      'review${buddy.reviewCount == 1 ? '' : 's'})',
                    ),
                  if (buddy.city.isNotEmpty)
                    _detail(Icons.location_on_outlined, buddy.city),
                  if (buddy.languages.isNotEmpty)
                    _detail(Icons.translate_rounded, buddy.languages.join(', ')),
                  if (buddy.experience.isNotEmpty)
                    _detail(
                      Icons.workspace_premium_outlined,
                      buddy.experience,
                    ),
                  const SizedBox(height: 8),
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.end,
                    children: [
                      Expanded(
                        child: Wrap(
                          spacing: 5,
                          runSpacing: 5,
                          children: [
                            for (final interest
                                in interests.take(3))
                              _tag(interest, search.matches(interest)),
                          ],
                        ),
                      ),
                      const SizedBox(width: 8),
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 12,
                          vertical: 9,
                        ),
                        decoration: BoxDecoration(
                          gradient: AppTheme.primaryGradient,
                          borderRadius: BorderRadius.circular(12),
                        ),
                        child: Text(
                          chosen ? 'Chosen' : 'View Profile',
                          style: AppTypography.buttonSmall(color: Colors.white),
                        ),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _detail(IconData icon, String text) => Padding(
        padding: const EdgeInsets.only(bottom: 2),
        child: Row(
          children: [
            Icon(icon, color: AppTheme.slateText, size: 14),
            const SizedBox(width: 5),
            Expanded(
              child: Text(
                text,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: AppTypography.caption(color: AppTheme.slateText),
              ),
            ),
          ],
        ),
      );

  Widget _tag(String text, bool matches) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
        decoration: BoxDecoration(
          color: matches ? AppTheme.primaryOrange : AppTheme.iconBoxBg,
          borderRadius: BorderRadius.circular(8),
        ),
        child: Text(
          text,
          style: AppTypography.labelSmall(
            color: matches ? Colors.white : AppTheme.primaryOrange,
          ),
        ),
      );
}

/// One choice from a list. Closing it gives null.
class _OptionSheet<T> extends StatelessWidget {
  const _OptionSheet({
    required this.title,
    required this.options,
    required this.selected,
  });

  final String title;
  final Map<T, String> options;
  final T selected;

  @override
  Widget build(BuildContext context) => SafeArea(
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 12),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(title, style: AppTypography.sectionTitle()),
              const SizedBox(height: 8),
              for (final MapEntry(key: value, value: label) in options.entries)
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(label, style: AppTypography.input()),
                  trailing: value == selected
                      ? const Icon(
                          Icons.check_circle_rounded,
                          color: AppTheme.primaryOrange,
                        )
                      : null,
                  onTap: () => Navigator.pop(context, value),
                ),
            ],
          ),
        ),
      );
}

class _PreferencesSheet extends StatelessWidget {
  const _PreferencesSheet(this.languages);

  final List<String> languages;

  @override
  Widget build(BuildContext context) => SafeArea(
        child: ListenableBuilder(
          listenable: BuddySearch.instance,
          builder: (context, _) => SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text('What do you enjoy?', style: AppTypography.sectionTitle()),
                const SizedBox(height: 12),
                const _PreferenceGrid(),
                if (languages.isNotEmpty) ...[
                  const SizedBox(height: 22),
                  Text(
                    'Languages they speak',
                    style: AppTypography.sectionTitle(),
                  ),
                  const SizedBox(height: 10),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: [
                      for (final language in languages)
                        _LanguageChip(language),
                    ],
                  ),
                ],
                const SizedBox(height: 20),
                Row(
                  mainAxisAlignment: MainAxisAlignment.spaceBetween,
                  children: [
                    TextButton(
                      onPressed: BuddySearch.instance.clearPreferences,
                      child: Text(
                        'Clear all',
                        style: AppTypography.button(color: AppTheme.slateText),
                      ),
                    ),
                    TextButton(
                      onPressed: () => Navigator.pop(context),
                      child: Text(
                        'Done',
                        style:
                            AppTypography.button(color: AppTheme.primaryOrange),
                      ),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
      );
}

class _LanguageChip extends StatelessWidget {
  const _LanguageChip(this.language);

  final String language;

  @override
  Widget build(BuildContext context) {
    final selected = BuddySearch.instance.languages.contains(language);
    return Semantics(
      button: true,
      selected: selected,
      child: GestureDetector(
        onTap: () => BuddySearch.instance.toggleLanguage(language),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
          decoration: _box(selected: selected),
          child: Text(
            language,
            style: AppTypography.label(
              color: selected ? AppTheme.primaryOrange : AppTheme.darkNavy,
            ),
          ),
        ),
      ),
    );
  }
}
