import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/catalog_api.dart';
import '../../api/reference.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import 'buddy_profile_screen.dart';
import '../../web/responsive.dart';

/// The Buddies tab: who can show you around on a given day, best match
/// first. [placeId] narrows to buddies who cover that place.
class BuddiesTab extends StatefulWidget {
  const BuddiesTab({
    super.key,
    this.placeId,
    this.experienceId,
    this.cartItemId,
    this.initialDate,
    this.initialStart,
    this.initialDuration,
  });
  final String? placeId;
  final String? experienceId;

  /// Choosing a buddy for an item already in the trip cart.
  final String? cartItemId;
  final DateTime? initialDate;
  final String? initialStart; // "HH:MM"
  final String? initialDuration;

  @override
  State<BuddiesTab> createState() => _BuddiesTabState();
}

class _BuddiesTabState extends State<BuddiesTab> {
  DateTime? _date;
  TimeOfDay? _start;
  String? _duration;
  String _gender = 'any';
  final Set<String> _languages = {};

  final List<BuddyCard> _items = [];
  String? _cursor;
  bool _loading = true;
  bool _loadingMore = false;
  String? _error;
  Reference? _ref;
  final _scroll = ScrollController();

  @override
  void initState() {
    super.initState();
    _date = widget.initialDate;
    _duration = widget.initialDuration;
    final s = widget.initialStart;
    if (s != null && s.contains(':')) {
      final parts = s.split(':');
      _start = TimeOfDay(hour: int.tryParse(parts[0]) ?? 9, minute: int.tryParse(parts[1]) ?? 0);
    } else if (_date != null) {
      _start = const TimeOfDay(hour: 9, minute: 0);
    }
    _scroll.addListener(() {
      if (_scroll.position.pixels > _scroll.position.maxScrollExtent - 300) _more();
    });
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  CatalogApi get _api => CatalogApi(Session.of(context, listen: false).api);

  String? get _startLabel =>
      _start == null ? null : '${_start!.hour.toString().padLeft(2, '0')}:${_start!.minute.toString().padLeft(2, '0')}';

  Future<(List<BuddyCard>, String?)> _fetch(String? cursor) => _api.buddies(
        CatalogApi.citySlug,
        date: _date,
        start: _date == null ? null : _startLabel,
        duration: _date == null ? null : _duration,
        languages: _languages.toList(),
        gender: _gender == 'any' ? null : _gender,
        placeId: widget.placeId,
        cursor: cursor,
      );

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      _ref ??= await Reference.load(Session.of(context, listen: false).api);
      final (items, next) = await _fetch(null);
      setState(() {
        _items
          ..clear()
          ..addAll(items);
        _cursor = next;
      });
    } on ApiException catch (e) {
      setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _more() async {
    if (_cursor == null || _loadingMore || _loading) return;
    setState(() => _loadingMore = true);
    try {
      final (items, next) = await _fetch(_cursor);
      setState(() {
        _items.addAll(items);
        _cursor = next;
      });
    } on ApiException {
      // Leave the list as it is; scrolling again retries.
    } finally {
      if (mounted) setState(() => _loadingMore = false);
    }
  }

  Future<void> _openFilters() async {
    final ref = _ref;
    await showAppSheet<void>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.white,
      shape: const RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(24))),
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, set) => Padding(
          padding: const EdgeInsets.fromLTRB(20, 20, 20, 28),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('Filters', style: AppTheme.serif(fontSize: 20, fontWeight: FontWeight.bold)),
              const SizedBox(height: 14),
              Text('Buddy', style: AppTheme.sans(fontWeight: FontWeight.w700)),
              const SizedBox(height: 6),
              Wrap(spacing: 8, children: [
                for (final g in const {'any': 'Anyone', 'female': 'Women', 'male': 'Men'}.entries)
                  ChoiceChip(label: Text(g.value), selected: _gender == g.key, onSelected: (_) => set(() => _gender = g.key)),
              ]),
              if (ref != null) ...[
                const SizedBox(height: 14),
                Text('Speaks', style: AppTheme.sans(fontWeight: FontWeight.w700)),
                const SizedBox(height: 6),
                Wrap(spacing: 8, runSpacing: 6, children: [
                  for (final l in ref.list('languages'))
                    FilterChip(
                      label: Text(l.label),
                      selected: _languages.contains(l.code),
                      onSelected: (on) => set(() => on ? _languages.add(l.code) : _languages.remove(l.code)),
                    ),
                ]),
              ],
              const SizedBox(height: 20),
              SizedBox(
                width: double.infinity,
                child: FilledButton(
                  style: FilledButton.styleFrom(backgroundColor: AppTheme.primaryOrange),
                  onPressed: () => Navigator.pop(ctx),
                  child: const Text('Show buddies'),
                ),
              ),
            ],
          ),
        ),
      ),
    );
    _load();
  }

  Future<void> _pickWhen() async {
    final d = await showDatePicker(
      context: context,
      initialDate: _date ?? DateTime.now().add(const Duration(days: 1)),
      firstDate: DateTime.now(),
      lastDate: DateTime.now().add(const Duration(days: 180)),
      helpText: 'Which day?',
    );
    if (d == null || !mounted) return;
    final t = await showTimePicker(
      context: context,
      initialTime: _start ?? const TimeOfDay(hour: 9, minute: 0),
      helpText: 'Start time',
    );
    setState(() {
      _date = d;
      _start = t ?? const TimeOfDay(hour: 9, minute: 0);
      _duration ??= 'three_to_five_hours';
    });
    _load();
  }

  @override
  Widget build(BuildContext context) {
    final ref = _ref;
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
          child: Row(
            children: [
              Expanded(
                child: OutlinedButton.icon(
                  icon: const Icon(Icons.event_available_rounded, size: 18),
                  label: Text(
                    _date == null ? 'Any day' : '${_date!.day}/${_date!.month} · $_startLabel',
                    overflow: TextOverflow.ellipsis,
                  ),
                  onPressed: _pickWhen,
                ),
              ),
              if (_date != null)
                IconButton(
                  tooltip: 'Any day',
                  onPressed: () {
                    setState(() {
                      _date = null;
                      _start = null;
                      _duration = null;
                    });
                    _load();
                  },
                  icon: const Icon(Icons.close_rounded),
                ),
              const SizedBox(width: 8),
              IconButton.filledTonal(onPressed: _openFilters, icon: const Icon(Icons.tune_rounded)),
            ],
          ),
        ),
        if (_date != null)
          SizedBox(
            height: 44,
            child: ListView(
              scrollDirection: Axis.horizontal,
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 4),
              children: [
                for (final e in tripDurations.entries)
                  Padding(
                    padding: const EdgeInsets.only(right: 8),
                    child: ChoiceChip(
                      label: Text(e.value),
                      selected: _duration == e.key,
                      onSelected: (_) {
                        setState(() => _duration = e.key);
                        _load();
                      },
                    ),
                  ),
              ],
            ),
          ),
        Expanded(
          child: _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? LoadError(message: _error!, onRetry: _load)
                  : _items.isEmpty
                      ? EmptyState(
                          icon: Icons.people_outline_rounded,
                          title: 'No buddies match yet',
                          message: _date == null
                              ? 'Verified buddies in this city will show up here.'
                              : 'Nobody is free then. Try another time or a shorter trip.',
                        )
                      : RefreshIndicator(
                          onRefresh: _load,
                          child: ListView.builder(
                            controller: _scroll,
                            padding: const EdgeInsets.only(top: 6, bottom: 120),
                            itemCount: _items.length + (_loadingMore ? 1 : 0),
                            itemBuilder: (context, i) {
                              if (i >= _items.length) {
                                return const Padding(padding: EdgeInsets.all(16), child: Center(child: CircularProgressIndicator()));
                              }
                              final b = _items[i];
                              return BuddyRow(
                                buddy: b,
                                languageLabels: ref?.labels('languages', b.languages) ?? const [],
                                onTap: () => Navigator.of(context).push(MaterialPageRoute(
                                  builder: (_) => BuddyProfileScreen(
                                    buddyId: b.id,
                                    preview: b,
                                    date: _date,
                                    start: _startLabel,
                                    duration: _duration,
                                    placeId: widget.placeId,
                                    experienceId: widget.experienceId,
                                    cartItemId: widget.cartItemId,
                                  ),
                                )),
                              );
                            },
                          ),
                        ),
        ),
      ],
    );
  }
}
