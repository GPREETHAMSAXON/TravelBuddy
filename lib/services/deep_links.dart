import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../app_nav.dart';
import '../screens/bookings/booking_screen.dart';
import '../screens/bookings/chat_screen.dart';
import '../screens/bookings/my_trips_screen.dart';
import '../screens/bookings/notifications_screen.dart';
import '../screens/bookings/offer_screen.dart';
import '../screens/discover/buddies_tab.dart';
import '../screens/discover/place_screen.dart';
import '../screens/safety/sos_screen.dart';
import '../screens/traveller_explore_map_screen.dart';
import '../screens/traveller_reels_view.dart';
import '../theme/app_theme.dart';

/// Opens the screen a notification points at.
///
/// Links: tb://bookings/{id}[/pay|/chat], tb://chat/{conversationId},
/// tb://sos/{id}, tb://places/{id}, tb://destinations/{id}, tb://offers/{id},
/// tb://explore, tb://reels, tb://buddies, tb://trips, tb://notifications,
/// or an https:// page. [data] is the notification's payload (an offer's
/// title, text, picture and code).
class DeepLinks {
  DeepLinks._();

  static Future<void> open(String? link, {Map<String, dynamic> data = const {}}) async {
    final nav = appNavigatorKey.currentState;
    if (link == null || link.isEmpty || nav == null) {
      // Older notifications carry only ids.
      final booking = data['bookingId'] as String?;
      final conversation = data['conversationId'] as String?;
      if (conversation != null) return open('tb://chat/$conversation');
      if (booking != null) return open('tb://bookings/$booking');
      return;
    }
    if (link.startsWith('https://')) {
      await launchUrl(Uri.parse(link), mode: LaunchMode.externalApplication);
      return;
    }
    final uri = Uri.tryParse(link);
    if (uri == null || uri.scheme != 'tb') return;
    final parts = [uri.host, ...uri.pathSegments.where((s) => s.isNotEmpty)];
    final id = parts.length > 1 ? parts[1] : null;

    Widget? screen;
    switch (parts.first) {
      case 'bookings':
        if (id != null) screen = BookingScreen(bookingId: id);
      case 'chat':
        if (id != null) screen = ChatScreen(conversationId: id);
      case 'sos':
        screen = const SosScreen();
      case 'places':
        if (id != null) screen = PlaceScreen(placeId: id);
      case 'offers':
        screen = OfferScreen(data: data);
      case 'destinations' || 'explore':
        screen = const TravellerExploreMapScreen();
      case 'reels':
        screen = Builder(
          builder: (ctx) => Scaffold(
            backgroundColor: const Color(0xFF0C0A09),
            body: TravellerReelsView(onBackToHome: () => Navigator.of(ctx).pop()),
          ),
        );
      case 'buddies':
        screen = Scaffold(
          backgroundColor: AppTheme.creamBg,
          appBar: AppBar(backgroundColor: AppTheme.creamBg, title: const Text('Buddies')),
          body: const BuddiesTab(),
        );
      case 'trips':
        screen = const MyTripsScreen();
      case 'notifications':
        screen = const NotificationsScreen();
    }
    final target = screen;
    if (target != null) await nav.push(MaterialPageRoute(builder: (_) => target));
  }
}
