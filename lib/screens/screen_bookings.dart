import 'package:flutter/material.dart';

import '../theme/app_theme.dart';
import 'bookings/my_trips_screen.dart';

/// The buddy's trips: new requests to answer, upcoming trips and past ones.
/// Statuses and buttons come from the server.
class BookingsScreen extends StatelessWidget {
  const BookingsScreen({super.key, this.onNotificationTap, this.initialTab = 0});

  final VoidCallback? onNotificationTap;
  final int initialTab;

  @override
  Widget build(BuildContext context) {
    return DefaultTabController(
      length: 3,
      initialIndex: initialTab,
      child: Column(
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 12, 8, 0),
            child: Row(children: [
              Text('My Bookings', style: AppTheme.serif(fontSize: 22, fontWeight: FontWeight.bold)),
              const Spacer(),
              if (onNotificationTap != null)
                IconButton(onPressed: onNotificationTap, icon: const Icon(Icons.notifications_none_rounded)),
            ]),
          ),
          const TabBar(tabs: [Tab(text: 'Requests'), Tab(text: 'Upcoming'), Tab(text: 'Past')]),
          const Expanded(
            child: TabBarView(children: [
              BookingList(
                asBuddy: true,
                status: 'requests',
                emptyTitle: 'No new requests',
                emptyMessage: 'Travellers\' trip requests appear here. Answer before they expire.',
              ),
              BookingList(asBuddy: true, status: 'upcoming', emptyTitle: 'No upcoming trips'),
              BookingList(asBuddy: true, status: 'past', emptyTitle: 'No past trips yet'),
            ]),
          ),
        ],
      ),
    );
  }
}
