import 'dart:async';

import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../api/api_error.dart';
import '../../api/bookings_api.dart';
import '../../api/catalog_api.dart';
import '../../services/live.dart';
import '../../services/payments.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import 'chat_screen.dart';
import '../../web/responsive.dart';

String formatTripTime(Booking b) {
  const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  const days = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
  String hm(DateTime d) => '${d.hour.toString().padLeft(2, '0')}:${d.minute.toString().padLeft(2, '0')}';
  final s = b.start;
  return '${days[s.weekday - 1]} ${s.day} ${months[s.month - 1]} · ${hm(s)}–${hm(b.end)}';
}

Color statusColor(String status) => switch (status) {
      'requested' => const Color(0xFFF59E0B),
      'accepted' => const Color(0xFF2563EB),
      'confirmed' || 'in_progress' => AppTheme.successGreen,
      'completed' => AppTheme.darkNavy,
      'disputed' => AppTheme.primaryRed,
      _ => AppTheme.slateText,
    };

class StatusPill extends StatelessWidget {
  const StatusPill(this.booking, {super.key});
  final Booking booking;

  @override
  Widget build(BuildContext context) {
    final c = statusColor(booking.status);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
      decoration: BoxDecoration(color: c.withValues(alpha: 0.12), borderRadius: BorderRadius.circular(12)),
      child: Text(booking.statusLabel, style: AppTheme.sans(fontSize: 11.5, fontWeight: FontWeight.w700, color: c)),
    );
  }
}

/// One trip, for either side. Buttons come from the server's allowedActions.
class BookingScreen extends StatefulWidget {
  const BookingScreen({super.key, required this.bookingId, this.initial});
  final String bookingId;
  final Booking? initial;

  @override
  State<BookingScreen> createState() => _BookingScreenState();
}

class _BookingScreenState extends State<BookingScreen> {
  Booking? _b;
  String? _error;
  bool _busy = false;
  StreamSubscription<LiveEvent>? _live;
  StreamSubscription<void>? _reconnect;

  BookingsApi get _api => BookingsApi(Session.of(context).api);

  @override
  void initState() {
    super.initState();
    _b = widget.initial;
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
    _live = LiveUpdates.instance.on('booking.updated').listen((e) {
      if (e.data['bookingId'] == widget.bookingId) _load();
    });
    _reconnect = LiveUpdates.instance.reconnected.listen((_) => _load());
  }

  @override
  void dispose() {
    _live?.cancel();
    _reconnect?.cancel();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final b = await _api.get(widget.bookingId);
      if (mounted) {
        setState(() {
          _b = b;
          _error = null;
        });
      }
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    }
  }

  Future<void> _run(Future<Booking?> Function() action, {String? done}) async {
    setState(() => _busy = true);
    final messenger = ScaffoldMessenger.of(context);
    try {
      final b = await action();
      if (b != null && mounted) setState(() => _b = b);
      if (done != null && b != null) messenger.showSnackBar(SnackBar(content: Text(done)));
    } on ApiException catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(e.fieldErrors.isEmpty ? e.message : e.fieldErrors.values.first)));
      _load();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  // ---- dialogs

  Future<String?> _textDialog({required String title, required String hint, int minLength = 0, String initial = '', String action = 'Send'}) {
    final c = TextEditingController(text: initial);
    return showDialog<String>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, set) => AlertDialog(
          title: Text(title),
          content: TextField(
            controller: c,
            maxLines: 4,
            maxLength: 1000,
            autofocus: true,
            onChanged: (_) => set(() {}),
            decoration: InputDecoration(hintText: hint, border: const OutlineInputBorder()),
          ),
          actions: [
            TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('Back')),
            FilledButton(
              onPressed: c.text.trim().length >= minLength ? () => Navigator.pop(ctx, c.text.trim()) : null,
              child: Text(action),
            ),
          ],
        ),
      ),
    );
  }

  Future<(String, String)?> _reasonDialog({required String title, required Map<String, String> reasons, Widget? header, required String action}) {
    String? picked;
    final note = TextEditingController();
    return showDialog<(String, String)>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, set) => AlertDialog(
          title: Text(title),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                ?header,
                RadioGroup<String>(
                  groupValue: picked,
                  onChanged: (v) => set(() => picked = v),
                  child: Column(children: [
                    for (final r in reasons.entries) RadioListTile<String>(contentPadding: EdgeInsets.zero, value: r.key, title: Text(r.value)),
                  ]),
                ),
                TextField(controller: note, decoration: const InputDecoration(labelText: 'Note (optional)')),
              ],
            ),
          ),
          actions: [
            TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('Back')),
            FilledButton(
              style: FilledButton.styleFrom(backgroundColor: AppTheme.primaryRed),
              onPressed: picked == null ? null : () => Navigator.pop(ctx, (picked!, note.text.trim())),
              child: Text(action),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _cancel(Booking b) async {
    RefundPreview? preview;
    if (b.paid != null && !b.paid!.isZero) {
      try {
        preview = await _api.refundPreview(b.id);
      } on ApiException {
        // Show the dialog without the refund line.
      }
    }
    if (!mounted) return;
    final r = await _reasonDialog(
      title: 'Cancel this trip?',
      action: 'Cancel trip',
      reasons: b.myRole == 'buddy' ? buddyCancelReasons : travellerCancelReasons,
      header: preview == null
          ? null
          : Container(
              margin: const EdgeInsets.only(bottom: 10),
              padding: const EdgeInsets.all(12),
              decoration: BoxDecoration(color: AppTheme.iconBoxBg, borderRadius: BorderRadius.circular(12)),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Text(
                  preview.refund.isZero
                      ? 'No refund if you cancel now.'
                      : 'You get ${preview.refund.label} back (${preview.percent}% of ${preview.paid.label}).',
                  style: AppTheme.sans(fontWeight: FontWeight.w700),
                ),
                if (preview.policy.isNotEmpty) ...[
                  const SizedBox(height: 4),
                  Text(preview.policy, style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
                ],
              ]),
            ),
    );
    if (r == null) return;
    await _run(() => _api.cancel(b.id, r.$1, note: r.$2), done: 'Trip cancelled');
  }

  Future<void> _decline(Booking b) async {
    final r = await _reasonDialog(title: 'Decline this request?', reasons: declineReasons, action: 'Decline');
    if (r == null) return;
    await _run(() => _api.decline(b.id, r.$1, note: r.$2), done: 'Request declined');
  }

  Future<void> _accept(Booking b) async {
    final note = await _textDialog(
      title: 'Accept the trip',
      hint: 'Meeting point, what to bring (optional)',
      action: 'Accept',
    );
    if (note == null) return;
    await _run(() => _api.accept(b.id, note: note), done: 'Accepted. The traveller has been asked to pay.');
  }

  Future<void> _dispute(Booking b) async {
    final reason = await _textDialog(
      title: 'Report a problem',
      hint: 'Tell us what happened (at least 10 characters). Our team will contact you both.',
      minLength: 10,
      action: 'Report',
    );
    if (reason == null) return;
    await _run(() => _api.dispute(b.id, reason), done: 'Reported. Our team will follow up.');
  }

  Future<void> _editNote(Booking b) async {
    final note = await _textDialog(title: 'Note for the traveller', hint: 'Meeting point, what to bring', initial: b.buddyNote, action: 'Save');
    if (note == null) return;
    await _run(() => _api.setBuddyNote(b.id, note), done: 'Note saved');
  }

  Future<void> _pay(Booking b) async {
    await _run(() => PaymentFlow.pay(Session.of(context).api, b), done: 'Paid. Your trip is confirmed!');
  }

  Future<void> _review(Booking b) async {
    final saved = await showReviewSheet(context, b);
    if (saved) _load();
  }

  Future<void> _confirm(String title, String body, Future<Booking?> Function() action, String done) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(title),
        content: Text(body),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Not yet')),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('Yes')),
        ],
      ),
    );
    if (ok == true) await _run(action, done: done);
  }

  List<Widget> _actions(Booking b) {
    final buttons = <Widget>[];
    void add(String label, VoidCallback onTap, {bool primary = false, bool danger = false}) {
      buttons.add(primary
          ? FilledButton(
              style: FilledButton.styleFrom(backgroundColor: danger ? AppTheme.primaryRed : AppTheme.primaryOrange, minimumSize: const Size.fromHeight(48)),
              onPressed: _busy ? null : onTap,
              child: Text(label),
            )
          : OutlinedButton(
              style: OutlinedButton.styleFrom(
                minimumSize: const Size.fromHeight(48),
                foregroundColor: danger ? AppTheme.primaryRed : null,
              ),
              onPressed: _busy ? null : onTap,
              child: Text(label),
            ));
    }

    if (b.can('pay')) add('Pay ${b.quote?.total.label ?? ''}', () => _pay(b), primary: true);
    if (b.can('accept')) add('Accept', () => _accept(b), primary: true);
    if (b.can('start')) {
      add('Start the trip', () => _confirm('Start the trip?', 'Do this when you have met the traveller.', () => _api.start(b.id), 'Trip started'), primary: true);
    }
    if (b.can('complete')) {
      add('End the trip', () => _confirm('End the trip?', 'The traveller will be asked to review it.', () => _api.complete(b.id), 'Trip completed'), primary: true);
    }
    if (b.can('review')) add('Write a review', () => _review(b), primary: true);
    if (b.can('decline')) add('Decline', () => _decline(b), danger: true);
    if (b.can('cancel')) add('Cancel trip', () => _cancel(b), danger: true);
    if (b.can('dispute')) add('Report a problem', () => _dispute(b), danger: true);
    return [
      for (final w in buttons) Padding(padding: const EdgeInsets.only(bottom: 8), child: w),
    ];
  }

  @override
  Widget build(BuildContext context) {
    final b = _b;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(
        backgroundColor: AppTheme.creamBg,
        foregroundColor: AppTheme.darkNavy,
        title: Text(b == null ? 'Trip' : 'Trip ${b.reference}'),
        bottom: _busy ? const PreferredSize(preferredSize: Size.fromHeight(2), child: LinearProgressIndicator(minHeight: 2)) : null,
      ),
      body: b == null
          ? (_error == null ? const Center(child: CircularProgressIndicator()) : LoadError(message: _error!, onRetry: _load))
          : RefreshIndicator(
              onRefresh: _load,
              child: ListView(
                padding: const EdgeInsets.fromLTRB(20, 8, 20, 40),
                children: [
                  Row(children: [
                    CatalogPhoto(b.image, width: 72, height: 72, radius: 14, thumb: true),
                    const SizedBox(width: 14),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                        Text(b.title, style: AppTheme.serif(fontSize: 19, fontWeight: FontWeight.bold)),
                        const SizedBox(height: 3),
                        Text(formatTripTime(b), style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText)),
                        const SizedBox(height: 6),
                        StatusPill(b),
                      ]),
                    ),
                  ]),
                  if (b.status == 'accepted' && b.paymentDueAt != null && b.myRole == 'traveller')
                    Padding(
                      padding: const EdgeInsets.only(top: 14),
                      child: Container(
                        padding: const EdgeInsets.all(12),
                        decoration: BoxDecoration(color: const Color(0xFFEFF6FF), borderRadius: BorderRadius.circular(12)),
                        child: Row(children: [
                          const Icon(Icons.timer_outlined, color: Color(0xFF2563EB)),
                          const SizedBox(width: 8),
                          Expanded(
                            child: PayCountdown(
                              dueAt: b.paymentDueAt!,
                              style: AppTheme.sans(fontWeight: FontWeight.w700, color: const Color(0xFF1D4ED8)),
                            ),
                          ),
                        ]),
                      ),
                    ),
                  if (b.status == 'requested' && b.expiresAt != null)
                    Padding(
                      padding: const EdgeInsets.only(top: 10),
                      child: Text(
                        b.myRole == 'buddy'
                            ? 'Answer by ${b.expiresAt!.hour.toString().padLeft(2, '0')}:${b.expiresAt!.minute.toString().padLeft(2, '0')} on ${b.expiresAt!.day}/${b.expiresAt!.month}, or it expires.'
                            : 'Waiting for ${b.buddy.displayName} to answer.',
                        style: AppTheme.sans(fontSize: 12.5, color: AppTheme.slateText),
                      ),
                    ),
                  const SizedBox(height: 18),
                  _card([
                    Row(children: [
                      PersonAvatar(name: b.other.displayName, url: b.other.avatarUrl, size: 44),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                          Text(b.myRole == 'buddy' ? 'Traveller' : 'Your buddy', style: AppTheme.sans(fontSize: 11, color: AppTheme.slateText)),
                          Text(b.other.displayName, style: AppTheme.sans(fontSize: 15, fontWeight: FontWeight.w700)),
                          RatingLine(rating: b.other.rating, count: b.other.reviewCount),
                        ]),
                      ),
                      if (b.conversationId != null)
                        IconButton.filledTonal(
                          tooltip: 'Chat',
                          onPressed: () => Navigator.of(context).push(MaterialPageRoute(
                            builder: (_) => ChatScreen(conversationId: b.conversationId!, title: b.other.displayName),
                          )),
                          icon: const Icon(Icons.chat_bubble_outline_rounded),
                        ),
                      if (b.contactPhone != null) ...[
                        const SizedBox(width: 6),
                        IconButton.filledTonal(
                          tooltip: 'Call',
                          onPressed: () => launchUrl(Uri(scheme: 'tel', path: b.contactPhone)),
                          icon: const Icon(Icons.call_rounded),
                        ),
                      ],
                    ]),
                  ]),
                  _card([
                    _row('People', '${b.partySize}'),
                    _row('Length', tripDurations[b.tripDuration] ?? b.tripDuration),
                    if (b.quote != null) ...[
                      _row('Rate', '${b.quote!.hourlyRate.label}/hr'),
                      if (!b.quote!.partySurcharge.isZero) _row('Group surcharge', b.quote!.partySurcharge.label),
                      _row('Total', b.quote!.total.label, bold: true),
                    ],
                    if (b.paid != null && !b.paid!.isZero) _row('Paid', b.paid!.label),
                    if (b.refunded != null && !b.refunded!.isZero) _row('Refunded', b.refunded!.label),
                  ]),
                  if (b.travellerNote.isNotEmpty) _card([_label('Traveller\'s message'), Text(b.travellerNote, style: AppTheme.sans(height: 1.4))]),
                  if (b.buddyNote.isNotEmpty || (b.myRole == 'buddy' && const {'accepted', 'confirmed'}.contains(b.status)))
                    _card([
                      Row(children: [
                        Expanded(child: _label('Meeting point and notes')),
                        if (b.myRole == 'buddy' && const {'accepted', 'confirmed', 'in_progress'}.contains(b.status))
                          TextButton(onPressed: () => _editNote(b), child: const Text('Edit')),
                      ]),
                      Text(b.buddyNote.isEmpty ? 'Not added yet.' : b.buddyNote, style: AppTheme.sans(height: 1.4)),
                    ]),
                  if (b.declineReason != null) _card([_label('Declined'), Text(declineReasons[b.declineReason] ?? b.declineReason!)]),
                  const SizedBox(height: 10),
                  ..._actions(b),
                  if (b.timeline.isNotEmpty) ...[
                    const SizedBox(height: 10),
                    Text('History', style: AppTheme.serif(fontSize: 16, fontWeight: FontWeight.bold)),
                    const SizedBox(height: 6),
                    for (final e in b.timeline)
                      Padding(
                        padding: const EdgeInsets.symmetric(vertical: 3),
                        child: Row(children: [
                          Icon(Icons.circle, size: 8, color: statusColor(e.to)),
                          const SizedBox(width: 8),
                          Expanded(child: Text(Booking.statusLabels[e.to] ?? e.to, style: AppTheme.sans(fontSize: 13))),
                          Text('${e.at.day}/${e.at.month} ${e.at.hour.toString().padLeft(2, '0')}:${e.at.minute.toString().padLeft(2, '0')}',
                              style: AppTheme.sans(fontSize: 11.5, color: AppTheme.slateText)),
                        ]),
                      ),
                  ],
                ],
              ),
            ),
    );
  }

  Widget _card(List<Widget> children) => Container(
        margin: const EdgeInsets.only(bottom: 12),
        padding: const EdgeInsets.all(14),
        decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(16), border: Border.all(color: AppTheme.softBorder)),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: children),
      );

  Widget _label(String t) => Padding(
        padding: const EdgeInsets.only(bottom: 4),
        child: Text(t, style: AppTheme.sans(fontSize: 12, fontWeight: FontWeight.w700, color: AppTheme.slateText)),
      );

  Widget _row(String k, String v, {bool bold = false}) => Padding(
        padding: const EdgeInsets.symmetric(vertical: 3),
        child: Row(children: [
          Expanded(child: Text(k, style: AppTheme.sans(color: AppTheme.slateText))),
          Text(v, style: AppTheme.sans(fontWeight: bold ? FontWeight.w800 : FontWeight.w600)),
        ]),
      );
}

/// Rate the other side of a finished trip. Returns true when saved.
Future<bool> showReviewSheet(BuildContext context, Booking b) async {
  final saved = await showAppSheet<bool>(
    context: context,
    isScrollControlled: true,
    backgroundColor: Colors.white,
    shape: const RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(24))),
    builder: (_) => _ReviewSheet(booking: b),
  );
  return saved ?? false;
}

class _ReviewSheet extends StatefulWidget {
  const _ReviewSheet({required this.booking});
  final Booking booking;
  @override
  State<_ReviewSheet> createState() => _ReviewSheetState();
}

class _ReviewSheetState extends State<_ReviewSheet> {
  int _rating = 0;
  final _body = TextEditingController();
  bool _busy = false;
  String? _error;

  @override
  void dispose() {
    _body.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await BookingsApi(Session.of(context).api).writeReview(widget.booking.id, _rating, _body.text.trim());
      if (mounted) Navigator.pop(context, true);
    } on ApiException catch (e) {
      setState(() => _error = e.fieldErrors.isEmpty ? e.message : e.fieldErrors.values.first);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final who = widget.booking.other.displayName;
    return Padding(
      padding: EdgeInsets.fromLTRB(20, 20, 20, 20 + MediaQuery.of(context).viewInsets.bottom),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text('How was your trip with $who?', style: AppTheme.serif(fontSize: 19, fontWeight: FontWeight.bold)),
          const SizedBox(height: 12),
          Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              for (var i = 1; i <= 5; i++)
                IconButton(
                  iconSize: 38,
                  onPressed: () => setState(() => _rating = i),
                  icon: Icon(i <= _rating ? Icons.star_rounded : Icons.star_border_rounded, color: const Color(0xFFF59E0B)),
                ),
            ],
          ),
          if (_error != null) Text(_error!, style: AppTheme.sans(color: AppTheme.primaryRed)),
          TextField(
            controller: _body,
            maxLines: 4,
            maxLength: 2000,
            decoration: const InputDecoration(hintText: 'What stood out? (optional)', border: OutlineInputBorder()),
          ),
          const SizedBox(height: 8),
          SizedBox(
            width: double.infinity,
            child: FilledButton(
              style: FilledButton.styleFrom(backgroundColor: AppTheme.primaryOrange, minimumSize: const Size.fromHeight(48)),
              onPressed: _rating == 0 || _busy ? null : _save,
              child: _busy ? const SizedBox(width: 20, height: 20, child: CircularProgressIndicator(strokeWidth: 2)) : const Text('Post review'),
            ),
          ),
        ],
      ),
    );
  }
}
