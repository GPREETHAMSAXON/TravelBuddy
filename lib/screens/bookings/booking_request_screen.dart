import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/bookings_api.dart';
import '../../api/catalog_api.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/form_widgets.dart';
import 'booking_screen.dart';

/// Ask a buddy for a trip: when, how long, how many people. The price is
/// quoted live by the server; nothing is charged until the buddy accepts.
class BookingRequestScreen extends StatefulWidget {
  const BookingRequestScreen({
    super.key,
    required this.buddyId,
    required this.buddyName,
    this.date,
    this.start,
    this.duration,
    this.partySize = 1,
    this.note,
    this.placeId,
    this.experienceId,
    this.cartItemId,
  });
  final String buddyId;
  final String buddyName;
  final DateTime? date;
  final String? start;
  final String? duration;
  final int partySize;
  final String? note;
  final String? placeId;
  final String? experienceId;
  final String? cartItemId;

  @override
  State<BookingRequestScreen> createState() => _BookingRequestScreenState();
}

class _BookingRequestScreenState extends State<BookingRequestScreen> {
  late DateTime _date = widget.date ?? DateTime.now().add(const Duration(days: 1));
  late TimeOfDay _start = _parse(widget.start) ?? const TimeOfDay(hour: 9, minute: 0);
  late String _duration = widget.duration ?? 'three_to_five_hours';
  late int _party = widget.partySize.clamp(1, 6);
  late final TextEditingController _note = TextEditingController(text: widget.note ?? '');

  Quote? _quote;
  bool _quoting = false;
  bool _busy = false;
  String? _error;

  // Same key for retries of this one request, so it can't be booked twice.
  final String _idempotencyKey = BookingsApi.newIdempotencyKey();

  static TimeOfDay? _parse(String? s) {
    if (s == null || !s.contains(':')) return null;
    final p = s.split(':');
    return TimeOfDay(hour: int.tryParse(p[0]) ?? 9, minute: int.tryParse(p[1]) ?? 0);
  }

  String get _startLabel => '${_start.hour.toString().padLeft(2, '0')}:${_start.minute.toString().padLeft(2, '0')}';

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _requote());
  }

  @override
  void dispose() {
    _note.dispose();
    super.dispose();
  }

  Future<void> _requote() async {
    setState(() => _quoting = true);
    try {
      final q = await BookingsApi(Session.of(context).api).quote(buddyId: widget.buddyId, tripDuration: _duration, partySize: _party);
      if (mounted) setState(() => _quote = q);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _quoting = false);
    }
  }

  Future<void> _send() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    final navigator = Navigator.of(context);
    try {
      final b = await BookingsApi(Session.of(context).api).request(
        idempotencyKey: _idempotencyKey,
        buddyId: widget.buddyId,
        date: _date,
        start: _startLabel,
        tripDuration: _duration,
        partySize: _party,
        placeId: widget.placeId,
        experienceId: widget.experienceId,
        note: _note.text.trim(),
        cartItemId: widget.cartItemId,
      );
      navigator.pushReplacement(MaterialPageRoute(builder: (_) => BookingScreen(bookingId: b.id, initial: b)));
    } on ApiException catch (e) {
      setState(() => _error = e.fieldErrors.isEmpty ? e.message : e.fieldErrors.values.first);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final q = _quote;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(backgroundColor: AppTheme.creamBg, foregroundColor: AppTheme.darkNavy, title: Text('Trip with ${widget.buddyName}')),
      body: ListView(
        padding: const EdgeInsets.all(20),
        children: [
          ErrorBanner(_error),
          Text('When', style: AppTheme.sans(fontWeight: FontWeight.w700)),
          const SizedBox(height: 6),
          Row(children: [
            Expanded(
              child: OutlinedButton.icon(
                icon: const Icon(Icons.calendar_today_rounded, size: 16),
                label: Text('${_date.day}/${_date.month}/${_date.year}'),
                onPressed: () async {
                  final d = await showDatePicker(
                    context: context,
                    initialDate: _date,
                    firstDate: DateTime.now(),
                    lastDate: DateTime.now().add(const Duration(days: 180)),
                  );
                  if (d != null) setState(() => _date = d);
                },
              ),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: OutlinedButton.icon(
                icon: const Icon(Icons.schedule_rounded, size: 16),
                label: Text('Start $_startLabel'),
                onPressed: () async {
                  final t = await showTimePicker(context: context, initialTime: _start);
                  if (t != null) setState(() => _start = t);
                },
              ),
            ),
          ]),
          const SizedBox(height: 6),
          Text('Times are in the city\'s local time.', style: AppTheme.sans(fontSize: 11.5, color: AppTheme.slateText)),
          const SizedBox(height: 18),
          Text('How long', style: AppTheme.sans(fontWeight: FontWeight.w700)),
          const SizedBox(height: 6),
          Wrap(spacing: 8, runSpacing: 6, children: [
            for (final e in tripDurations.entries)
              ChoiceChip(
                label: Text(e.value),
                selected: _duration == e.key,
                onSelected: (_) {
                  setState(() => _duration = e.key);
                  _requote();
                },
              ),
          ]),
          const SizedBox(height: 18),
          Row(children: [
            Text('People', style: AppTheme.sans(fontWeight: FontWeight.w700)),
            const Spacer(),
            IconButton(
              onPressed: _party > 1
                  ? () {
                      setState(() => _party--);
                      _requote();
                    }
                  : null,
              icon: const Icon(Icons.remove_circle_outline),
            ),
            Text('$_party', style: AppTheme.sans(fontSize: 16, fontWeight: FontWeight.bold)),
            IconButton(
              onPressed: _party < 6
                  ? () {
                      setState(() => _party++);
                      _requote();
                    }
                  : null,
              icon: const Icon(Icons.add_circle_outline),
            ),
          ]),
          const SizedBox(height: 10),
          TextField(
            controller: _note,
            maxLines: 3,
            maxLength: 1000,
            decoration: const InputDecoration(
              labelText: 'Message for your buddy (optional)',
              hintText: 'What you want to see, where to meet, anything they should know',
              border: OutlineInputBorder(),
            ),
          ),
          const SizedBox(height: 12),
          Container(
            padding: const EdgeInsets.all(16),
            decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(16), border: Border.all(color: AppTheme.softBorder)),
            child: _quoting && q == null
                ? const Center(child: CircularProgressIndicator())
                : q == null
                    ? Text('Price unavailable', style: AppTheme.sans(color: AppTheme.slateText))
                    : Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          _line('${q.hourlyRate.label} × ${q.hours % 1 == 0 ? q.hours.toInt() : q.hours} hours', q.base.label),
                          if (!q.partySurcharge.isZero) _line('Group of $_party', q.partySurcharge.label),
                          const Divider(),
                          _line('Total', q.total.label, bold: true),
                          if (q.note.isNotEmpty) ...[
                            const SizedBox(height: 6),
                            Text(q.note, style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
                          ],
                        ],
                      ),
          ),
          const SizedBox(height: 10),
          Text(
            'You pay only after ${widget.buddyName} accepts. If they don\'t answer in time, the request expires at no cost.',
            style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText, height: 1.4),
          ),
          const SizedBox(height: 20),
          BusyButton(text: 'Send request', busy: _busy, onPressed: _send),
        ],
      ),
    );
  }

  Widget _line(String label, String value, {bool bold = false}) => Padding(
        padding: const EdgeInsets.symmetric(vertical: 3),
        child: Row(children: [
          Expanded(child: Text(label, style: AppTheme.sans(fontWeight: bold ? FontWeight.w800 : FontWeight.w500))),
          Text(value, style: AppTheme.sans(fontWeight: bold ? FontWeight.w800 : FontWeight.w600, color: bold ? AppTheme.primaryOrange : AppTheme.darkNavy)),
        ]),
      );
}
