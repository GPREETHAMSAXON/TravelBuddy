import 'dart:async';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/bookings_api.dart';
import '../../services/live.dart';
import '../../services/payments.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import 'booking_screen.dart';

/// A trip in a list: photo, place, time, the other person and status.
class BookingTile extends StatelessWidget {
  const BookingTile({super.key, required this.booking, required this.onTap});
  final Booking booking;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final b = booking;
    return InkWell(
      onTap: onTap,
      child: Container(
        margin: const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(16), border: Border.all(color: AppTheme.softBorder)),
        child: Row(
          children: [
            CatalogPhoto(b.image, width: 64, height: 64, radius: 12, thumb: true),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(b.title, maxLines: 1, overflow: TextOverflow.ellipsis, style: AppTheme.sans(fontSize: 14, fontWeight: FontWeight.w800)),
                  Text(formatTripTime(b), style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
                  Text(
                    '${b.myRole == 'buddy' ? 'Traveller' : 'Buddy'}: ${b.other.displayName} · ${b.partySize} ${b.partySize == 1 ? 'person' : 'people'}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: AppTheme.sans(fontSize: 12),
                  ),
                  const SizedBox(height: 4),
                  Row(children: [
                    StatusPill(b),
                    const Spacer(),
                    if (b.status == 'accepted' && b.myRole == 'traveller' && b.paymentDueAt != null)
                      PayCountdown(dueAt: b.paymentDueAt!, style: AppTheme.sans(fontSize: 11, fontWeight: FontWeight.w700, color: const Color(0xFF2563EB)))
                    else if (b.quote != null)
                      Text(b.quote!.total.label, style: AppTheme.sans(fontSize: 13, fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
                  ]),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// A paged list of my trips for one filter, refreshed by live updates.
class BookingList extends StatefulWidget {
  const BookingList({super.key, required this.asBuddy, required this.status, required this.emptyTitle, this.emptyMessage});
  final bool asBuddy;
  final String status; // traveller: upcoming|past|all · buddy: requests|upcoming|past|all
  final String emptyTitle;
  final String? emptyMessage;

  @override
  State<BookingList> createState() => _BookingListState();
}

class _BookingListState extends State<BookingList> {
  final List<Booking> _items = [];
  String? _cursor;
  bool _loading = true;
  bool _more = false;
  String? _error;
  StreamSubscription<LiveEvent>? _live;
  StreamSubscription<void>? _reconnect;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
    _live = LiveUpdates.instance.on('booking.updated').listen((_) => _load());
    _reconnect = LiveUpdates.instance.reconnected.listen((_) => _load());
  }

  @override
  void dispose() {
    _live?.cancel();
    _reconnect?.cancel();
    super.dispose();
  }

  Future<void> _load({bool more = false}) async {
    if (more && (_cursor == null || _more)) return;
    if (more) setState(() => _more = true);
    try {
      final (items, next) = await BookingsApi(Session.of(context).api).mine(
        asBuddy: widget.asBuddy,
        status: widget.status,
        cursor: more ? _cursor : null,
      );
      if (!mounted) return;
      setState(() {
        if (!more) _items.clear();
        _items.addAll(items);
        _cursor = next;
        _error = null;
      });
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } finally {
      if (mounted) {
        setState(() {
          _loading = false;
          _more = false;
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_loading) return const Center(child: CircularProgressIndicator());
    if (_error != null && _items.isEmpty) return LoadError(message: _error!, onRetry: _load);
    if (_items.isEmpty) {
      return RefreshIndicator(
        onRefresh: _load,
        child: ListView(children: [
          const SizedBox(height: 60),
          EmptyState(icon: Icons.event_note_outlined, title: widget.emptyTitle, message: widget.emptyMessage),
        ]),
      );
    }
    return RefreshIndicator(
      onRefresh: _load,
      child: NotificationListener<ScrollNotification>(
        onNotification: (n) {
          if (n.metrics.pixels > n.metrics.maxScrollExtent - 300) _load(more: true);
          return false;
        },
        child: ListView.builder(
          padding: const EdgeInsets.only(top: 6, bottom: 110),
          itemCount: _items.length + (_cursor != null ? 1 : 0),
          itemBuilder: (context, i) => i >= _items.length
              ? const Padding(padding: EdgeInsets.all(16), child: Center(child: CircularProgressIndicator()))
              : BookingTile(
                  booking: _items[i],
                  onTap: () async {
                    await Navigator.of(context).push(
                      MaterialPageRoute(builder: (_) => BookingScreen(bookingId: _items[i].id, initial: _items[i])),
                    );
                    _load();
                  },
                ),
        ),
      ),
    );
  }
}

/// The traveller's trips: upcoming and past.
class MyTripsScreen extends StatelessWidget {
  const MyTripsScreen({super.key});

  @override
  Widget build(BuildContext context) {
    return DefaultTabController(
      length: 2,
      child: Scaffold(
        backgroundColor: AppTheme.creamBg,
        appBar: AppBar(
          backgroundColor: AppTheme.creamBg,
          foregroundColor: AppTheme.darkNavy,
          title: const Text('My trips'),
          bottom: const TabBar(tabs: [Tab(text: 'Upcoming'), Tab(text: 'Past')]),
        ),
        body: const TabBarView(children: [
          BookingList(
            asBuddy: false,
            status: 'upcoming',
            emptyTitle: 'No trips planned',
            emptyMessage: 'Find a buddy and send a request.',
          ),
          BookingList(asBuddy: false, status: 'past', emptyTitle: 'No past trips yet'),
        ]),
      ),
    );
  }
}
