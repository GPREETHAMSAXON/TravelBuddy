import 'package:cached_network_image/cached_network_image.dart';
import 'package:flutter/material.dart';

import '../models/buddy_account.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import 'buddy_home.dart';
import 'buddy_profile_form_screen.dart';
import 'screen2_identity.dart';
import 'screen_bookings.dart';

class Screen5BuddyDashboard extends StatefulWidget {
  const Screen5BuddyDashboard({super.key, required this.account});

  final BuddyAccount account;

  @override
  State<Screen5BuddyDashboard> createState() => _Screen5BuddyDashboardState();
}

class _Screen5BuddyDashboardState extends State<Screen5BuddyDashboard> {
  int _currentTabIndex = 0;

  void _editProfile() => Navigator.of(context).push(
        MaterialPageRoute<void>(
          builder: (_) => BuddyProfileFormScreen(account: widget.account),
        ),
      );

  void _editIdentity() => Navigator.of(context).push(
        MaterialPageRoute<void>(
          builder: (_) => Screen2IdentityVerification(account: widget.account),
        ),
      );

  void _showNotificationsSheet() {
    showModalBottomSheet(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.white,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(24)),
      ),
      builder: (ctx) => Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                Text(
                  'Notifications',
                  style: AppTypography.sectionTitle(),
                ),
                GestureDetector(
                  onTap: () => Navigator.pop(ctx),
                  child: Container(
                    width: 32,
                    height: 32,
                    decoration: BoxDecoration(
                      color: const Color(0xFFFAF7F3),
                      shape: BoxShape.circle,
                      border: Border.all(color: const Color(0xFFE8E0D6)),
                    ),
                    child: const Icon(Icons.close_rounded, size: 18, color: AppTheme.slateText),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 16),
            _buildNotificationItem(
              title: 'Welcome to Travel Buddy Partner!',
              desc: 'Keep your profile up to date so travellers can find you.',
              time: 'Just now',
              icon: Icons.celebration_rounded,
            ),
            const SizedBox(height: 12),
            _buildNotificationItem(
              title: widget.account.statusTitle,
              desc: widget.account.statusText,
              time: 'Your profile',
              icon: Icons.assignment_ind_outlined,
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildNotificationItem({
    required String title,
    required String desc,
    required String time,
    required IconData icon,
  }) {
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: const Color(0xFFFAF7F3),
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: const Color(0xFFEFE8DF)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            width: 36,
            height: 36,
            decoration: BoxDecoration(
              color: AppTheme.iconBoxBg,
              borderRadius: BorderRadius.circular(10),
            ),
            child: Icon(icon, color: AppTheme.primaryOrange, size: 18),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title, style: AppTypography.itemTitle()),
                const SizedBox(height: 2),
                Text(desc, style: AppTypography.notification(color: AppTheme.slateText)),
                const SizedBox(height: 4),
                Text(time, style: AppTypography.labelSmall(color: AppTheme.lightSlate)),
              ],
            ),
          ),
        ],
      ),
    );
  }

  void _showEarningsSheet() {
    showModalBottomSheet(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.white,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(24)),
      ),
      builder: (ctx) => Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                Text('Earnings Overview', style: AppTypography.sectionTitle()),
                IconButton(icon: const Icon(Icons.close_rounded), onPressed: () => Navigator.pop(ctx)),
              ],
            ),
            const SizedBox(height: 16),
            Container(
              padding: const EdgeInsets.all(18),
              decoration: BoxDecoration(
                gradient: const LinearGradient(colors: [Color(0xFF00897B), Color(0xFF004D40)]),
                borderRadius: BorderRadius.circular(18),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('Total Earnings', style: AppTypography.bodySmall(
                    color: Colors.white70,
                  )),
                  const SizedBox(height: 4),
                  Text('₹18,450.00', style: AppTypography.priceLarge(color: Colors.white)),
                  const SizedBox(height: 12),
                  Row(
                    mainAxisAlignment: MainAxisAlignment.spaceBetween,
                    children: [
                      Text('Completed Tours: 12', style: AppTypography.caption(
                        color: Colors.white,
                      )),
                      Text('Next Payout: 10 Nov', style: AppTypography.caption(
                        color: Colors.white70,
                      )),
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

  void _showReviewsSheet() {
    showModalBottomSheet(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.white,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(24)),
      ),
      builder: (ctx) => Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                Text('Traveller Reviews', style: AppTypography.sectionTitle()),
                IconButton(icon: const Icon(Icons.close_rounded), onPressed: () => Navigator.pop(ctx)),
              ],
            ),
            const SizedBox(height: 16),
            Row(
              children: [
                Text('4.9', style: AppTypography.headingLarge(
                  color: AppTheme.primaryOrange,
                )),
                const SizedBox(width: 12),
                Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: List.generate(5, (_) => const Icon(Icons.star_rounded, color: Color(0xFFFFA000), size: 18)),
                    ),
                    const SizedBox(height: 2),
                    Text('Based on 18 traveller reviews', style: AppTypography.caption(
                      color: AppTheme.slateText,
                    )),
                  ],
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  void _showQuickActionsSheet(BuddyAccount data) {
    showModalBottomSheet(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.white,
      shape: const RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(24))),
      builder: (ctx) => Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text('All Quick Actions', style: AppTypography.sectionTitle()),
            const SizedBox(height: 16),
            ListTile(
              leading: const Icon(Icons.calendar_month_outlined, color: AppTheme.primaryOrange),
              title: Text('Set Weekly Availability', style: AppTypography.itemTitle()),
              onTap: () {
                Navigator.pop(ctx);
                _editProfile();
              },
            ),
            ListTile(
              leading: const Icon(Icons.location_on_outlined, color: AppTheme.primaryOrange),
              title: Text('Manage Covered Areas', style: AppTypography.itemTitle()),
              subtitle: Text(data.areas.isEmpty ? 'None added yet' : data.areas.join(', '), style: AppTypography.caption(
                color: AppTheme.slateText,
              )),
              onTap: () {
                Navigator.pop(ctx);
                _editProfile();
              },
            ),
            ListTile(
              leading: const Icon(Icons.translate_rounded, color: AppTheme.primaryOrange),
              title: Text('Languages Known', style: AppTypography.itemTitle()),
              subtitle: Text(data.languages.join(', '), style: AppTypography.caption(
                color: AppTheme.slateText,
              )),
              onTap: () {
                Navigator.pop(ctx);
                _editProfile();
              },
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final data = widget.account;

    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      body: SafeArea(
        bottom: false,
        child: Column(
          children: [
            // Top Bar (Shown for Home and Requests tabs; Bookings and Profile have specialized headers)
            if (_currentTabIndex == 0 || _currentTabIndex == 2)
              Padding(
                padding: const EdgeInsets.fromLTRB(20, 12, 20, 8),
              child: Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  // App Title / Logo
                  RichText(
                    text: TextSpan(
                      children: [
                        TextSpan(
                          text: 'Travel ',
                          style: AppTypography.headingMedium(
                            color: AppTheme.primaryOrange,
                          ),
                        ),
                        TextSpan(
                          text: 'Buddy',
                          style: AppTypography.headingMedium(color: AppTheme.darkNavy),
                        ),
                      ],
                    ),
                  ),

                  // Notification Bell with Badge
                  GestureDetector(
                    onTap: _showNotificationsSheet,
                    child: Container(
                      width: 40,
                      height: 40,
                      decoration: BoxDecoration(
                        color: Colors.white,
                        shape: BoxShape.circle,
                        boxShadow: [
                          BoxShadow(
                            color: Colors.black.withValues(alpha: 0.05),
                            blurRadius: 8,
                            offset: const Offset(0, 2),
                          ),
                        ],
                      ),
                      child: Stack(
                        alignment: Alignment.center,
                        children: [
                          const Icon(
                            Icons.notifications_none_rounded,
                            color: AppTheme.darkNavy,
                            size: 22,
                          ),
                          Positioned(
                            top: 10,
                            right: 11,
                            child: Container(
                              width: 7,
                              height: 7,
                              decoration: const BoxDecoration(
                                shape: BoxShape.circle,
                                color: AppTheme.primaryOrange,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ],
              ),
            ),

            // Tab Content
            Expanded(
              child: IndexedStack(
                index: _currentTabIndex,
                children: [
                  _buildHomeTab(data),
                  _buildBookingsTab(),
                  _buildRequestsTab(),
                  _buildProfileTab(data),
                ],
              ),
            ),

            // Bottom Navigation Bar
            _buildBottomNavBar(),
          ],
        ),
      ),
    );
  }

  Widget _buildHomeTab(BuddyAccount data) {
    return SingleChildScrollView(
      physics: const BouncingScrollPhysics(),
      padding: const EdgeInsets.symmetric(horizontal: 20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const SizedBox(height: 12),

          // Greeting Row (dynamic)
          Builder(
            builder: (context) {
              return RichText(
                text: TextSpan(
                  children: [
                    TextSpan(
                      text: 'Hello, ',
                      style: AppTypography.headingLarge(color: AppTheme.darkNavy),
                    ),
                    TextSpan(
                      text: '${data.firstName}!',
                      style: AppTypography.headingLarge(
                        color: AppTheme.primaryOrange,
                      ),
                    ),
                  ],
                ),
              );
            },
          ),
          const SizedBox(height: 3),

          Text(
            'Welcome to Travel Buddy Local Buddy Portal',
            style: AppTypography.bodySmall(color: AppTheme.slateText),
          ),
          const SizedBox(height: 6),

          // Subtle orange line
          Container(
            width: 38,
            height: 3,
            decoration: BoxDecoration(
              color: AppTheme.primaryOrange,
              borderRadius: BorderRadius.circular(2),
            ),
          ),
          const SizedBox(height: 16),

          // Whether travellers can see the profile
          Container(
            constraints: const BoxConstraints(minHeight: 168),
            decoration: BoxDecoration(
              color: Colors.white,
              borderRadius: BorderRadius.circular(22),
              border: Border.all(color: const Color(0xFFEFE8DF)),
              boxShadow: [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.04),
                  blurRadius: 10,
                  offset: const Offset(0, 3),
                ),
              ],
            ),
            child: ClipRRect(
              borderRadius: BorderRadius.circular(22),
              child: Stack(
                fit: StackFit.passthrough,
                children: [
                  // Beach image on right side
                  Positioned(
                    top: 0,
                    right: 0,
                    bottom: 0,
                    width: 140,
                    child: ShaderMask(
                      shaderCallback: (rect) {
                        return const LinearGradient(
                          begin: Alignment.centerLeft,
                          end: Alignment.centerRight,
                          colors: [Colors.transparent, Colors.black],
                          stops: [0.0, 0.4],
                        ).createShader(rect);
                      },
                      blendMode: BlendMode.dstIn,
                      child: Image.asset(
                        'assets/images/beach_card.png',
                        fit: BoxFit.cover,
                      ),
                    ),
                  ),

                  // Left Card Content
                  Padding(
                    padding: const EdgeInsets.all(16),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        Row(
                          children: [
                            Container(
                              width: 38,
                              height: 38,
                              decoration: BoxDecoration(
                                color: AppTheme.iconBoxBg,
                                borderRadius: BorderRadius.circular(10),
                              ),
                              child: const Icon(
                                Icons.verified_user_outlined,
                                color: AppTheme.iconOrange,
                                size: 20,
                              ),
                            ),
                            const SizedBox(width: 10),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    data.statusTitle,
                                    style: AppTypography.cardTitle(
                                      color: AppTheme.darkNavy,
                                      height: 1.15,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ],
                        ),
                        ConstrainedBox(
                          constraints: const BoxConstraints(maxWidth: 190),
                          child: Text(
                            data.statusText,
                            style: AppTypography.caption(
                              color: AppTheme.slateText,
                              height: 1.3,
                            ),
                          ),
                        ),
                        // Edit Profile button
                        GestureDetector(
                          onTap: _editProfile,
                          child: Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 14,
                              vertical: 8,
                            ),
                            decoration: BoxDecoration(
                              gradient: AppTheme.primaryGradient,
                              borderRadius: BorderRadius.circular(20),
                              boxShadow: [
                                BoxShadow(
                                  color: AppTheme.primaryOrange
                                      .withValues(alpha: 0.3),
                                  blurRadius: 6,
                                  offset: const Offset(0, 2),
                                ),
                              ],
                            ),
                            child: Row(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                Text(
                                  'Edit Profile',
                                  style: AppTypography.buttonSmall(color: Colors.white),
                                ),
                                const SizedBox(width: 8),
                                Container(
                                  width: 20,
                                  height: 20,
                                  decoration: const BoxDecoration(
                                    shape: BoxShape.circle,
                                    color: Colors.white,
                                  ),
                                  child: const Icon(
                                    Icons.arrow_forward_rounded,
                                    size: 13,
                                    color: AppTheme.primaryOrange,
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 18),

          // Dashboard 2x2 Cards Grid
          Row(
            children: [
              Expanded(
                child: GestureDetector(
                  onTap: () => setState(() => _currentTabIndex = 1),
                  child: _buildDashboardCard(
                    title: 'My Bookings',
                    subtitle: 'View and manage your bookings',
                    icon: Icons.calendar_today_outlined,
                    iconColor: const Color(0xFFE65100),
                    bgColor: const Color(0xFFFFF7F2),
                    borderColor: const Color(0xFFFDE8DD),
                  ),
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: GestureDetector(
                  onTap: () => setState(() => _currentTabIndex = 2),
                  child: _buildDashboardCard(
                    title: 'Guide Requests',
                    subtitle: 'New travel guide requests',
                    icon: Icons.location_on_rounded,
                    iconColor: const Color(0xFF0288D1),
                    bgColor: const Color(0xFFF2F8FD),
                    borderColor: const Color(0xFFDCEBFA),
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: GestureDetector(
                  onTap: _showEarningsSheet,
                  child: _buildDashboardCard(
                    title: 'Earnings',
                    subtitle: 'Track your income and payments',
                    icon: Icons.account_balance_wallet_outlined,
                    iconColor: const Color(0xFF00897B),
                    bgColor: const Color(0xFFF2FBF6),
                    borderColor: const Color(0xFFDCF4E8),
                  ),
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: GestureDetector(
                  onTap: _showReviewsSheet,
                  child: _buildDashboardCard(
                    title: 'Reviews',
                    subtitle: 'See feedback from travellers',
                    icon: Icons.star_outline_rounded,
                    iconColor: const Color(0xFFE65100),
                    bgColor: const Color(0xFFFAF4FC),
                    borderColor: const Color(0xFFF3E5F8),
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 22),

          // Quick Actions Header
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Text(
                'Quick Actions',
                style: AppTypography.sectionTitle(color: AppTheme.darkNavy),
              ),
              GestureDetector(
                onTap: () => _showQuickActionsSheet(data),
                child: Row(
                  children: [
                    Text(
                      'See All',
                      style: AppTypography.buttonSmall(color: AppTheme.primaryOrange),
                    ),
                    const Icon(
                      Icons.chevron_right_rounded,
                      size: 16,
                      color: AppTheme.primaryOrange,
                    ),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),

          // 5 Horizontal Quick Action Items
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            physics: const BouncingScrollPhysics(),
            child: Row(
              children: [
                _buildQuickActionItem(
                  icon: Icons.calendar_month_outlined,
                  label: 'Set\nAvailability',
                  iconColor: const Color(0xFFE65100),
                  onTap: _editProfile,
                ),
                _buildQuickActionItem(
                  icon: Icons.location_on_rounded,
                  label: 'My\nAreas',
                  iconColor: const Color(0xFFF57C00),
                  onTap: () => _showQuickActionsSheet(data),
                ),
                _buildQuickActionItem(
                  icon: Icons.translate_rounded,
                  label: 'Languages',
                  iconColor: const Color(0xFF0288D1),
                  onTap: () => _showQuickActionsSheet(data),
                ),
                _buildQuickActionItem(
                  icon: Icons.star_outline_rounded,
                  label: 'Interests',
                  iconColor: const Color(0xFFFFA000),
                  onTap: () => _showQuickActionsSheet(data),
                ),
                _buildQuickActionItem(
                  icon: Icons.description_outlined,
                  label: 'View\nProfile',
                  iconColor: const Color(0xFFD84315),
                  onTap: () => setState(() => _currentTabIndex = 3),
                ),
              ],
            ),
          ),
          const SizedBox(height: 22),

          // Recent Requests Header
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Text(
                'Recent Requests',
                style: AppTypography.sectionTitle(color: AppTheme.darkNavy),
              ),
              GestureDetector(
                onTap: () => setState(() => _currentTabIndex = 2),
                child: Row(
                  children: [
                    Text(
                      'View All',
                      style: AppTypography.buttonSmall(color: AppTheme.primaryOrange),
                    ),
                    const Icon(
                      Icons.chevron_right_rounded,
                      size: 16,
                      color: AppTheme.primaryOrange,
                    ),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),

          // Empty State Card
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 18),
            decoration: BoxDecoration(
              color: Colors.white,
              borderRadius: BorderRadius.circular(20),
              border: Border.all(color: const Color(0xFFEDE5DC)),
              boxShadow: [
                BoxShadow(
                  color: Colors.black.withValues(alpha: 0.02),
                  blurRadius: 8,
                  offset: const Offset(0, 2),
                ),
              ],
            ),
            child: Row(
              children: [
                Image.asset(
                  'assets/images/empty_requests_hq.png',
                  width: 44,
                  height: 48,
                  fit: BoxFit.contain,
                ),
                const SizedBox(width: 14),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        'No new requests yet',
                        style: AppTypography.itemTitle(color: AppTheme.darkNavy),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        'Requests from travellers will show here.',
                        style: AppTypography.caption(
                          color: AppTheme.slateText,
                          height: 1.3,
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 28),
        ],
      ),
    );
  }

  Widget _buildBookingsTab() {
    return BookingsScreen(
      onNotificationTap: _showNotificationsSheet,
    );
  }

  Widget _buildRequestsTab() {
    return ListView(
      padding: const EdgeInsets.all(20),
      physics: const BouncingScrollPhysics(),
      children: [
        Text('Guide Requests', style: AppTypography.headingMedium()),
        const SizedBox(height: 4),
        Text('Travellers interested in exploring with you', style: AppTypography.bodySmall(
          color: AppTheme.slateText,
        )),
        const SizedBox(height: 16),
        Container(
          padding: const EdgeInsets.all(16),
          decoration: BoxDecoration(
            color: Colors.white,
            borderRadius: BorderRadius.circular(18),
            border: Border.all(color: const Color(0xFFEDE5DC)),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  const CircleAvatar(
                    backgroundColor: Color(0xFFE2E8F0),
                    child: Icon(Icons.person, color: AppTheme.darkNavy),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text('Rahul & Sneha (Mumbai)', style: AppTypography.itemTitle()),
                        Text('Looking for Simhachalam temple guide', style: AppTypography.caption(
                          color: AppTheme.slateText,
                        )),
                      ],
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 14),
              Row(
                children: [
                  Expanded(
                    child: OutlinedButton(
                      style: OutlinedButton.styleFrom(
                        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                      ),
                      onPressed: () {
                        ScaffoldMessenger.of(context).showSnackBar(
                          SnackBar(content: Text('Request declined', style: AppTypography.notification(color: Colors.white)), backgroundColor: AppTheme.darkNavy),
                        );
                      },
                      child: Text('Decline', style: AppTypography.buttonSmall(
                        color: AppTheme.slateText,
                      )),
                    ),
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: ElevatedButton(
                      style: ElevatedButton.styleFrom(
                        backgroundColor: AppTheme.primaryOrange,
                        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                      ),
                      onPressed: () {
                        ScaffoldMessenger.of(context).showSnackBar(
                          SnackBar(content: Text('Tour request accepted! Added to My Bookings.', style: AppTypography.notification(color: Colors.white)), backgroundColor: AppTheme.successGreen),
                        );
                      },
                      child: Text('Accept', style: AppTypography.button(color: Colors.white)),
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _buildProfileTab(BuddyAccount data) {
    final nameLetter = String.fromCharCode(data.name.runes.first).toUpperCase();

    return ListView(
      padding: EdgeInsets.zero,
      physics: const BouncingScrollPhysics(),
      children: [
        // ── Header ──────────────────────────────────────────────
        Container(
          color: AppTheme.creamBg,
          padding: const EdgeInsets.fromLTRB(20, 16, 20, 20),
          child: Column(
            children: [
              // Title row
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  GestureDetector(
                    onTap: () => setState(() => _currentTabIndex = 0),
                    child: Container(
                      width: 36, height: 36,
                      decoration: BoxDecoration(
                        color: Colors.white, shape: BoxShape.circle,
                        border: Border.all(color: const Color(0xFFE8E0D6)),
                      ),
                      child: const Icon(Icons.chevron_left_rounded, color: AppTheme.darkNavy, size: 22),
                    ),
                  ),
                  Text('My Profile', style: AppTypography.sectionTitle(color: AppTheme.darkNavy)),
                  GestureDetector(
                    onTap: _editProfile,
                    child: Row(
                      children: [
                        const Icon(Icons.edit_outlined, color: AppTheme.primaryOrange, size: 15),
                        const SizedBox(width: 4),
                        Text('Edit', style: AppTypography.button(color: AppTheme.primaryOrange)),
                      ],
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 20),

              // Avatar + name + badges
              Stack(
                alignment: Alignment.bottomCenter,
                children: [
                  Container(
                    width: 88, height: 88,
                    decoration: BoxDecoration(
                      gradient: AppTheme.primaryGradient,
                      shape: BoxShape.circle,
                      boxShadow: [BoxShadow(color: AppTheme.primaryOrange.withValues(alpha: 0.3), blurRadius: 12, offset: const Offset(0, 4))],
                    ),
                    child: Stack(
                      alignment: Alignment.center,
                      children: [
                        Text(nameLetter, style: AppTypography.headingLarge(
                          color: Colors.white,
                        )),
                        if (data.photo.startsWith('https://'))
                          Positioned.fill(
                            child: ClipOval(
                              child: CachedNetworkImage(
                                imageUrl: data.photo,
                                fit: BoxFit.cover,
                                memCacheWidth: 400,
                                errorWidget: (_, _, _) => const SizedBox(),
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                  if (data.isVerified) Positioned(
                    bottom: 0, right: 0,
                    child: Container(
                      width: 24, height: 24,
                      decoration: BoxDecoration(
                        color: const Color(0xFF0288D1),
                        shape: BoxShape.circle,
                        border: Border.all(color: Colors.white, width: 2),
                      ),
                      child: const Icon(Icons.check_rounded, color: Colors.white, size: 14),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 10),
              Row(
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  Flexible(
                    child: Text(data.name, textAlign: TextAlign.center, style: AppTypography.sectionTitle(color: AppTheme.darkNavy)),
                  ),
                  if (data.isVerified) ...const [
                    SizedBox(width: 6),
                    Icon(Icons.verified_rounded, color: Color(0xFF0288D1), size: 18),
                  ],
                ],
              ),
              const SizedBox(height: 4),
              Row(
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  const Icon(Icons.location_on_rounded, color: AppTheme.primaryOrange, size: 13),
                  const SizedBox(width: 3),
                  Flexible(
                    child: Text(
                      'Local Buddy  •  ${data.city}',
                      style: AppTypography.bodySmall(color: AppTheme.slateText),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              // Whether travellers can see the profile
              Text(
                '${data.statusTitle}. ${data.statusText}',
                textAlign: TextAlign.center,
                style: AppTypography.bodySmall(
                  color: data.isVerified ? AppTheme.darkNavy : AppTheme.primaryOrange,
                ),
              ),
              const SizedBox(height: 10),
              // Interest tag pills from registration
              Wrap(
                spacing: 6, runSpacing: 6,
                alignment: WrapAlignment.center,
                children: [
                  ...data.interests.take(3).map((i) =>
                    _buildTagPill(_interestIcon(i), i, const Color(0xFFFFF4EE), AppTheme.primaryOrange)),
                ],
              ),
            ],
          ),
        ),

        const SizedBox(height: 8),

        // ── Personal Information ─────────────────────────────────
        _buildSection(
          icon: Icons.person_outline_rounded,
          title: 'Personal Information',
          child: Column(
            children: [
              _buildInfoRow(Icons.badge_outlined, 'Full Name', data.name),
              _buildDivider(),
              _buildInfoRow(Icons.mail_outline_rounded, 'Email', data.email),
              _buildDivider(),
              _buildInfoRow(Icons.phone_outlined, 'Mobile Number', data.phone),
            ],
          ),
        ),

        const SizedBox(height: 10),

        // ── Identity ─────────────────────────────────────────────
        _buildSection(
          icon: Icons.verified_user_outlined,
          title: 'Identity Verification',
          child: Column(
            children: [
              _buildInfoRow(Icons.badge_outlined, 'ID Proof', data.idType.isEmpty ? 'Not sent' : data.idType),
              _buildDivider(),
              _buildInfoRow(Icons.photo_camera_front_outlined, 'ID and Selfie', data.identitySent ? 'Sent' : 'Not sent'),
              // Approved photos stay as they are.
              if (!data.isVerified)
                TextButton(
                  onPressed: _editIdentity,
                  child: Text('Send New Photos', style: AppTypography.button(color: AppTheme.primaryOrange)),
                ),
            ],
          ),
        ),

        const SizedBox(height: 10),

        // ── Location & Languages ─────────────────────────────────
        _buildSection(
          icon: Icons.location_on_outlined,
          title: 'Location & Languages',
          child: Column(
            children: [
              _buildInfoRow(Icons.location_city_outlined, 'City', [data.city, if (data.state.isNotEmpty) data.state].join(', ')),
              _buildDivider(),
              // Areas You Cover – chips
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const Icon(Icons.map_outlined, size: 17, color: AppTheme.iconOrange),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text('Areas You Cover', style: AppTypography.label(color: AppTheme.slateText)),
                          const SizedBox(height: 6),
                          data.areas.isNotEmpty
                              ? Wrap(
                                  spacing: 6, runSpacing: 6,
                                  children: data.areas.map((a) => Container(
                                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
                                    decoration: BoxDecoration(
                                      color: const Color(0xFFFFF4EE),
                                      borderRadius: BorderRadius.circular(16),
                                      border: Border.all(color: AppTheme.primaryOrange.withValues(alpha: 0.4)),
                                    ),
                                    child: Text(a, style: AppTypography.label(color: AppTheme.primaryOrange)),
                                  )).toList(),
                                )
                              : Text('No areas added', style: AppTypography.bodySmall(
                                color: AppTheme.lightSlate,
                              )),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
              _buildDivider(),
              // Languages Known
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const Icon(Icons.translate_rounded, size: 17, color: AppTheme.iconOrange),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text('Languages Known', style: AppTypography.label(color: AppTheme.slateText)),
                          const SizedBox(height: 6),
                          Wrap(
                            spacing: 8, runSpacing: 6,
                            children: [
                              for (final language in data.languages) _buildLangChip(language),
                            ],
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),

        const SizedBox(height: 10),

        // ── About Me ─────────────────────────────────────────────
        _buildSection(
          icon: Icons.description_outlined,
          title: 'About Me',
          child: Text(
            data.about.isNotEmpty ? data.about : 'Tell travellers about yourself.',
            style: AppTypography.bodySmall(color: AppTheme.darkNavy, height: 1.5),
          ),
        ),

        const SizedBox(height: 10),

        // ── Other Details ─────────────────────────────────────────
        _buildSection(
          icon: Icons.star_outline_rounded,
          title: 'Other Details',
          child: Column(
            children: [
              _buildInfoRow(Icons.workspace_premium_outlined, 'Guiding Experience', data.experience.isNotEmpty ? data.experience : '—'),
              _buildDivider(),
              // Interests
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const Icon(Icons.favorite_border_rounded, size: 17, color: AppTheme.iconOrange),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text('Interests & Activities', style: AppTypography.label(color: AppTheme.slateText)),
                          const SizedBox(height: 6),
                          data.interests.isNotEmpty
                              ? Wrap(
                                  spacing: 6, runSpacing: 6,
                                  children: data.interests.map((i) => Container(
                                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
                                    decoration: BoxDecoration(
                                      color: const Color(0xFFFFF4EE),
                                      borderRadius: BorderRadius.circular(14),
                                      border: Border.all(color: AppTheme.primaryOrange.withValues(alpha: 0.4)),
                                    ),
                                    child: Row(
                                      mainAxisSize: MainAxisSize.min,
                                      children: [
                                        Icon(_interestIcon(i), size: 12, color: AppTheme.primaryOrange),
                                        const SizedBox(width: 4),
                                        Text(i, style: AppTypography.label(color: AppTheme.primaryOrange)),
                                      ],
                                    ),
                                  )).toList(),
                                )
                              : Text('No interests selected', style: AppTypography.bodySmall(
                                color: AppTheme.lightSlate,
                              )),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
              _buildDivider(),
              // Availability
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const Icon(Icons.calendar_month_outlined, size: 17, color: AppTheme.iconOrange),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text('Availability', style: AppTypography.label(color: AppTheme.slateText)),
                          const SizedBox(height: 4),
                          Text(
                            data.days.isEmpty ? 'Any day' : data.days.join(', '),
                            style: AppTypography.bodyEmphasis(color: AppTheme.darkNavy),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),

        const SizedBox(height: 20),

        // ── Logout ───────────────────────────────────────────────
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 20),
          child: OutlinedButton(
            style: OutlinedButton.styleFrom(
              padding: const EdgeInsets.symmetric(vertical: 14),
              shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
              side: const BorderSide(color: Color(0xFFE53935)),
            ),
            onPressed: () => signOutBuddy(context),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                const Icon(Icons.logout_rounded, color: Color(0xFFE53935), size: 18),
                const SizedBox(width: 8),
                Text('Logout from Buddy Portal', style: AppTypography.buttonLarge(
                  color: const Color(0xFFE53935),
                )),
              ],
            ),
          ),
        ),

        const SizedBox(height: 32),
      ],
    );
  }

  Widget _buildSection({required IconData icon, required String title, required Widget child}) {
    return Container(
      margin: const EdgeInsets.symmetric(horizontal: 16),
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: Colors.white,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: const Color(0xFFEDE5DC)),
        boxShadow: [BoxShadow(color: Colors.black.withValues(alpha: 0.03), blurRadius: 8, offset: const Offset(0, 2))],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Container(
                width: 32, height: 32,
                decoration: BoxDecoration(gradient: AppTheme.primaryGradient, borderRadius: BorderRadius.circular(10)),
                child: Icon(icon, color: Colors.white, size: 17),
              ),
              const SizedBox(width: 10),
              Text(title, style: AppTypography.cardTitle(color: AppTheme.darkNavy)),
            ],
          ),
          const SizedBox(height: 14),
          child,
        ],
      ),
    );
  }

  Widget _buildInfoRow(IconData icon, String label, String value) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: Row(
        children: [
          Icon(icon, size: 17, color: AppTheme.iconOrange),
          const SizedBox(width: 10),
          Expanded(child: Text(label, style: AppTypography.bodySmall(
            color: AppTheme.slateText,
          ))),
          Flexible(
            flex: 2,
            child: Text(value, textAlign: TextAlign.right, style: AppTypography.bodyEmphasis(
              color: AppTheme.darkNavy,
            )),
          ),
        ],
      ),
    );
  }

  Widget _buildDivider() => const Divider(height: 1, color: Color(0xFFF0EAE1));

  Widget _buildTagPill(IconData icon, String label, Color bg, Color fg) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
      decoration: BoxDecoration(color: bg, borderRadius: BorderRadius.circular(14)),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 12, color: fg),
          const SizedBox(width: 4),
          Text(label, style: AppTypography.label(color: fg)),
        ],
      ),
    );
  }

  Widget _buildLangChip(String name) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
      decoration: BoxDecoration(
        color: const Color(0xFFF5F0EA),
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: const Color(0xFFE0D8CE)),
      ),
      child: Text(name, style: AppTypography.label(color: AppTheme.darkNavy)),
    );
  }

  IconData _interestIcon(String interest) {
    switch (interest) {
      case 'Beaches': return Icons.beach_access_rounded;
      case 'Food': return Icons.restaurant_rounded;
      case 'Heritage': return Icons.account_balance_outlined;
      case 'Adventure': return Icons.terrain_rounded;
      case 'Nature': return Icons.eco_outlined;
      case 'Photography': return Icons.photo_camera_outlined;
      case 'Culture': return Icons.theater_comedy_outlined;
      case 'Night Life': return Icons.nightlight_round_outlined;
      default: return Icons.star_outline_rounded;
    }
  }



  Widget _buildDashboardCard({
    required String title,
    required String subtitle,
    required IconData icon,
    required Color iconColor,
    required Color bgColor,
    required Color borderColor,
  }) {
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: bgColor,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: borderColor),
        boxShadow: [
          BoxShadow(
            color: Colors.black.withValues(alpha: 0.02),
            blurRadius: 6,
            offset: const Offset(0, 2),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Container(
                width: 34,
                height: 34,
                decoration: BoxDecoration(
                  color: Colors.white,
                  borderRadius: BorderRadius.circular(10),
                ),
                child: Icon(
                  icon,
                  color: iconColor,
                  size: 19,
                ),
              ),
              Icon(
                Icons.chevron_right_rounded,
                size: 18,
                color: iconColor.withValues(alpha: 0.6),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Text(
            title,
            style: AppTypography.itemTitle(color: AppTheme.darkNavy),
          ),
          const SizedBox(height: 2),
          Text(
            subtitle,
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: AppTypography.caption(color: AppTheme.slateText, height: 1.25),
          ),
        ],
      ),
    );
  }

  Widget _buildQuickActionItem({
    required IconData icon,
    required String label,
    required Color iconColor,
    VoidCallback? onTap,
  }) {
    return GestureDetector(
      onTap: onTap,
      child: Container(
        width: 68,
        margin: const EdgeInsets.only(right: 10),
        child: Column(
          children: [
            Container(
              width: 54,
              height: 54,
              decoration: BoxDecoration(
                color: Colors.white,
                borderRadius: BorderRadius.circular(16),
                border: Border.all(color: const Color(0xFFEFE8DF)),
                boxShadow: [
                  BoxShadow(
                    color: Colors.black.withValues(alpha: 0.02),
                    blurRadius: 6,
                    offset: const Offset(0, 2),
                  ),
                ],
              ),
              child: Icon(
                icon,
                color: iconColor,
                size: 24,
              ),
            ),
            const SizedBox(height: 6),
            Text(
              label,
              textAlign: TextAlign.center,
              style: AppTypography.labelSmall(color: AppTheme.darkNavy, height: 1.15),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildBottomNavBar() {
    return Container(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 20),
      decoration: BoxDecoration(
        color: Colors.white,
        borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
        boxShadow: [
          BoxShadow(
            color: Colors.black.withValues(alpha: 0.05),
            blurRadius: 16,
            offset: const Offset(0, -4),
          ),
        ],
      ),
      // Shrinks on narrow phones and with large text.
      child: LayoutBuilder(
        builder: (context, constraints) => FittedBox(
          fit: BoxFit.scaleDown,
          child: ConstrainedBox(
            constraints: BoxConstraints(minWidth: constraints.maxWidth),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.spaceAround,
              children: [
                _buildNavItem(0, Icons.home_rounded, 'Home'),
                _buildNavItem(1, Icons.calendar_month_outlined, 'Bookings'),
                _buildNavItem(2, Icons.assignment_outlined, 'Requests'),
                _buildNavItem(3, Icons.person_outline_rounded, 'Profile'),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildNavItem(int index, IconData icon, String label) {
    final isSelected = _currentTabIndex == index;

    if (isSelected) {
      return Container(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
        decoration: BoxDecoration(
          gradient: AppTheme.primaryGradient,
          borderRadius: BorderRadius.circular(22),
          boxShadow: [
            BoxShadow(
              color: AppTheme.primaryRed.withValues(alpha: 0.3),
              blurRadius: 8,
              offset: const Offset(0, 3),
            ),
          ],
        ),
        child: Row(
          children: [
            Icon(
              icon,
              color: Colors.white,
              size: 18,
            ),
            const SizedBox(width: 6),
            Text(
              label,
              style: AppTypography.buttonSmall(color: Colors.white),
            ),
          ],
        ),
      );
    } else {
      return GestureDetector(
        onTap: () {
          setState(() {
            _currentTabIndex = index;
          });
        },
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
          color: Colors.transparent,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(
                icon,
                color: AppTheme.slateText,
                size: 20,
              ),
              const SizedBox(height: 3),
              Text(
                label,
                style: AppTypography.navigationLabel(color: AppTheme.slateText),
              ),
            ],
          ),
        ),
      );
    }
  }
}
