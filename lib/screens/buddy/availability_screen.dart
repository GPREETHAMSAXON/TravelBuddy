import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/buddy_api.dart';
import '../../api/profile_api.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';

/// Weekly hours (in the city's time) plus one-off days off or extra hours.
class AvailabilityScreen extends StatefulWidget {
  const AvailabilityScreen({super.key});
  @override
  State<AvailabilityScreen> createState() => _AvailabilityScreenState();
}

class _AvailabilityScreenState extends State<AvailabilityScreen> {
  static const _days = {'mon': 'Monday', 'tue': 'Tuesday', 'wed': 'Wednesday', 'thu': 'Thursday', 'fri': 'Friday', 'sat': 'Saturday', 'sun': 'Sunday'};

  String _tz = '';
  final Map<String, List<(String, String)>> _weekly = {};
  List<AvailabilityException> _exceptions = const [];
  bool _loading = true;
  bool _dirty = false;
  bool _saving = false;
  String? _error;

  BuddyApi get _api => BuddyApi(Session.of(context).api);

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  Future<void> _load() async {
    try {
      final (tz, slots, ex) = await _api.availability();
      setState(() {
        _tz = tz;
        _weekly.clear();
        for (final s in slots) {
          _weekly.putIfAbsent(s['day']!, () => []).add((s['start']!, s['end']!));
        }
        _exceptions = ex;
        _dirty = false;
        _error = null;
      });
    } on ApiException catch (e) {
      setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  static String _fmt(TimeOfDay t) => '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}';

  Future<(String, String)?> _pickRange([(String, String)? initial]) async {
    TimeOfDay parse(String s) => TimeOfDay(hour: int.parse(s.split(':')[0]), minute: int.parse(s.split(':')[1]));
    final start = await showTimePicker(context: context, initialTime: initial == null ? const TimeOfDay(hour: 9, minute: 0) : parse(initial.$1), helpText: 'From');
    if (start == null || !mounted) return null;
    final end = await showTimePicker(context: context, initialTime: initial == null ? const TimeOfDay(hour: 17, minute: 0) : parse(initial.$2), helpText: 'Until');
    if (end == null) return null;
    if (end.hour * 60 + end.minute <= start.hour * 60 + start.minute) {
      if (mounted) ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('The end must be after the start.')));
      return null;
    }
    return (_fmt(start), _fmt(end));
  }

  Future<void> _saveWeekly() async {
    setState(() => _saving = true);
    final messenger = ScaffoldMessenger.of(context);
    try {
      await ProfileApi(Session.of(context).api).putWeeklyAvailability([
        for (final d in _days.keys)
          for (final s in _weekly[d] ?? const <(String, String)>[]) {'day': d, 'start': s.$1, 'end': s.$2},
      ]);
      setState(() => _dirty = false);
      messenger.showSnackBar(const SnackBar(content: Text('Hours saved')));
    } on ApiException catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(e.fieldErrors.isEmpty ? e.message : e.fieldErrors.values.first)));
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  Future<void> _addException() async {
    final date = await showDatePicker(
      context: context,
      initialDate: DateTime.now().add(const Duration(days: 1)),
      firstDate: DateTime.now(),
      lastDate: DateTime.now().add(const Duration(days: 365)),
      helpText: 'Which day?',
    );
    if (date == null || !mounted) return;
    final kind = await showDialog<bool>(
      context: context,
      builder: (ctx) => SimpleDialog(
        title: const Text('That day I am…'),
        children: [
          SimpleDialogOption(onPressed: () => Navigator.pop(ctx, false), child: const Text('Not available (day off)')),
          SimpleDialogOption(onPressed: () => Navigator.pop(ctx, true), child: const Text('Available at extra hours')),
        ],
      ),
    );
    if (kind == null) return;
    (String, String)? range;
    if (kind) {
      range = await _pickRange();
      if (range == null) return;
    }
    if (!mounted) return;
    final messenger = ScaffoldMessenger.of(context);
    try {
      await _api.addException(date: date, available: kind, start: range?.$1, end: range?.$2);
      _load();
    } on ApiException catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(e.message)));
    }
  }

  @override
  Widget build(BuildContext context) {
    return PopScope(
      canPop: !_dirty,
      onPopInvokedWithResult: (didPop, _) async {
        if (didPop) return;
        final leave = await showDialog<bool>(
          context: context,
          builder: (ctx) => AlertDialog(
            title: const Text('Discard changes?'),
            content: const Text('Your new hours are not saved.'),
            actions: [
              TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Keep editing')),
              TextButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('Discard')),
            ],
          ),
        );
        if (leave == true && context.mounted) {
          setState(() => _dirty = false);
          Navigator.of(context).pop();
        }
      },
      child: Scaffold(
        backgroundColor: AppTheme.creamBg,
        appBar: AppBar(
          backgroundColor: AppTheme.creamBg,
          foregroundColor: AppTheme.darkNavy,
          title: const Text('My hours'),
          actions: [
            if (_dirty)
              TextButton(onPressed: _saving ? null : _saveWeekly, child: _saving ? const Text('Saving…') : const Text('Save')),
          ],
        ),
        body: _loading
            ? const Center(child: CircularProgressIndicator())
            : _error != null
                ? LoadError(message: _error!, onRetry: _load)
                : ListView(
                    padding: const EdgeInsets.fromLTRB(16, 4, 16, 40),
                    children: [
                      Text('Times are in $_tz.', style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
                      const SizedBox(height: 8),
                      for (final d in _days.entries)
                        Card(
                          child: Padding(
                            padding: const EdgeInsets.fromLTRB(14, 8, 8, 8),
                            child: Row(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                SizedBox(
                                  width: 92,
                                  child: Padding(
                                    padding: const EdgeInsets.only(top: 10),
                                    child: Text(d.value, style: AppTheme.sans(fontWeight: FontWeight.w700)),
                                  ),
                                ),
                                Expanded(
                                  child: Wrap(
                                    spacing: 6,
                                    runSpacing: 4,
                                    children: [
                                      for (final s in _weekly[d.key] ?? const <(String, String)>[])
                                        InputChip(
                                          label: Text('${s.$1}–${s.$2}'),
                                          onPressed: () async {
                                            final r = await _pickRange(s);
                                            if (r == null) return;
                                            setState(() {
                                              final list = _weekly[d.key]!;
                                              list[list.indexOf(s)] = r;
                                              _dirty = true;
                                            });
                                          },
                                          onDeleted: () => setState(() {
                                            _weekly[d.key]!.remove(s);
                                            _dirty = true;
                                          }),
                                        ),
                                      if ((_weekly[d.key] ?? const []).isEmpty)
                                        Padding(
                                          padding: const EdgeInsets.only(top: 10),
                                          child: Text('Off', style: AppTheme.sans(color: AppTheme.slateText)),
                                        ),
                                    ],
                                  ),
                                ),
                                IconButton(
                                  tooltip: 'Add hours',
                                  onPressed: () async {
                                    final r = await _pickRange();
                                    if (r == null) return;
                                    setState(() {
                                      _weekly.putIfAbsent(d.key, () => []).add(r);
                                      _dirty = true;
                                    });
                                  },
                                  icon: const Icon(Icons.add_circle_outline_rounded),
                                ),
                              ],
                            ),
                          ),
                        ),
                      const SizedBox(height: 16),
                      Row(children: [
                        Expanded(child: Text('Days off and extra hours', style: AppTheme.serif(fontSize: 17, fontWeight: FontWeight.bold))),
                        TextButton.icon(onPressed: _addException, icon: const Icon(Icons.add_rounded), label: const Text('Add')),
                      ]),
                      if (_exceptions.isEmpty) Text('None planned.', style: AppTheme.sans(color: AppTheme.slateText)),
                      for (final e in _exceptions)
                        ListTile(
                          contentPadding: EdgeInsets.zero,
                          leading: Icon(e.available ? Icons.event_available_rounded : Icons.event_busy_rounded,
                              color: e.available ? AppTheme.successGreen : AppTheme.primaryRed),
                          title: Text(e.date),
                          subtitle: Text(e.available ? 'Available ${e.start}–${e.end}' : 'Day off'),
                          trailing: IconButton(
                            icon: const Icon(Icons.delete_outline_rounded),
                            onPressed: () async {
                              final messenger = ScaffoldMessenger.of(context);
                              try {
                                await _api.removeException(e.id);
                                _load();
                              } on ApiException catch (err) {
                                messenger.showSnackBar(SnackBar(content: Text(err.message)));
                              }
                            },
                          ),
                        ),
                    ],
                  ),
      ),
    );
  }
}
