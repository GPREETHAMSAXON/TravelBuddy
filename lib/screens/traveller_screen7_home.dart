import 'package:flutter/material.dart';

import '../api/api_error.dart';
import '../api/catalog_api.dart';
import '../l10n/app_locale.dart';
import '../models/traveller_registration_data.dart';
import '../services/app_update.dart';
import '../services/location.dart';
import '../session/session.dart';
import '../theme/app_theme.dart';
import '../widgets/catalog_widgets.dart';
import 'account_screen.dart';
import 'bookings/my_trips_screen.dart';
import 'bookings/notifications_screen.dart';
import 'discover/buddies_tab.dart';
import 'discover/cart_screen.dart';
import 'discover/partner_screens.dart';
import 'discover/place_screen.dart';
import 'discover/recommendations_screen.dart';
import 'discover/search_screen.dart';
import 'discover/wishlist_tab.dart';
import 'safety/sos_screen.dart';
import 'traveller_ai_assistant.dart';
import 'traveller_explore_map_screen.dart';
import 'traveller_plan_trip_screen.dart';
import 'traveller_reels_view.dart';
import '../web/responsive.dart';
import '../web/app_only_note.dart';

/// The traveller's home: one call (GET /v1/cities/{city}/home) fills the
/// banners, experiences, trending places and picks. Tabs: Home, Wishlist,
/// SOS (centre), Buddies, Profile.
class TravellerHomeScreen extends StatefulWidget {
  final TravellerRegistrationData data;
  const TravellerHomeScreen({super.key, required this.data});

  @override
  State<TravellerHomeScreen> createState() => _TravellerHomeScreenState();
}

class _TravellerHomeScreenState extends State<TravellerHomeScreen> {
  int _selectedNavIndex = 0;
  PageController? _bannerController;
  PageController get _featuredBannerController => _bannerController ??= PageController();
  int _currentBannerPage = 0;

  CityHome? _home;
  List<City> _cities = const [];
  bool _loading = true;
  String? _error;
  LatLng? _near;
  int _cartCount = 0;
  int _unread = 0;

  static const _shortcuts = [
    _CategoryItem('explore', Icons.explore_rounded, Color(0xFFFF5E36)),
    _CategoryItem('hotels', Icons.apartment_rounded, Color(0xFF3B82F6)),
    _CategoryItem('transport', Icons.directions_bus_rounded, Color(0xFF10B981)),
    _CategoryItem('car_rentals', Icons.vpn_key_rounded, Color(0xFF8B5CF6)),
    _CategoryItem('all', Icons.grid_view_rounded, Color(0xFFF59E0B)),
  ];

  @override
  void initState() {
    super.initState();
    _near = LocationService.last;
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      if (await LocationService.granted()) {
        final p = await LocationService.position();
        if (p != null && mounted) setState(() => _near = p);
      }
      if (!mounted) return;
      _load();
      SosScreen.resumeIfOpen(context);
      AppUpdate.checkAndPrompt(context);
    });
  }

  @override
  void dispose() {
    _bannerController?.dispose();
    super.dispose();
  }

  CatalogApi get _api => CatalogApi(Session.of(context).api);

  Future<void> _load() async {
    setState(() {
      _loading = _home == null;
      _error = null;
    });
    try {
      if (_cities.isEmpty) {
        _cities = await _api.cities();
        if (_cities.isNotEmpty && !_cities.any((c) => c.slug == CatalogApi.citySlug)) {
          CatalogApi.citySlug = _cities.first.slug;
        }
      }
      final home = await _api.home(CatalogApi.citySlug, near: _near);
      if (!mounted) return;
      setState(() {
        _home = home;
        _currentBannerPage = 0;
      });
      _refreshBadges();
      _api.refreshSavedIds().then((_) {
        if (mounted) setState(() {});
      }, onError: (_) {});
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _refreshBadges() async {
    final api = Session.of(context).api;
    try {
      final cart = await CatalogApi(api).cart();
      final unread = await NotificationsScreen.unreadCount(api);
      if (mounted) {
        setState(() {
          _cartCount = cart.items.length;
          _unread = unread;
        });
      }
    } on ApiException {
      // Badges are a nicety.
    }
  }

  Future<void> _useLocation() async {
    final p = await LocationService.current(context, why: 'To show how far places are from you. Your location is not saved.');
    if (p != null) {
      setState(() => _near = p);
      _load();
    }
  }

  void _pickCity() {
    showAppSheet<void>(
      context: context,
      backgroundColor: Colors.white,
      shape: const RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(24))),
      builder: (ctx) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          padding: const EdgeInsets.symmetric(vertical: 12),
          children: [
            Padding(
              padding: const EdgeInsets.all(16),
              child: Text('Choose a city', style: AppTheme.serif(fontSize: 18, fontWeight: FontWeight.bold)),
            ),
            for (final c in _cities)
              ListTile(
                leading: const Icon(Icons.location_city_rounded),
                title: Text(c.name),
                subtitle: Text(c.state),
                trailing: c.slug == CatalogApi.citySlug ? const Icon(Icons.check_rounded, color: AppTheme.primaryOrange) : null,
                onTap: () {
                  Navigator.pop(ctx);
                  if (c.slug != CatalogApi.citySlug) {
                    CatalogApi.citySlug = c.slug;
                    setState(() => _home = null);
                    _load();
                  }
                },
              ),
          ],
        ),
      ),
    );
  }

  void _push(Widget screen) {
    Navigator.of(context).push(MaterialPageRoute(builder: (_) => screen)).then((_) {
      if (mounted) _refreshBadges();
    });
  }

  void _onShortcut(int i) {
    switch (i) {
      case 0:
        _push(PlaceListScreen(title: tr('explore')));
      case 1:
        _push(const HotelsScreen());
      case 2:
        _push(const TransportScreen());
      case 3:
        _push(const RentalsScreen());
      default:
        _showCategories();
    }
  }

  void _showCategories() {
    final cats = _home?.categories ?? const <PlaceCategory>[];
    showAppSheet<void>(
      context: context,
      backgroundColor: Colors.white,
      shape: const RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(24))),
      builder: (ctx) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          padding: const EdgeInsets.symmetric(vertical: 12),
          children: [
            Padding(
              padding: const EdgeInsets.all(16),
              child: Text('Categories', style: AppTheme.serif(fontSize: 18, fontWeight: FontWeight.bold)),
            ),
            ListTile(
              leading: const Icon(Icons.map_outlined),
              title: const Text('Multi-day experiences'),
              onTap: () {
                Navigator.pop(ctx);
                _push(const ExperienceListScreen());
              },
            ),
            for (final c in cats)
              ListTile(
                leading: const Icon(Icons.place_outlined),
                title: Text(c.name),
                onTap: () {
                  Navigator.pop(ctx);
                  _push(PlaceListScreen(title: c.name, category: c.slug));
                },
              ),
          ],
        ),
      ),
    );
  }

  void _onBottomNavTapped(int index) {
    if (index == 2) {
      _push(const SosScreen());
      return;
    }
    if (index == 4) {
      Navigator.of(context).push(MaterialPageRoute(builder: (_) => const AccountScreen()));
      return;
    }
    setState(() => _selectedNavIndex = index);
    if (index == 0) _refreshBadges();
  }

  Widget _iconButton({required IconData icon, required VoidCallback onTap, int badge = 0, Color color = const Color(0xFF2563EB)}) {
    return GestureDetector(
      onTap: onTap,
      child: Container(
        width: 44,
        height: 44,
        decoration: BoxDecoration(
          color: Colors.white,
          shape: BoxShape.circle,
          border: Border.all(color: const Color(0xFFEDE6DD)),
          boxShadow: [BoxShadow(color: Colors.black.withValues(alpha: 0.03), blurRadius: 8, offset: const Offset(0, 2))],
        ),
        child: Stack(
          alignment: Alignment.center,
          children: [
            Icon(icon, color: color, size: 20),
            if (badge > 0)
              Positioned(
                top: 5,
                right: 5,
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
                  constraints: const BoxConstraints(minWidth: 16),
                  decoration: BoxDecoration(color: AppTheme.primaryOrange, borderRadius: BorderRadius.circular(8)),
                  child: Text(badge > 9 ? '9+' : '$badge',
                      textAlign: TextAlign.center, style: AppTheme.sans(fontSize: 9, fontWeight: FontWeight.bold, color: Colors.white)),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _topBar() {
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 4),
      child: Row(
        children: [
          Expanded(
            child: GestureDetector(
              onTap: () => _push(const SearchScreen()),
              child: Container(
                height: 44,
                padding: const EdgeInsets.symmetric(horizontal: 12),
                decoration: BoxDecoration(
                  color: AppTheme.inputBg,
                  borderRadius: BorderRadius.circular(24),
                  border: Border.all(color: AppTheme.softBorder),
                ),
                child: Row(
                  children: [
                    const Icon(Icons.search_rounded, color: AppTheme.primaryOrange, size: 20),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(tr('search_destinations'),
                          overflow: TextOverflow.ellipsis, style: AppTheme.sans(fontSize: 13.5, color: AppTheme.slateText)),
                    ),
                  ],
                ),
              ),
            ),
          ),
          const SizedBox(width: 8),
          GestureDetector(
            onTap: () => _push(TravellerAiAssistantScreen(data: widget.data)),
            child: Container(
              height: 44,
              padding: const EdgeInsets.symmetric(horizontal: 12),
              decoration: BoxDecoration(gradient: AppTheme.primaryGradient, borderRadius: BorderRadius.circular(24)),
              child: Row(children: [
                const Icon(Icons.auto_awesome_rounded, color: Colors.white, size: 15),
                const SizedBox(width: 4),
                Text(tr('ask_ai'), style: AppTheme.sans(fontSize: 12.5, fontWeight: FontWeight.bold, color: Colors.white)),
              ]),
            ),
          ),
          const SizedBox(width: 8),
          _iconButton(icon: Icons.notifications_none_rounded, badge: _unread, onTap: () => _push(const NotificationsScreen())),
          const SizedBox(width: 8),
          _iconButton(icon: Icons.shopping_cart_outlined, badge: _cartCount, onTap: () => _push(const CartScreen())),
        ],
      ),
    );
  }

  Widget _cityRow() {
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 0, 12, 4),
      child: Row(
        children: [
          TextButton.icon(
            onPressed: _cities.length > 1 ? _pickCity : null,
            icon: const Icon(Icons.location_on_rounded, color: AppTheme.primaryOrange, size: 18),
            label: Text(
              _home?.city.name ?? 'Loading…',
              style: AppTheme.sans(fontSize: 14, fontWeight: FontWeight.bold, color: AppTheme.darkNavy),
            ),
          ),
          if (_cities.length > 1) const Icon(Icons.expand_more_rounded, size: 18, color: AppTheme.darkNavy),
          const Spacer(),
          if (_near == null)
            ActionChip(
              avatar: const Icon(Icons.my_location_rounded, size: 16),
              label: Text(tr('near_me')),
              onPressed: _useLocation,
            ),
          const SizedBox(width: 6),
          ActionChip(
            avatar: const Icon(Icons.luggage_rounded, size: 16),
            label: Text(tr('my_trips')),
            onPressed: () => _push(const MyTripsScreen()),
          ),
        ],
      ),
    );
  }

  /// Reels, the Explore map and plan-a-trip: content from the content admin
  /// panel, booked and saved through this backend (see ContentBridge).
  Widget _contentRow() {
    Widget tile(String label, IconData icon, List<Color> colors, VoidCallback onTap) => Expanded(
          child: GestureDetector(
            onTap: onTap,
            child: Container(
              height: 64,
              margin: const EdgeInsets.symmetric(horizontal: 4),
              padding: const EdgeInsets.symmetric(horizontal: 10),
              decoration: BoxDecoration(
                gradient: LinearGradient(colors: colors, begin: Alignment.topLeft, end: Alignment.bottomRight),
                borderRadius: BorderRadius.circular(18),
              ),
              child: Row(
                children: [
                  Icon(icon, color: Colors.white, size: 22),
                  const SizedBox(width: 6),
                  Expanded(
                    child: Text(label,
                        maxLines: 2,
                        style: AppTheme.sans(fontSize: 12.5, fontWeight: FontWeight.w600, color: Colors.white, height: 1.15)),
                  ),
                ],
              ),
            ),
          ),
        );
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 4, 12, 4),
      child: Row(
        children: [
          tile(tr('reels'), Icons.play_circle_fill_rounded, const [Color(0xFF1F1B18), Color(0xFF4A3426)], _openReels),
          tile(tr('explore_map'), Icons.map_rounded, const [Color(0xFF0EA5E9), Color(0xFF2563EB)],
              () => _push(const TravellerExploreMapScreen())),
          tile(tr('plan_trip'), Icons.event_note_rounded, const [Color(0xFFFF5E36), Color(0xFFE53935)],
              () => _push(TravellerPlanTripScreen(data: widget.data))),
        ],
      ),
    );
  }

  void _openReels() {
    _push(Builder(
      builder: (ctx) => Scaffold(
        backgroundColor: const Color(0xFF0C0A09),
        body: TravellerReelsView(onBackToHome: () => Navigator.of(ctx).pop()),
      ),
    ));
  }

  Widget _shortcutRow() {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          for (var i = 0; i < _shortcuts.length; i++)
            GestureDetector(
              onTap: () => _onShortcut(i),
              child: Column(
                children: [
                  Container(
                    width: 52,
                    height: 52,
                    decoration: BoxDecoration(
                      color: AppTheme.inputBg,
                      borderRadius: BorderRadius.circular(16),
                      border: Border.all(color: AppTheme.softBorder),
                    ),
                    child: Icon(_shortcuts[i].icon, color: _shortcuts[i].color, size: 24),
                  ),
                  const SizedBox(height: 6),
                  Text(tr(_shortcuts[i].label), style: AppTheme.sans(fontSize: 11.5, fontWeight: FontWeight.w500, color: AppTheme.slateText)),
                ],
              ),
            ),
        ],
      ),
    );
  }

  Widget _banner(Place p) {
    return GestureDetector(
      onTap: () => openPlace(context, p),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16),
        child: Container(
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(24),
            border: Border.all(color: const Color(0xFFEDD5B8), width: 1.2),
            boxShadow: [BoxShadow(color: const Color(0xFFDC9566).withValues(alpha: 0.16), blurRadius: 14, offset: const Offset(0, 6))],
          ),
          child: ClipRRect(
            borderRadius: BorderRadius.circular(23),
            child: Stack(
              children: [
                Positioned.fill(child: CatalogPhoto(p.image)),
                Positioned.fill(
                  child: Container(
                    decoration: const BoxDecoration(
                      gradient: LinearGradient(
                        begin: Alignment.centerLeft,
                        end: Alignment.centerRight,
                        stops: [0.0, 0.44, 0.72, 1.0],
                        colors: [Color(0xFFFFF0E4), Color(0xF2FFF0E4), Color(0x66FFF0E4), Colors.transparent],
                      ),
                    ),
                  ),
                ),
                Positioned(top: 10, right: 10, child: SaveHeart(placeId: p.id, size: 18)),
                Padding(
                  padding: const EdgeInsets.all(16),
                  child: SizedBox(
                    width: 210,
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            if (p.featuredTag.isNotEmpty || p.category.name.isNotEmpty)
                              Container(
                                padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 3.5),
                                decoration: BoxDecoration(
                                  color: const Color(0xFFFFECE0),
                                  borderRadius: BorderRadius.circular(7),
                                  border: Border.all(color: const Color(0xFFFFCCA8)),
                                ),
                                child: Text(
                                  (p.featuredTag.isNotEmpty ? p.featuredTag : p.category.name).toUpperCase(),
                                  style: AppTheme.sans(fontSize: 9, fontWeight: FontWeight.w700, color: AppTheme.primaryOrange, letterSpacing: 0.6),
                                ),
                              ),
                            const SizedBox(height: 6),
                            Text(p.name,
                                maxLines: 2,
                                style: AppTheme.serif(fontSize: 18, fontWeight: FontWeight.bold, color: AppTheme.darkNavy, height: 1.15)),
                            const SizedBox(height: 4),
                            Text(p.tagline,
                                maxLines: 2,
                                overflow: TextOverflow.ellipsis,
                                style: AppTheme.sans(fontSize: 11, color: const Color(0xFF6E5D52), fontWeight: FontWeight.w500)),
                            const SizedBox(height: 6),
                            Row(children: [
                              if (p.distanceLabel != null) ...[
                                const Icon(Icons.location_on_rounded, size: 13, color: AppTheme.primaryOrange),
                                const SizedBox(width: 3),
                                Text(p.distanceLabel!, style: AppTheme.sans(fontSize: 11, color: const Color(0xFF6E5D52))),
                                const SizedBox(width: 10),
                              ],
                              RatingLine(rating: p.rating, count: p.reviewCount),
                            ]),
                          ],
                        ),
                        Row(children: [
                          Container(
                            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
                            decoration: BoxDecoration(gradient: AppTheme.primaryGradient, borderRadius: BorderRadius.circular(20)),
                            child: Row(mainAxisSize: MainAxisSize.min, children: [
                              Text('Explore Now', style: AppTheme.sans(fontSize: 12, fontWeight: FontWeight.bold, color: Colors.white)),
                              const SizedBox(width: 4),
                              const Icon(Icons.arrow_forward_rounded, size: 13, color: Colors.white),
                            ]),
                          ),
                          if (p.priceFrom != null) ...[
                            const SizedBox(width: 8),
                            Flexible(
                              child: Text('from ${p.priceFrom!.label}',
                                  overflow: TextOverflow.ellipsis,
                                  style: AppTheme.sans(fontSize: 11, fontWeight: FontWeight.w700, color: AppTheme.darkNavy)),
                            ),
                          ],
                        ]),
                      ],
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _experienceCard(Experience e) {
    return GestureDetector(
      onTap: () => openExperience(context, e),
      child: Container(
        decoration: BoxDecoration(
          color: AppTheme.offWhite,
          borderRadius: BorderRadius.circular(18),
          border: Border.all(color: AppTheme.softBorder),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Stack(children: [
              ClipRRect(
                borderRadius: const BorderRadius.vertical(top: Radius.circular(17)),
                child: CatalogPhoto(e.image, height: 100, width: double.infinity, thumb: true),
              ),
              Positioned(top: 6, right: 6, child: SaveHeart(experienceId: e.id, size: 16)),
            ]),
            Padding(
              padding: const EdgeInsets.all(10),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(e.title, maxLines: 1, overflow: TextOverflow.ellipsis, style: AppTheme.serif(fontSize: 13.5, fontWeight: FontWeight.bold)),
                  const SizedBox(height: 3),
                  Text(e.subtitle, maxLines: 1, overflow: TextOverflow.ellipsis, style: AppTheme.sans(fontSize: 10.5, color: AppTheme.slateText)),
                  if (e.priceFrom != null) ...[
                    const SizedBox(height: 5),
                    Text('From ${e.priceFrom!.label}', style: AppTheme.sans(fontSize: 12, fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
                  ],
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _compactCard(Place p) {
    return GestureDetector(
      onTap: () => openPlace(context, p),
      child: Container(
        decoration: BoxDecoration(
          color: AppTheme.offWhite,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: AppTheme.softBorder),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            ClipRRect(
              borderRadius: const BorderRadius.vertical(top: Radius.circular(15)),
              child: CatalogPhoto(p.image, height: 60, width: double.infinity, thumb: true),
            ),
            Padding(
              padding: const EdgeInsets.all(6),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(p.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: AppTheme.serif(fontSize: 11, fontWeight: FontWeight.bold)),
                  Text(p.category.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: AppTheme.sans(fontSize: 8.5, color: AppTheme.slateText)),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _homeFeed() {
    final h = _home;
    if (_loading && h == null) return const Center(child: CircularProgressIndicator());
    if (h == null) return LoadError(message: _error ?? 'Could not load this city.', onRetry: _load);
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(parent: BouncingScrollPhysics()),
        padding: const EdgeInsets.only(bottom: 110),
        children: [
          _topBar(),
          _cityRow(),
          _shortcutRow(),
          _contentRow(),
          const SizedBox(height: 8),
          if (h.featured.isNotEmpty) ...[
            SizedBox(
              height: 224,
              child: PageView.builder(
                controller: _featuredBannerController,
                itemCount: h.featured.length,
                onPageChanged: (i) => setState(() => _currentBannerPage = i),
                itemBuilder: (context, i) => _banner(h.featured[i]),
              ),
            ),
            const SizedBox(height: 10),
            Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                for (var i = 0; i < h.featured.length; i++)
                  AnimatedContainer(
                    duration: const Duration(milliseconds: 250),
                    margin: const EdgeInsets.symmetric(horizontal: 3),
                    width: _currentBannerPage == i ? 18 : 6,
                    height: 6,
                    decoration: BoxDecoration(
                      color: _currentBannerPage == i ? AppTheme.primaryOrange : const Color(0xFFECCBBA),
                      borderRadius: BorderRadius.circular(3),
                    ),
                  ),
              ],
            ),
            const SizedBox(height: 16),
          ],
          if (h.experiences.isNotEmpty) ...[
            SectionHeader(tr('featured_experiences'), onSeeAll: () => _push(const ExperienceListScreen())),
            const SizedBox(height: 10),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Expanded(child: _experienceCard(h.experiences[0])),
                  const SizedBox(width: 12),
                  Expanded(child: h.experiences.length > 1 ? _experienceCard(h.experiences[1]) : const SizedBox.shrink()),
                ],
              ),
            ),
            const SizedBox(height: 20),
          ],
          if (h.trending.isNotEmpty) ...[
            SectionHeader(tr('trending_destinations'), onSeeAll: () => _push(const PlaceListScreen(title: 'Trending'))),
            const SizedBox(height: 10),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16),
              child: Row(
                children: [
                  for (var i = 0; i < 4; i++) ...[
                    if (i > 0) const SizedBox(width: 8),
                    Expanded(child: i < h.trending.length ? _compactCard(h.trending[i]) : const SizedBox.shrink()),
                  ],
                ],
              ),
            ),
            const SizedBox(height: 20),
          ],
          if (h.picks.isNotEmpty) ...[
            SectionHeader(
              h.picksReason == 'interests' ? tr('picked_for_you') : tr('popular_now'),
              icon: Icons.auto_awesome_rounded,
              onSeeAll: () => _push(const RecommendationsScreen()),
            ),
            const SizedBox(height: 4),
            for (final p in h.picks.take(4)) PlaceRow(place: p, onTap: () => openPlace(context, p)),
          ],
        ],
      ),
    );
  }

  /// The website on a big screen: the same tabs in an Instagram-style
  /// sidebar, the page in a centred column, and shortcuts on the right.
  Widget _wideLayout() => WebShell(
        background: const Color(0xFFFAEEE2),
        selected: _selectedNavIndex,
        onSelect: _onBottomNavTapped,
        items: [
          WebNavItem(icon: Icons.home_outlined, activeIcon: Icons.home_rounded, label: tr('home')),
          WebNavItem(icon: Icons.favorite_border_rounded, activeIcon: Icons.favorite_rounded, label: tr('wishlist')),
          const WebNavItem(icon: Icons.shield_outlined, activeIcon: Icons.shield_rounded, label: 'SOS', alert: true),
          WebNavItem(icon: Icons.people_outline_rounded, activeIcon: Icons.people_rounded, label: tr('buddies')),
          WebNavItem(icon: Icons.person_outline_rounded, activeIcon: Icons.person_rounded, label: tr('profile')),
        ],
        body: _tabs(),
        panel: _webPanel(),
      );

  Widget _webPanel() {
    Widget link(IconData icon, String label, VoidCallback onTap, {Color color = AppTheme.darkNavy}) => ListTile(
          dense: true,
          contentPadding: EdgeInsets.zero,
          leading: Icon(icon, color: color),
          title: Text(label, style: AppTheme.sans(fontSize: 14, fontWeight: FontWeight.w600, color: color)),
          onTap: onTap,
        );
    return ListView(
      padding: const EdgeInsets.only(top: 24, bottom: 24),
      children: [
        WebPanelCard(title: tr('plan_trip'), children: [
          link(Icons.luggage_rounded, tr('my_trips'), () => _push(const MyTripsScreen())),
          link(Icons.event_note_rounded, tr('plan_trip'), () => _push(TravellerPlanTripScreen(data: widget.data))),
          link(Icons.play_circle_fill_rounded, tr('reels'), _openReels),
          link(Icons.map_rounded, tr('explore_map'), () => _push(const TravellerExploreMapScreen())),
        ]),
        WebPanelCard(title: 'Safety', children: [
          link(Icons.shield_rounded, 'SOS', () => _onBottomNavTapped(2), color: const Color(0xFFE53935)),
        ]),
        const AppOnlyNote(
          margin: EdgeInsets.zero,
          message: 'Get SOS that keeps working in the background, trip reminders and more.',
        ),
      ],
    );
  }

  Widget _tabs() => IndexedStack(
          index: switch (_selectedNavIndex) { 1 => 1, 3 => 2, _ => 0 },
          children: [
            _homeFeed(),
            _selectedNavIndex == 1 ? const WishlistTab() : const SizedBox.shrink(),
            Column(
              children: [
                Padding(
                  padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
                  child: Row(children: [
                    Text(tr('buddies'), style: AppTheme.serif(fontSize: 22, fontWeight: FontWeight.bold)),
                    const Spacer(),
                    Text(_home?.city.name ?? '', style: AppTheme.sans(color: AppTheme.slateText)),
                  ]),
                ),
                const Expanded(child: BuddiesTab()),
              ],
            ),
          ],
        );

  @override
  Widget build(BuildContext context) {
    if (isWideWeb(context)) return WebFrame.wrap(context, WebPageLayout.full, Builder(builder: (_) => _wideLayout()));
    return Scaffold(
      backgroundColor: const Color(0xFFFAEEE2),
      extendBody: true,
      body: SafeArea(
        bottom: false,
        child: _tabs(),
      ),
      bottomNavigationBar: Container(
        color: Colors.transparent,
        padding: EdgeInsets.fromLTRB(
          16,
          0,
          16,
          MediaQuery.of(context).padding.bottom + 8,
        ),
        child: SizedBox(
          height: 64,
          child: Stack(
            clipBehavior: Clip.none,
            alignment: Alignment.center,
            children: [
              // 1. Curved Scooped Pill Background
              Positioned.fill(
                child: CustomPaint(
                  painter: _CurvedNotchedPillPainter(
                    backgroundColor: const Color(0xFFFBF4ED),
                    borderColor: const Color(0xFFEDD5B8),
                  ),
                ),
              ),

              // 2. Navigation Items Row
              Positioned.fill(
                child: Row(
                  children: [
                    Expanded(
                      child: _buildNavItem(
                        index: 0,
                        icon: Icons.home_outlined,
                        activeIcon: Icons.home_rounded,
                        label: tr('home'),
                      ),
                    ),
                    Expanded(
                      child: _buildNavItem(
                        index: 1,
                        icon: Icons.favorite_border_rounded,
                        activeIcon: Icons.favorite_rounded,
                        label: tr('wishlist'),
                      ),
                    ),

                    // Center gap for circular button
                    const SizedBox(width: 58),

                    Expanded(
                      child: _buildNavItem(
                        index: 3,
                        icon: Icons.people_outline_rounded,
                        activeIcon: Icons.people_rounded,
                        label: tr('buddies'),
                      ),
                    ),
                    Expanded(
                      child: _buildNavItem(
                        index: 4,
                        icon: Icons.person_outline_rounded,
                        activeIcon: Icons.person_rounded,
                        label: tr('profile'),
                      ),
                    ),
                  ],
                ),
              ),

              // 3. Central Emergency / Safety Button with Shield & Exclamation
              Positioned(
                top: -14,
                child: GestureDetector(
                  onTap: () => _onBottomNavTapped(2),
                  child: Container(
                    width: 56,
                    height: 56,
                    decoration: BoxDecoration(
                      gradient: const LinearGradient(
                        colors: [Color(0xFFFF5E36), Color(0xFFE53935)],
                        begin: Alignment.topCenter,
                        end: Alignment.bottomCenter,
                      ),
                      shape: BoxShape.circle,
                      boxShadow: [
                        BoxShadow(
                          color: const Color(0xFFE53935).withValues(alpha: 0.38),
                          blurRadius: 10,
                          offset: const Offset(0, 4),
                        ),
                      ],
                    ),
                    child: Center(
                      child: Stack(
                        alignment: Alignment.center,
                        children: [
                          const Icon(
                            Icons.shield_rounded,
                            color: Colors.white,
                            size: 28,
                          ),
                          Padding(
                            padding: const EdgeInsets.only(bottom: 2),
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                Container(
                                  width: 3.2,
                                  height: 8.5,
                                  decoration: BoxDecoration(
                                    color: const Color(0xFFE53935),
                                    borderRadius: BorderRadius.circular(1.5),
                                  ),
                                ),
                                const SizedBox(height: 2),
                                Container(
                                  width: 3.2,
                                  height: 3.2,
                                  decoration: const BoxDecoration(
                                    color: Color(0xFFE53935),
                                    shape: BoxShape.circle,
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }


  Widget _buildNavItem({
    required int index,
    required IconData icon,
    required IconData activeIcon,
    required String label,
  }) {
    final isSelected = _selectedNavIndex == index;
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: () => _onBottomNavTapped(index),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        mainAxisAlignment: MainAxisAlignment.center,
        children: [
          Icon(
            isSelected ? activeIcon : icon,
            color: isSelected ? AppTheme.darkNavy : AppTheme.slateText,
            size: 22,
          ),
          const SizedBox(height: 3),
          Text(
            label,
            style: AppTheme.sans(
              fontSize: 10.5,
              fontWeight: isSelected ? FontWeight.w700 : FontWeight.w500,
              color: isSelected ? AppTheme.darkNavy : AppTheme.slateText,
            ),
          ),
          const SizedBox(height: 2),
          Container(
            width: 4,
            height: 4,
            decoration: BoxDecoration(
              color: isSelected ? AppTheme.primaryOrange : Colors.transparent,
              shape: BoxShape.circle,
            ),
          ),
        ],
      ),
    );
  }

}

class _CategoryItem {
  final String label;
  final IconData icon;
  final Color color;
  const _CategoryItem(this.label, this.icon, this.color);
}

class _CurvedNotchedPillPainter extends CustomPainter {
  final Color backgroundColor;
  final Color borderColor;

  const _CurvedNotchedPillPainter({
    required this.backgroundColor,
    required this.borderColor,
  });

  @override
  void paint(Canvas canvas, Size size) {
    final w = size.width;
    final h = size.height;
    final r = h / 2; // Pill radius
    final cx = w / 2;

    const double notchRadius = 32.0;
    const double s = 14.0; // Curve transition width

    final path = Path();
    // Start at top edge after left rounded end
    path.moveTo(r, 0);

    // Line to start of scoop
    path.lineTo(cx - notchRadius - s, 0);

    // Smooth entry into scoop down to center point
    path.cubicTo(
      cx - notchRadius - 4, 0,
      cx - notchRadius + 2, 25,
      cx, 25,
    );

    // Smooth exit from scoop back to top line
    path.cubicTo(
      cx + notchRadius - 2, 25,
      cx + notchRadius + 4, 0,
      cx + notchRadius + s, 0,
    );

    // Line to top-right corner
    path.lineTo(w - r, 0);

    // Right rounded cap (180 deg)
    path.arcToPoint(
      Offset(w - r, h),
      radius: Radius.circular(r),
      clockwise: true,
    );

    // Bottom straight line
    path.lineTo(r, h);

    // Left rounded cap (180 deg)
    path.arcToPoint(
      Offset(r, 0),
      radius: Radius.circular(r),
      clockwise: true,
    );

    path.close();

    // Soft drop shadow
    canvas.drawShadow(
      path,
      const Color(0xFFDC9566).withValues(alpha: 0.18),
      12,
      false,
    );

    // Fill background
    final fillPaint = Paint()
      ..color = backgroundColor
      ..style = PaintingStyle.fill;
    canvas.drawPath(path, fillPaint);

    // Stroke border
    final strokePaint = Paint()
      ..color = borderColor
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.0;
    canvas.drawPath(path, strokePaint);
  }

  @override
  bool shouldRepaint(covariant _CurvedNotchedPillPainter oldDelegate) =>
      oldDelegate.backgroundColor != backgroundColor ||
      oldDelegate.borderColor != borderColor;
}

