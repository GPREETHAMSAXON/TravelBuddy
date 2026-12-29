import 'dart:async';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/catalog_api.dart';
import '../../api/reference.dart';
import '../../services/location.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import 'buddy_profile_screen.dart';
import 'place_screen.dart';

/// Search places, experiences and verified buddies in the current city.
/// The server forgives typos ("rushikonda", "rishikonda").
class SearchScreen extends StatefulWidget {
  const SearchScreen({super.key, this.initial = ''});
  final String initial;

  @override
  State<SearchScreen> createState() => _SearchScreenState();
}

class _SearchScreenState extends State<SearchScreen> {
  late final TextEditingController _q = TextEditingController(text: widget.initial);
  Timer? _debounce;
  bool _loading = false;
  String? _error;
  List<Place> _places = const [];
  List<Experience> _experiences = const [];
  List<BuddyCard> _buddies = const [];
  Reference? _ref;
  int _seq = 0;

  @override
  void initState() {
    super.initState();
    if (widget.initial.trim().length >= 2) WidgetsBinding.instance.addPostFrameCallback((_) => _search());
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _q.dispose();
    super.dispose();
  }

  void _changed(String _) {
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 350), _search);
  }

  Future<void> _search() async {
    final q = _q.text.trim();
    if (q.length < 2) {
      setState(() {
        _places = const [];
        _experiences = const [];
        _buddies = const [];
        _error = null;
      });
      return;
    }
    final seq = ++_seq;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final api = Session.of(context).api;
      _ref ??= await Reference.load(api);
      final (p, e, b) = await CatalogApi(api).search(CatalogApi.citySlug, q, near: LocationService.last);
      if (seq != _seq || !mounted) return;
      setState(() {
        _places = p;
        _experiences = e;
        _buddies = b;
      });
    } on ApiException catch (e) {
      if (seq == _seq && mounted) setState(() => _error = e.message);
    } finally {
      if (seq == _seq && mounted) setState(() => _loading = false);
    }
  }

  Widget _heading(String t) => Padding(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 4),
        child: Text(t, style: AppTheme.serif(fontSize: 16, fontWeight: FontWeight.bold)),
      );

  @override
  Widget build(BuildContext context) {
    final empty = _places.isEmpty && _experiences.isEmpty && _buddies.isEmpty;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(
        backgroundColor: AppTheme.creamBg,
        foregroundColor: AppTheme.darkNavy,
        titleSpacing: 0,
        title: TextField(
          controller: _q,
          autofocus: true,
          onChanged: _changed,
          onSubmitted: (_) => _search(),
          textInputAction: TextInputAction.search,
          decoration: const InputDecoration(hintText: 'Beaches, temples, a buddy…', border: InputBorder.none),
        ),
        bottom: _loading ? const PreferredSize(preferredSize: Size.fromHeight(2), child: LinearProgressIndicator(minHeight: 2)) : null,
      ),
      body: _error != null
          ? LoadError(message: _error!, onRetry: _search)
          : empty
              ? EmptyState(
                  icon: Icons.search_rounded,
                  title: _q.text.trim().length < 2 ? 'What are you looking for?' : 'Nothing found',
                  message: _q.text.trim().length < 2 ? 'Search places, trips and buddies.' : 'Try another word or spelling.',
                )
              : ListView(
                  padding: const EdgeInsets.only(bottom: 40),
                  children: [
                    if (_places.isNotEmpty) _heading('Places'),
                    for (final p in _places) PlaceRow(place: p, onTap: () => openPlace(context, p)),
                    if (_experiences.isNotEmpty) _heading('Trips'),
                    for (final e in _experiences) ExperienceRow(experience: e, onTap: () => openExperience(context, e)),
                    if (_buddies.isNotEmpty) _heading('Buddies'),
                    for (final b in _buddies)
                      BuddyRow(
                        buddy: b,
                        languageLabels: _ref?.labels('languages', b.languages) ?? const [],
                        onTap: () => Navigator.of(context).push(
                          MaterialPageRoute(builder: (_) => BuddyProfileScreen(buddyId: b.id, preview: b)),
                        ),
                      ),
                  ],
                ),
    );
  }
}

/// "See all": every place (optionally one category), or every experience.
class PlaceListScreen extends StatefulWidget {
  const PlaceListScreen({super.key, required this.title, this.category, this.sort = 'trending'});
  final String title;
  final String? category;
  final String sort;

  @override
  State<PlaceListScreen> createState() => _PlaceListScreenState();
}

class _PlaceListScreenState extends State<PlaceListScreen> {
  final List<Place> _items = [];
  String? _cursor;
  bool _loading = true;
  bool _more = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load(reset: true));
  }

  Future<void> _load({bool reset = false}) async {
    if (!reset && (_cursor == null || _more)) return;
    setState(() {
      if (reset) _loading = true;
      _more = !reset;
      _error = null;
    });
    try {
      final near = LocationService.last;
      final (items, next) = await CatalogApi(Session.of(context).api).places(
        CatalogApi.citySlug,
        category: widget.category,
        near: near,
        sort: widget.sort == 'distance' && near == null ? 'trending' : widget.sort,
        cursor: reset ? null : _cursor,
      );
      setState(() {
        if (reset) _items.clear();
        _items.addAll(items);
        _cursor = next;
      });
    } on ApiException catch (e) {
      setState(() => _error = e.message);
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
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(backgroundColor: AppTheme.creamBg, foregroundColor: AppTheme.darkNavy, title: Text(widget.title)),
      body: _loading
          ? const Center(child: CircularProgressIndicator())
          : _error != null && _items.isEmpty
              ? LoadError(message: _error!, onRetry: () => _load(reset: true))
              : _items.isEmpty
                  ? const EmptyState(icon: Icons.place_outlined, title: 'Nothing here yet')
                  : NotificationListener<ScrollNotification>(
                      onNotification: (n) {
                        if (n.metrics.pixels > n.metrics.maxScrollExtent - 300) _load();
                        return false;
                      },
                      child: ListView.builder(
                        itemCount: _items.length + (_cursor != null ? 1 : 0),
                        itemBuilder: (context, i) => i >= _items.length
                            ? const Padding(padding: EdgeInsets.all(16), child: Center(child: CircularProgressIndicator()))
                            : PlaceRow(place: _items[i], onTap: () => openPlace(context, _items[i])),
                      ),
                    ),
    );
  }
}

class ExperienceListScreen extends StatelessWidget {
  const ExperienceListScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final api = CatalogApi(Session.of(context).api);
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(backgroundColor: AppTheme.creamBg, foregroundColor: AppTheme.darkNavy, title: const Text('Experiences')),
      body: Loader<List<Experience>>(
        load: () => api.experiences(CatalogApi.citySlug),
        builder: (context, items, _) => items.isEmpty
            ? const EmptyState(icon: Icons.map_outlined, title: 'No experiences yet')
            : ListView(children: [for (final e in items) ExperienceRow(experience: e, onTap: () => openExperience(context, e))]),
      ),
    );
  }
}
