import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/catalog_api.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/form_widgets.dart';
import '../../web/responsive.dart';

/// Asks when and for how long, then puts a place or experience (optionally
/// with a buddy) in the trip cart. Returns true when it was added.
Future<bool> showAddToTripSheet(
  BuildContext context, {
  required String title,
  String? placeId,
  String? experienceId,
  String? buddyId,
  String? buddyName,
}) async {
  final added = await showAppSheet<bool>(
    context: context,
    isScrollControlled: true,
    backgroundColor: Colors.white,
    shape: const RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(24))),
    builder: (_) => _AddToTripSheet(
      title: title,
      placeId: placeId,
      experienceId: experienceId,
      buddyId: buddyId,
      buddyName: buddyName,
    ),
  );
  return added ?? false;
}

class _AddToTripSheet extends StatefulWidget {
  const _AddToTripSheet({required this.title, this.placeId, this.experienceId, this.buddyId, this.buddyName});
  final String title;
  final String? placeId;
  final String? experienceId;
  final String? buddyId;
  final String? buddyName;

  @override
  State<_AddToTripSheet> createState() => _AddToTripSheetState();
}

class _AddToTripSheetState extends State<_AddToTripSheet> {
  DateTime _date = DateTime.now().add(const Duration(days: 1));
  TimeOfDay _start = const TimeOfDay(hour: 9, minute: 0);
  String _duration = 'three_to_five_hours';
  int _travellers = 1;
  final _note = TextEditingController();
  bool _busy = false;
  String? _error;

  @override
  void dispose() {
    _note.dispose();
    super.dispose();
  }

  String get _startLabel => '${_start.hour.toString().padLeft(2, '0')}:${_start.minute.toString().padLeft(2, '0')}';

  Future<void> _add() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await CatalogApi(Session.of(context).api).addToCart(
        placeId: widget.placeId,
        experienceId: widget.experienceId,
        buddyId: widget.buddyId,
        date: _date,
        start: _startLabel,
        tripDuration: _duration,
        travellers: _travellers,
        note: _note.text.trim(),
      );
      if (mounted) Navigator.pop(context, true);
    } on ApiException catch (e) {
      setState(() => _error = e.fieldErrors.isEmpty ? e.message : e.fieldErrors.values.first);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: EdgeInsets.fromLTRB(20, 20, 20, 20 + MediaQuery.of(context).viewInsets.bottom),
      child: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text('Add to my trip', style: AppTheme.serif(fontSize: 20, fontWeight: FontWeight.bold)),
            const SizedBox(height: 4),
            Text(
              widget.buddyName == null ? widget.title : '${widget.title} with ${widget.buddyName}',
              style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText),
            ),
            const SizedBox(height: 16),
            ErrorBanner(_error),
            Row(
              children: [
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
              ],
            ),
            const SizedBox(height: 14),
            Text('How long', style: AppTheme.sans(fontSize: 13, fontWeight: FontWeight.w700)),
            const SizedBox(height: 6),
            Wrap(
              spacing: 8,
              runSpacing: 6,
              children: [
                for (final e in tripDurations.entries)
                  ChoiceChip(label: Text(e.value), selected: _duration == e.key, onSelected: (_) => setState(() => _duration = e.key)),
              ],
            ),
            const SizedBox(height: 14),
            Row(
              children: [
                Text('Travellers', style: AppTheme.sans(fontSize: 13, fontWeight: FontWeight.w700)),
                const Spacer(),
                IconButton(
                  onPressed: _travellers > 1 ? () => setState(() => _travellers--) : null,
                  icon: const Icon(Icons.remove_circle_outline),
                ),
                Text('$_travellers', style: AppTheme.sans(fontSize: 15, fontWeight: FontWeight.bold)),
                IconButton(
                  onPressed: _travellers < 6 ? () => setState(() => _travellers++) : null,
                  icon: const Icon(Icons.add_circle_outline),
                ),
              ],
            ),
            TextField(
              controller: _note,
              maxLength: 300,
              decoration: const InputDecoration(labelText: 'Note for your buddy (optional)', border: OutlineInputBorder()),
            ),
            const SizedBox(height: 8),
            BusyButton(text: 'Add to trip', busy: _busy, onPressed: _add),
          ],
        ),
      ),
    );
  }
}
