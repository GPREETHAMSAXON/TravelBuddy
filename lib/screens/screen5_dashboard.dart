import 'dart:async';

import 'package:flutter/material.dart';

import '../api/api_error.dart';
import '../api/buddy_api.dart';
import '../api/money.dart';
import '../api/profile_api.dart';
import '../api/reference.dart';
import '../l10n/app_locale.dart';
import '../services/live.dart';
import '../session/landing.dart';
import '../session/session.dart';
import '../theme/app_theme.dart';
import '../widgets/avatar_picker.dart';
import '../widgets/catalog_widgets.dart';
import 'account_screen.dart';
import 'bookings/chat_screen.dart';
import 'bookings/notifications_screen.dart';
import 'buddy/availability_screen.dart';
import 'buddy/bank_details_screen.dart';
import 'buddy/earnings_screen.dart';
import 'emergency_contacts_screen.dart';
import 'screen2_identity.dart';
import 'screen3_personal_details.dart';
import 'screen_bookings.dart';
import '../web/responsive.dart';
import '../web/app_only_note.dart';

/// The buddy's app: Home (summary from GET /v1/buddies/me/dashboard),
/// Bookings (requests, upcoming, past), Messages and Profile.
class Screen5BuddyDashboard extends StatefulWidget {
  const Screen5BuddyDashboard({super.key, this.initialTab = 0});
  final int initialTab;

  @override
  State<Screen5BuddyDashboard> createState() => _Screen5BuddyDashboardState();
}

class _Screen5BuddyDashboardState extends State<Screen5BuddyDashboard> {
  late int _tab = widget.initialTab;
  BuddyDashboard? _dash;
  String? _error;
  int _unread = 0;
  Key _profileKey = UniqueKey();
  StreamSubscription<LiveEvent>? _live;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
    _live = LiveUpdates.instance.events.listen((e) {
      if (e.type == 'booking.updated' || e.type == 'notification') _load();
    });
  }

  @override
  void dispose() {
    _live?.cancel();
    super.dispose();
  }

  Future<void> _load() async {
    final api = Session.of(context).api;
    try {
      final d = await BuddyApi(api).dashboard();
      final unread = await NotificationsScreen.unreadCount(api);
      if (mounted) {
        setState(() {
          _dash = d;
          _unread = unread;
          _error = null;
        });
      }
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    }
  }

  Future<void> _push(Widget screen) async {
    await Navigator.of(context).push(MaterialPageRoute(builder: (_) => screen));
    _load();
  }

  void _notifications() => _push(const NotificationsScreen());

  Future<void> _editRate(Money? current) async {
    final c = TextEditingController(text: current == null ? '' : '${current.amountMinor ~/ 100}');
    final rupees = await showDialog<int>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Hourly rate'),
        content: TextField(
          controller: c,
          autofocus: true,
          keyboardType: TextInputType.number,
          decoration: const InputDecoration(prefixText: '₹ ', helperText: 'Between ₹50 and ₹5,000 per hour'),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('Cancel')),
          FilledButton(
            onPressed: () {
              final v = int.tryParse(c.text.trim());
              if (v != null && v >= 50 && v <= 5000) Navigator.pop(ctx, v);
            },
            child: const Text('Save'),
          ),
        ],
      ),
    );
    if (rupees == null || !mounted) return;
    final messenger = ScaffoldMessenger.of(context);
    try {
      await ProfileApi(Session.of(context).api).putBuddyRate(rupees);
      messenger.showSnackBar(const SnackBar(content: Text('Rate updated')));
      setState(() => _profileKey = UniqueKey());
      _load();
    } on ApiException catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(e.message)));
    }
  }

  // ------------------------------------------------------------------ home

  Widget _homeTab() {
    final d = _dash;
    final name = Session.of(context).user?.displayName.split(' ').first ?? '';
    if (d == null) {
      return _error == null ? const Center(child: CircularProgressIndicator()) : LoadError(message: _error!, onRetry: _load);
    }
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 32),
        children: [
          Row(children: [
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Text('Hello, $name', style: AppTheme.serif(fontSize: 24, fontWeight: FontWeight.bold)),
                Text(d.verified ? 'Verified buddy' : 'Not verified yet', style: AppTheme.sans(color: d.verified ? AppTheme.successGreen : AppTheme.slateText)),
              ]),
            ),
            IconButton(
              onPressed: _notifications,
              icon: Badge(isLabelVisible: _unread > 0, label: Text('$_unread'), child: const Icon(Icons.notifications_none_rounded)),
            ),
          ]),
          const SizedBox(height: 14),
          if (!d.verified)
            _banner(
              icon: Icons.verified_user_outlined,
              title: 'Verify your identity',
              body: 'Travellers can only find and book verified buddies.',
              onTap: () => _push(const Screen2IdentityVerification()),
            )
          else if (!d.hasPayoutAccount)
            _banner(
              icon: Icons.account_balance_outlined,
              title: 'Add your bank account',
              body: 'So we can pay you after each trip.',
              onTap: () => _push(const BankDetailsScreen()),
            ),
          if (d.hourlyRate == null)
            _banner(icon: Icons.currency_rupee_rounded, title: 'Set your hourly rate', body: 'Travellers see it on your profile.', onTap: () => _editRate(null)),
          GestureDetector(
            onTap: () => _push(const EarningsScreen()),
            child: Container(
              padding: const EdgeInsets.all(18),
              decoration: BoxDecoration(gradient: AppTheme.primaryGradient, borderRadius: BorderRadius.circular(20)),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Row(children: [
                  Text('This month', style: AppTheme.sans(fontSize: 12, color: Colors.white70)),
                  const Spacer(),
                  const Icon(Icons.chevron_right_rounded, color: Colors.white),
                ]),
                Text(d.thisMonth.label, style: AppTheme.sans(fontSize: 28, fontWeight: FontWeight.bold, color: Colors.white)),
                const SizedBox(height: 8),
                Row(children: [
                  Expanded(child: Text('On hold ${d.onHold.label}', style: AppTheme.sans(fontSize: 12, color: Colors.white))),
                  Text('Lifetime ${d.totalEarnings.label}', style: AppTheme.sans(fontSize: 12, color: Colors.white)),
                ]),
              ]),
            ),
          ),
          const SizedBox(height: 14),
          Row(children: [
            _stat('${d.pendingRequests}', 'New requests', () => setState(() => _tab = 1), highlight: d.pendingRequests > 0),
            _stat('${d.upcomingTrips}', 'Upcoming', () => setState(() => _tab = 1)),
            _stat('${d.completedTrips}', 'Completed', () => setState(() => _tab = 1)),
            _stat(d.rating == null ? '–' : d.rating!.toStringAsFixed(1), d.reviewCount == 0 ? 'No reviews' : '${d.reviewCount} reviews', null),
          ]),
          const SizedBox(height: 18),
          Text('Quick actions', style: AppTheme.serif(fontSize: 17, fontWeight: FontWeight.bold)),
          const SizedBox(height: 8),
          GridView.count(
            crossAxisCount: 3,
            shrinkWrap: true,
            physics: const NeverScrollableScrollPhysics(),
            mainAxisSpacing: 10,
            crossAxisSpacing: 10,
            children: [
              _action(Icons.inbox_rounded, 'Requests', () => setState(() => _tab = 1)),
              _action(Icons.schedule_rounded, 'My hours', () => _push(const AvailabilityScreen())),
              _action(Icons.currency_rupee_rounded, d.hourlyRate == null ? 'Set rate' : '${d.hourlyRate!.label}/hr', () => _editRate(d.hourlyRate)),
              _action(Icons.account_balance_wallet_outlined, 'Earnings', () => _push(const EarningsScreen())),
              _action(Icons.account_balance_outlined, 'Bank details', () => _push(const BankDetailsScreen())),
              _action(Icons.forum_outlined, 'Messages', () => setState(() => _tab = 2)),
            ],
          ),
        ],
      ),
    );
  }

  Widget _banner({required IconData icon, required String title, required String body, required VoidCallback onTap}) => Card(
        color: const Color(0xFFFFF7ED),
        margin: const EdgeInsets.only(bottom: 12),
        child: ListTile(
          leading: Icon(icon, color: AppTheme.primaryOrange),
          title: Text(title, style: AppTheme.sans(fontWeight: FontWeight.w800)),
          subtitle: Text(body),
          trailing: const Icon(Icons.chevron_right_rounded),
          onTap: onTap,
        ),
      );

  Widget _stat(String value, String label, VoidCallback? onTap, {bool highlight = false}) => Expanded(
        child: GestureDetector(
          onTap: onTap,
          child: Container(
            margin: const EdgeInsets.symmetric(horizontal: 3),
            padding: const EdgeInsets.symmetric(vertical: 12),
            decoration: BoxDecoration(
              color: highlight ? const Color(0xFFFFEDE5) : Colors.white,
              borderRadius: BorderRadius.circular(14),
              border: Border.all(color: highlight ? AppTheme.primaryOrange : AppTheme.softBorder),
            ),
            child: Column(children: [
              Text(value, style: AppTheme.serif(fontSize: 20, fontWeight: FontWeight.bold)),
              Text(label, textAlign: TextAlign.center, style: AppTheme.sans(fontSize: 10.5, color: AppTheme.slateText)),
            ]),
          ),
        ),
      );

  Widget _action(IconData icon, String label, VoidCallback onTap) => InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(16),
        child: Container(
          decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(16), border: Border.all(color: AppTheme.softBorder)),
          child: Column(mainAxisAlignment: MainAxisAlignment.center, children: [
            Icon(icon, color: AppTheme.primaryOrange, size: 26),
            const SizedBox(height: 6),
            Text(label, textAlign: TextAlign.center, style: AppTheme.sans(fontSize: 12, fontWeight: FontWeight.w600)),
          ]),
        ),
      );

  // ------------------------------------------------------------------ profile

  Widget _profileTab() {
    final s = Session.of(context);
    final user = s.user;
    return Loader<(Map<String, dynamic>, Reference)>(
      key: _profileKey,
      load: () async {
        final r = await Future.wait([ProfileApi(s.api).buddy(), Reference.load(s.api)]);
        return (r[0] as Map<String, dynamic>, r[1] as Reference);
      },
      builder: (context, data, reload) {
        final (p, ref) = data;
        List<String> strs(Object? o) => [for (final x in (o as List?) ?? const []) x.toString()];
        final rate = Money.fromJson(p['hourlyRate']);
        final completeness = (p['completeness'] as Map?)?['percent'] as num?;
        final city = (p['city'] as Map?)?['name'] as String?;
        Widget chips(List<String> items) => Wrap(spacing: 6, runSpacing: 6, children: [
              for (final i in items) Chip(label: Text(i), visualDensity: VisualDensity.compact),
            ]);
        return RefreshIndicator(
          onRefresh: reload,
          child: ListView(
            padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
            children: [
              Center(child: AvatarPicker(initialUrl: (p['avatar'] as Map?)?['large'] as String?)),
              const SizedBox(height: 10),
              Text(user?.displayName ?? '', textAlign: TextAlign.center, style: AppTheme.serif(fontSize: 22, fontWeight: FontWeight.bold)),
              Text(
                [?city, if (rate != null) '${rate.label}/hr'].join(' · '),
                textAlign: TextAlign.center,
                style: AppTheme.sans(color: AppTheme.slateText),
              ),
              if (completeness != null && completeness < 100) ...[
                const SizedBox(height: 12),
                LinearProgressIndicator(value: completeness / 100),
                const SizedBox(height: 4),
                Text('Profile ${completeness.toInt()}% complete', textAlign: TextAlign.center, style: AppTheme.sans(fontSize: 12)),
              ],
              const SizedBox(height: 16),
              if ((p['about'] as String? ?? '').isNotEmpty) ...[
                Text('About', style: AppTheme.sans(fontWeight: FontWeight.w800)),
                Text(p['about'] as String, style: AppTheme.sans(height: 1.4)),
                const SizedBox(height: 12),
              ],
              if (strs(p['languages']).isNotEmpty) ...[
                Text('Languages', style: AppTheme.sans(fontWeight: FontWeight.w800)),
                chips(ref.labels('languages', strs(p['languages']))),
                const SizedBox(height: 8),
              ],
              if (strs(p['interests']).isNotEmpty) ...[
                Text('Interests', style: AppTheme.sans(fontWeight: FontWeight.w800)),
                chips([for (final i in strs(p['interests'])) ref.label('interests', i) ?? i]),
                const SizedBox(height: 8),
              ],
              if (strs(p['areas']).isNotEmpty) ...[
                Text('Areas', style: AppTheme.sans(fontWeight: FontWeight.w800)),
                chips(strs(p['areas'])),
              ],
              const Divider(height: 32),
              ListTile(
                leading: const Icon(Icons.edit_outlined),
                title: const Text('Edit my details'),
                onTap: () async {
                  await Navigator.of(context).push(MaterialPageRoute(builder: (_) => const Screen3PersonalDetails()));
                  setState(() => _profileKey = UniqueKey());
                },
              ),
              ListTile(leading: const Icon(Icons.schedule_rounded), title: const Text('My hours'), onTap: () => _push(const AvailabilityScreen())),
              ListTile(leading: const Icon(Icons.currency_rupee_rounded), title: const Text('Hourly rate'), onTap: () => _editRate(rate)),
              ListTile(leading: const Icon(Icons.verified_user_outlined), title: const Text('Identity verification'), onTap: () => _push(const Screen2IdentityVerification())),
              ListTile(leading: const Icon(Icons.account_balance_outlined), title: const Text('Bank details'), onTap: () => _push(const BankDetailsScreen())),
              ListTile(leading: const Icon(Icons.contact_emergency_outlined), title: const Text('Emergency contacts'), onTap: () => _push(const EmergencyContactsScreen())),
              ListTile(leading: const Icon(Icons.manage_accounts_outlined), title: const Text('Account settings'), onTap: () => _push(const AccountScreen())),
              if (user?.isTraveller ?? false)
                ListTile(
                  leading: const Icon(Icons.travel_explore_rounded),
                  title: const Text('Switch to traveller'),
                  onTap: () => goToLanding(context, preferRole: 'traveller'),
                ),
            ],
          ),
        );
      },
    );
  }

  void _selectTab(int i) {
    setState(() => _tab = i);
    if (i == 0) _load();
  }

  Widget _tabs() => IndexedStack(
        index: _tab,
        children: [
          _homeTab(),
          _tab == 1 ? BookingsScreen(onNotificationTap: _notifications) : const SizedBox.shrink(),
          _tab == 2 ? const ConversationsScreen() : const SizedBox.shrink(),
          _tab == 3 ? _profileTab() : const SizedBox.shrink(),
        ],
      );

  /// The website on a big screen: the same tabs in a sidebar, the page in a
  /// centred column, and shortcuts on the right.
  Widget _wideLayout(int pending) {
    Widget link(IconData icon, String label, VoidCallback onTap) => ListTile(
          dense: true,
          contentPadding: EdgeInsets.zero,
          leading: Icon(icon, color: AppTheme.darkNavy),
          title: Text(label, style: AppTheme.sans(fontSize: 14, fontWeight: FontWeight.w600, color: AppTheme.darkNavy)),
          onTap: onTap,
        );
    return WebShell(
      background: AppTheme.creamBg,
      selected: _tab,
      onSelect: _selectTab,
      items: [
        WebNavItem(icon: Icons.home_outlined, activeIcon: Icons.home_rounded, label: tr('home')),
        WebNavItem(icon: Icons.event_note_outlined, activeIcon: Icons.event_note_rounded, label: tr('bookings'), badge: pending),
        WebNavItem(icon: Icons.forum_outlined, activeIcon: Icons.forum_rounded, label: tr('messages')),
        WebNavItem(icon: Icons.person_outline_rounded, activeIcon: Icons.person_rounded, label: tr('profile')),
      ],
      body: _tabs(),
      panel: ListView(
        padding: const EdgeInsets.symmetric(vertical: 24),
        children: [
          WebPanelCard(title: 'Your work', children: [
            link(Icons.schedule_rounded, 'My hours', () => _push(const AvailabilityScreen())),
            link(Icons.account_balance_wallet_outlined, 'Earnings', () => _push(const EarningsScreen())),
            link(Icons.account_balance_outlined, 'Bank details', () => _push(const BankDetailsScreen())),
          ]),
          const AppOnlyNote(
            margin: EdgeInsets.zero,
            message: 'Get new trip requests as notifications and chat on the go.',
          ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final pending = _dash?.pendingRequests ?? 0;
    if (isWideWeb(context)) return WebFrame.wrap(context, WebPageLayout.full, Builder(builder: (_) => _wideLayout(pending)));
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      body: SafeArea(child: _tabs()),
      bottomNavigationBar: NavigationBar(
        selectedIndex: _tab,
        onDestinationSelected: _selectTab,
        destinations: [
          NavigationDestination(icon: const Icon(Icons.home_outlined), selectedIcon: const Icon(Icons.home_rounded), label: tr('home')),
          NavigationDestination(
            icon: Badge(isLabelVisible: pending > 0, label: Text('$pending'), child: const Icon(Icons.event_note_outlined)),
            selectedIcon: const Icon(Icons.event_note_rounded),
            label: tr('bookings'),
          ),
          NavigationDestination(icon: const Icon(Icons.forum_outlined), selectedIcon: const Icon(Icons.forum_rounded), label: tr('messages')),
          NavigationDestination(icon: const Icon(Icons.person_outline_rounded), selectedIcon: const Icon(Icons.person_rounded), label: tr('profile')),
        ],
      ),
    );
  }
}
