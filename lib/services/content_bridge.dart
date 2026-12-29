import 'package:flutter/foundation.dart';

import '../api/api_error.dart';
import '../api/catalog_api.dart';
import '../models/trip_cart_item.dart';
import '../models/wishlist_store.dart';
import '../session/session.dart';

/// Connects the screens ported from the content app (reels, Explore map,
/// plan-a-trip) to this app's own backend.
///
/// Those screens keep their own in-memory cart ([TripCartStore]) and wishlist
/// ([WishlistStore]) and know places only by name. Their files stay as they
/// are upstream, so they can keep being merged from it; instead, this class
/// watches both stores and repeats each change on the TravelBuddy API: an
/// item added to the cart becomes an item in the traveller's server cart, a
/// saved place is saved to their wishlist. A place the catalog doesn't have
/// stays in the local store only.
class ContentBridge {
  ContentBridge._();

  static Session? _session;
  static Set<String> _cartIds = {};
  static Set<String> _savedTitles = {};
  static final Map<String, Future<CatalogMatch?>> _matches = {};
  static final Set<Future<void>> _inFlight = {};

  /// Completes when every cart and wishlist change so far has reached the
  /// server (or failed), so a screen can show the server cart up to date.
  static Future<void> idle() => Future.wait(_inFlight.toList());

  static void _track(Future<void> f) {
    _inFlight.add(f);
    f.whenComplete(() => _inFlight.remove(f));
  }

  /// The last item that could not be added to the server cart, for the cart
  /// screen to explain. Null when everything went through.
  static final ValueNotifier<String?> lastProblem = ValueNotifier(null);

  /// Called once, after the session is created.
  static void attach(Session session) {
    if (identical(_session, session)) return;
    _session?.removeListener(_onSessionChanged);
    if (_session == null) {
      TripCartStore.instance.itemsNotifier.addListener(_onCartChanged);
      WishlistStore.instance.itemsNotifier.addListener(_onWishlistChanged);
    }
    _session = session;
    _cartIds = {for (final i in TripCartStore.instance.items) i.id};
    _savedTitles = {for (final d in WishlistStore.instance.items) d.title};
    _matches.clear();
    session.addListener(_onSessionChanged);
  }

  static bool _wasSignedIn = false;

  static void _onSessionChanged() {
    final signedIn = _session?.isSignedIn ?? false;
    if (_wasSignedIn && !signedIn) {
      // A different traveller may sign in next: start them empty.
      TripCartStore.instance.clear();
      WishlistStore.instance.clear();
      _matches.clear();
    }
    _wasSignedIn = signedIn;
  }

  static CatalogApi? get _api {
    final s = _session;
    return s != null && s.isSignedIn ? CatalogApi(s.api) : null;
  }

  /// The catalog place or experience called [title], or null.
  static Future<CatalogMatch?> match(String title) {
    final api = _api;
    if (api == null) return Future.value();
    final key = title.trim().toLowerCase();
    return _matches[key] ??= () async {
      try {
        final (places, experiences, _) = await api.search(CatalogApi.citySlug, title.trim());
        bool same(String n) => n.trim().toLowerCase() == key;
        for (final p in places) {
          if (same(p.name)) return CatalogMatch(placeId: p.id, name: p.name);
        }
        for (final e in experiences) {
          if (same(e.title)) return CatalogMatch(experienceId: e.id, name: e.title);
        }
        // No exact name: take the best place hit when there is just one.
        if (places.length == 1) return CatalogMatch(placeId: places.first.id, name: places.first.name);
        return null;
      } on ApiException {
        _matches.remove(key); // Try again next time.
        return null;
      }
    }();
  }

  static void _onCartChanged() {
    final items = TripCartStore.instance.items;
    final ids = {for (final i in items) i.id};
    final added = items.where((i) => !_cartIds.contains(i.id)).toList();
    _cartIds = ids;
    for (final item in added) {
      _track(_addToServerCart(item));
    }
  }

  static Future<void> _addToServerCart(TripCartItem item) async {
    final api = _api;
    if (api == null) return;
    final m = await match(item.title);
    if (m == null) {
      lastProblem.value = '${item.title} can’t be booked in the app yet.';
      return;
    }
    try {
      await api.addToCart(
        placeId: m.placeId,
        experienceId: m.experienceId,
        date: item.startDate ?? DateTime.now(),
        start: start24h(item.timeslot),
        tripDuration: 'three_to_five_hours',
        travellers: (item.adults + item.children).clamp(1, 20),
        note: item.guestSummary,
      );
      lastProblem.value = null;
    } on ApiException catch (e) {
      lastProblem.value = '${item.title}: ${e.message}';
    }
  }

  static void _onWishlistChanged() {
    final titles = {for (final d in WishlistStore.instance.items) d.title};
    final added = titles.difference(_savedTitles);
    final removed = _savedTitles.difference(titles);
    _savedTitles = titles;
    for (final t in added) {
      _track(_save(t, true));
    }
    for (final t in removed) {
      _track(_save(t, false));
    }
  }

  static Future<void> _save(String title, bool save) async {
    final api = _api;
    if (api == null) return;
    final m = await match(title);
    if (m == null) return;
    try {
      if (save) {
        await api.save(placeId: m.placeId, experienceId: m.experienceId);
        CatalogApi.savedIds.add(m.id);
      } else {
        await api.unsave(placeId: m.placeId, experienceId: m.experienceId);
        CatalogApi.savedIds.remove(m.id);
      }
    } on ApiException {
      // The local wishlist still has it; the server one catches up next time.
    }
  }

  /// "01:00 PM" -> "13:00". Unknown formats give null (the server picks).
  @visibleForTesting
  static String? start24h(String slot) {
    final m = RegExp(r'^(\d{1,2}):(\d{2})\s*([AaPp][Mm])?$').firstMatch(slot.trim());
    if (m == null) return null;
    var h = int.parse(m.group(1)!);
    final min = m.group(2)!;
    final ampm = m.group(3)?.toUpperCase();
    if (ampm == 'PM' && h < 12) h += 12;
    if (ampm == 'AM' && h == 12) h = 0;
    if (h > 23) return null;
    return '${h.toString().padLeft(2, '0')}:$min';
  }
}

/// A catalog place or experience found for a name from the content app.
class CatalogMatch {
  const CatalogMatch({this.placeId, this.experienceId, required this.name});
  final String? placeId;
  final String? experienceId;
  final String name;
  String get id => placeId ?? experienceId!;
}
