import 'api_client.dart';
import 'money.dart';

Map<String, dynamic> _m(Object? o) => (o as Map).cast<String, dynamic>();
List<T> _list<T>(Object? o, T Function(Map<String, dynamic>) f) =>
    [for (final x in (o as List?) ?? const []) if (x is Map) f(x.cast<String, dynamic>())];
double? _d(Object? o) => o is num ? o.toDouble() : null;

class LatLng {
  const LatLng(this.lat, this.lng);
  final double lat;
  final double lng;
  static LatLng? fromJson(Object? o) => o is Map ? LatLng(_d(o['lat']) ?? 0, _d(o['lng']) ?? 0) : null;
  String get query => '${lat.toStringAsFixed(5)},${lng.toStringAsFixed(5)}';
}

/// A photo: a bundled app asset (seed data), or a URL.
class CatalogImage {
  const CatalogImage({this.url, this.thumbUrl, this.asset});
  final String? url;
  final String? thumbUrl;
  final String? asset;
  static CatalogImage fromJson(Object? o) => o is Map
      ? CatalogImage(url: o['url'] as String?, thumbUrl: o['thumbUrl'] as String?, asset: o['asset'] as String?)
      : const CatalogImage();
}

class PlaceCategory {
  const PlaceCategory(this.slug, this.name, this.icon);
  final String slug;
  final String name;
  final String icon;
  static PlaceCategory fromJson(Map<String, dynamic> j) =>
      PlaceCategory(j['slug'] as String? ?? '', j['name'] as String? ?? '', j['icon'] as String? ?? '');
}

class City {
  City({required this.id, required this.slug, required this.name, required this.state, this.center, this.emergencyNumber, this.policeControlRoom});
  final String id;
  final String slug;
  final String name;
  final String state;
  final LatLng? center;
  final String? emergencyNumber;
  final String? policeControlRoom;
  static City fromJson(Map<String, dynamic> j) => City(
        id: j['id'] as String? ?? '',
        slug: j['slug'] as String,
        name: j['name'] as String? ?? j['slug'] as String,
        state: j['state'] as String? ?? '',
        center: LatLng.fromJson(j['center']),
        emergencyNumber: j['emergencyNumber'] as String?,
        policeControlRoom: j['policeControlRoom'] as String?,
      );
}

class Place {
  Place({
    required this.id,
    required this.citySlug,
    required this.name,
    required this.category,
    required this.tagline,
    required this.shortDescription,
    required this.description,
    required this.location,
    required this.address,
    required this.image,
    required this.priceFrom,
    required this.priceNote,
    required this.featuredTag,
    required this.distanceKm,
    required this.rating,
    required this.reviewCount,
  });
  final String id;
  final String citySlug;
  final String name;
  final PlaceCategory category;
  final String tagline;
  final String shortDescription;
  final String? description;
  final LatLng? location;
  final String address;
  final CatalogImage image;
  final Money? priceFrom;
  final String priceNote;
  final String featuredTag;
  final double? distanceKm;
  final double? rating;
  final int reviewCount;

  /// "From ₹499 · Activity packages", or null when the place is free/unpriced.
  String? get priceLine {
    final p = priceFrom;
    if (p == null) return priceNote.isEmpty ? null : priceNote;
    return priceNote.isEmpty ? 'From ${p.label}' : '$priceNote from ${p.label}';
  }

  String? get distanceLabel {
    final d = distanceKm;
    if (d == null) return null;
    return d < 10 ? '${d.toStringAsFixed(1)} km' : '${d.round()} km';
  }

  static Place fromJson(Map<String, dynamic> j) => Place(
        id: j['id'] as String,
        citySlug: j['citySlug'] as String? ?? '',
        name: j['name'] as String? ?? '',
        category: j['category'] is Map ? PlaceCategory.fromJson(_m(j['category'])) : const PlaceCategory('', '', ''),
        tagline: j['tagline'] as String? ?? '',
        shortDescription: j['shortDescription'] as String? ?? '',
        description: j['description'] as String?,
        location: LatLng.fromJson(j['location']),
        address: j['address'] as String? ?? '',
        image: CatalogImage.fromJson(j['image']),
        priceFrom: Money.fromJson(j['priceFrom']),
        priceNote: j['priceNote'] as String? ?? '',
        featuredTag: j['featuredTag'] as String? ?? '',
        distanceKm: _d(j['distanceKm']),
        rating: _d(j['rating']),
        reviewCount: (j['reviewCount'] as num?)?.toInt() ?? 0,
      );
}

class Experience {
  Experience({
    required this.id,
    required this.citySlug,
    required this.title,
    required this.summary,
    required this.description,
    required this.durationDays,
    required this.tags,
    required this.priceFrom,
    required this.image,
    required this.isFeatured,
    required this.stops,
  });
  final String id;
  final String citySlug;
  final String title;
  final String summary;
  final String? description;
  final int durationDays;
  final List<String> tags;
  final Money? priceFrom;
  final CatalogImage image;
  final bool isFeatured;
  final List<Place> stops;

  /// "3 Days • Beach • Food • Culture"
  String get subtitle => [
        '$durationDays ${durationDays == 1 ? 'Day' : 'Days'}',
        ...tags.take(3),
      ].join(' • ');

  static Experience fromJson(Map<String, dynamic> j) => Experience(
        id: j['id'] as String,
        citySlug: j['citySlug'] as String? ?? '',
        title: j['title'] as String? ?? '',
        summary: j['summary'] as String? ?? '',
        description: j['description'] as String?,
        durationDays: (j['durationDays'] as num?)?.toInt() ?? 1,
        tags: [for (final t in (j['tags'] as List?) ?? const []) t.toString()],
        priceFrom: Money.fromJson(j['priceFrom']),
        image: CatalogImage.fromJson(j['image']),
        isFeatured: j['isFeatured'] as bool? ?? false,
        stops: _list(j['stops'], Place.fromJson),
      );
}

class CityHome {
  CityHome({required this.city, required this.categories, required this.featured, required this.experiences, required this.trending, required this.picks, required this.picksReason});
  final City city;
  final List<PlaceCategory> categories;
  final List<Place> featured;
  final List<Experience> experiences;
  final List<Place> trending;
  final List<Place> picks;
  final String picksReason; // interests | popular

  static CityHome fromJson(Map<String, dynamic> j) {
    final picks = j['picks'] is Map ? _m(j['picks']) : const <String, dynamic>{};
    return CityHome(
      city: City.fromJson(_m(j['city'])),
      categories: _list(j['categories'], PlaceCategory.fromJson),
      featured: _list(j['featured'], Place.fromJson),
      experiences: _list(j['experiences'], Experience.fromJson),
      trending: _list(j['trending'], Place.fromJson),
      picks: _list(picks['items'], Place.fromJson),
      picksReason: picks['reason'] as String? ?? 'popular',
    );
  }
}

class Avatar {
  const Avatar(this.large, this.small);
  final String large;
  final String small;
  static Avatar? fromJson(Object? o) => o is Map ? Avatar(o['large'] as String, o['small'] as String) : null;
}

class TimeWindow {
  const TimeWindow(this.start, this.end);
  final String start;
  final String end;
  String get label => '$start–$end';
}

class WeeklySlot {
  const WeeklySlot(this.day, this.start, this.end);
  final String day;
  final String start;
  final String end;
}

class BuddyCard {
  BuddyCard({
    required this.id,
    required this.displayName,
    required this.avatar,
    required this.citySlug,
    required this.age,
    required this.gender,
    required this.background,
    required this.experience,
    required this.about,
    required this.languages,
    required this.interests,
    required this.areas,
    required this.hourlyRate,
    required this.estimatedPrice,
    required this.verified,
    required this.rating,
    required this.reviewCount,
    required this.matchScore,
    required this.matchReasons,
    required this.availableDate,
    required this.windows,
    required this.weekly,
    required this.timezone,
  });
  final String id;
  final String displayName;
  final Avatar? avatar;
  final String citySlug;
  final int? age;
  final String? gender;
  final String? background;
  final String? experience;
  final String about;
  final List<String> languages;
  final List<String> interests;
  final List<String> areas;
  final Money hourlyRate;
  final Money? estimatedPrice;
  final bool verified;
  final double? rating;
  final int reviewCount;
  final int? matchScore;
  final List<String> matchReasons;
  final String? availableDate;
  final List<TimeWindow> windows;
  final List<WeeklySlot> weekly;
  final String? timezone;

  static BuddyCard fromJson(Map<String, dynamic> j) {
    final match = j['match'] is Map ? _m(j['match']) : null;
    final av = j['availability'] is Map ? _m(j['availability']) : null;
    final wk = j['weekly'] is Map ? _m(j['weekly']) : null;
    List<String> strs(Object? o) => [for (final x in (o as List?) ?? const []) x.toString()];
    return BuddyCard(
      id: j['id'] as String,
      displayName: j['displayName'] as String? ?? '',
      avatar: Avatar.fromJson(j['avatar']),
      citySlug: j['citySlug'] as String? ?? '',
      age: (j['age'] as num?)?.toInt(),
      gender: j['gender'] as String?,
      background: j['background'] as String?,
      experience: j['experience'] as String?,
      about: j['about'] as String? ?? '',
      languages: strs(j['languages']),
      interests: strs(j['interests']),
      areas: strs(j['areas']),
      hourlyRate: Money.fromJson(j['hourlyRate']) ?? const Money(0),
      estimatedPrice: Money.fromJson(j['estimatedPrice']),
      verified: j['verified'] as bool? ?? false,
      rating: _d(j['rating']),
      reviewCount: (j['reviewCount'] as num?)?.toInt() ?? 0,
      matchScore: (match?['score'] as num?)?.toInt(),
      matchReasons: strs(match?['reasons']),
      availableDate: av?['date'] as String?,
      windows: [
        for (final w in (av?['windows'] as List?) ?? const [])
          if (w is Map) TimeWindow(w['start'] as String, w['end'] as String),
      ],
      weekly: [
        for (final s in (wk?['slots'] as List?) ?? const [])
          if (s is Map) WeeklySlot(s['day'] as String, s['start'] as String, s['end'] as String),
      ],
      timezone: wk?['timezone'] as String?,
    );
  }
}

class Review {
  Review({required this.id, required this.authorName, required this.authorAvatar, required this.rating, required this.body, required this.createdAt, required this.editable, required this.authorRole});
  final String id;
  final String authorName;
  final String? authorAvatar;
  final int rating;
  final String body;
  final DateTime createdAt;
  final bool editable;
  final String authorRole;
  static Review fromJson(Map<String, dynamic> j) {
    final a = j['author'] is Map ? _m(j['author']) : const <String, dynamic>{};
    return Review(
      id: j['id'] as String,
      authorName: a['displayName'] as String? ?? 'Traveller',
      authorAvatar: a['avatarUrl'] as String?,
      rating: (j['rating'] as num).toInt(),
      body: j['body'] as String? ?? '',
      createdAt: DateTime.tryParse(j['createdAt'] as String? ?? '')?.toLocal() ?? DateTime.now(),
      editable: j['editable'] as bool? ?? false,
      authorRole: j['authorRole'] as String? ?? 'traveller',
    );
  }
}

class ReviewPage {
  ReviewPage(this.average, this.count, this.histogram, this.items, this.nextCursor);
  final double? average;
  final int count;
  final Map<int, int> histogram;
  final List<Review> items;
  final String? nextCursor;
}

class SavedItem {
  SavedItem(this.kind, this.place, this.experience);
  final String kind; // place | experience
  final Place? place;
  final Experience? experience;
  String get id => place?.id ?? experience!.id;
}

class CartItem {
  CartItem({required this.id, required this.place, required this.experience, required this.buddyId, required this.buddyName, required this.date, required this.start, required this.tripDuration, required this.travellers, required this.note, required this.estimatedPrice, required this.unavailable});
  final String id;
  final Place? place;
  final Experience? experience;
  final String? buddyId;
  final String? buddyName;
  final String date;
  final String? start;
  final String tripDuration;
  final int travellers;
  final String note;
  final Money estimatedPrice;
  final bool unavailable;
  String get title => place?.name ?? experience?.title ?? '';
  CatalogImage get image => place?.image ?? experience?.image ?? const CatalogImage();
}

class Cart {
  Cart(this.items, this.total);
  final List<CartItem> items;
  final Money total;
  static Cart fromJson(Map<String, dynamic> j) => Cart(
        [
          for (final i in (j['items'] as List?) ?? const [])
            if (i is Map) _cartItem(i.cast<String, dynamic>()),
        ],
        Money.fromJson(j['estimatedTotal']) ?? const Money(0),
      );
  static CartItem _cartItem(Map<String, dynamic> j) {
    final b = j['buddy'] is Map ? _m(j['buddy']) : null;
    return CartItem(
      id: j['id'] as String,
      place: j['place'] is Map ? Place.fromJson(_m(j['place'])) : null,
      experience: j['experience'] is Map ? Experience.fromJson(_m(j['experience'])) : null,
      buddyId: b?['id'] as String?,
      buddyName: b?['displayName'] as String?,
      date: j['date'] as String? ?? '',
      start: j['start'] as String?,
      tripDuration: j['tripDuration'] as String? ?? '',
      travellers: (j['travellers'] as num?)?.toInt() ?? 1,
      note: j['note'] as String? ?? '',
      estimatedPrice: Money.fromJson(j['estimatedPrice']) ?? const Money(0),
      unavailable: j['unavailable'] as bool? ?? false,
    );
  }
}

class Recommendation {
  Recommendation(this.place, this.experience, this.reasonCode, this.reasonText);
  final Place? place;
  final Experience? experience;
  final String reasonCode;
  final String reasonText;
}

/// Trip lengths the API knows, with the labels the app shows.
const tripDurations = {
  'one_to_three_hours': '1–3 hours',
  'three_to_five_hours': '3–5 hours',
  'half_day': 'Half day',
  'full_day': 'Full day',
};

/// Places, experiences, search, buddies, wishlist, cart and recommendations.
class CatalogApi {
  CatalogApi(this._api);
  final ApiClient _api;

  /// The city the traveller is browsing (chosen on home). Kept for the app run.
  static String citySlug = 'visakhapatnam';

  Future<List<City>> cities() async => _list(_m(await _api.get('/v1/cities'))['items'], City.fromJson);

  Future<CityHome> home(String city, {LatLng? near}) async => CityHome.fromJson(
        _m(await _api.get('/v1/cities/$city/home', query: {'near': ?near?.query})),
      );

  Future<(List<Place>, String?)> places(String city, {String? category, LatLng? near, String? sort, String? cursor}) async {
    final j = _m(await _api.get('/v1/places', query: {
      'city': city,
      'category': ?category,
      'near': ?near?.query,
      'sort': ?sort,
      'cursor': ?cursor,
      'limit': 20,
    }));
    final page = j['page'] is Map ? _m(j['page']) : const <String, dynamic>{};
    return (_list(j['items'], Place.fromJson), page['hasMore'] == true ? page['nextCursor'] as String? : null);
  }

  Future<Place> place(String id, {LatLng? near}) async =>
      Place.fromJson(_m(await _api.get('/v1/places/$id', query: {'near': ?near?.query})));

  Future<List<Experience>> experiences(String city, {bool? featured}) async =>
      _list(_m(await _api.get('/v1/experiences', query: {'city': city, 'featured': ?featured}))['items'], Experience.fromJson);

  Future<Experience> experience(String id) async => Experience.fromJson(_m(await _api.get('/v1/experiences/$id')));

  Future<(List<Place>, List<Experience>, List<BuddyCard>)> search(String city, String q, {LatLng? near}) async {
    final j = _m(await _api.get('/v1/search', query: {'city': city, 'q': q, 'near': ?near?.query}));
    return (
      _list(j['places'], Place.fromJson),
      _list(j['experiences'], Experience.fromJson),
      _list(j['buddies'], BuddyCard.fromJson),
    );
  }

  /// Ranked buddies. [date] and [start] narrow to who is free then.
  Future<(List<BuddyCard>, String?)> buddies(
    String city, {
    DateTime? date,
    String? start,
    String? duration,
    List<String>? languages,
    List<String>? interests,
    String? gender,
    String? placeId,
    String? cursor,
  }) async {
    final j = _m(await _api.get('/v1/buddies', query: {
      'city': city,
      'date': ?(date == null ? null : isoDay(date)),
      'start': ?start,
      'duration': ?duration,
      'languages': ?((languages == null || languages.isEmpty) ? null : languages.join(',')),
      'interests': ?((interests == null || interests.isEmpty) ? null : interests.join(',')),
      'gender': ?gender,
      'place': ?placeId,
      'cursor': ?cursor,
      'limit': 20,
    }));
    final page = j['page'] is Map ? _m(j['page']) : const <String, dynamic>{};
    return (_list(j['items'], BuddyCard.fromJson), page['hasMore'] == true ? page['nextCursor'] as String? : null);
  }

  Future<BuddyCard> buddy(String id) async => BuddyCard.fromJson(_m(await _api.get('/v1/buddies/$id')));

  Future<ReviewPage> buddyReviews(String id, {String? cursor}) async {
    final j = _m(await _api.get('/v1/buddies/$id/reviews', query: {'cursor': ?cursor, 'limit': 20}));
    final s = j['summary'] is Map ? _m(j['summary']) : const <String, dynamic>{};
    final h = <int, int>{};
    if (s['histogram'] is Map) {
      (s['histogram'] as Map).forEach((k, v) {
        final star = int.tryParse(k.toString());
        if (star != null && v is num) h[star] = v.toInt();
      });
    }
    final page = j['page'] is Map ? _m(j['page']) : const <String, dynamic>{};
    return ReviewPage(_d(s['average']), (s['count'] as num?)?.toInt() ?? 0, h, _list(j['items'], Review.fromJson), page['nextCursor'] as String?);
  }

  // ---- wishlist

  Future<List<SavedItem>> wishlist() async => [
        for (final i in (_m(await _api.get('/v1/wishlist'))['items'] as List?) ?? const [])
          if (i is Map)
            SavedItem(
              i['kind'] as String,
              i['place'] is Map ? Place.fromJson(_m(i['place'])) : null,
              i['experience'] is Map ? Experience.fromJson(_m(i['experience'])) : null,
            ),
      ];

  Future<void> save({String? placeId, String? experienceId}) => placeId != null
      ? _api.put('/v1/wishlist/places/$placeId')
      : _api.put('/v1/wishlist/experiences/$experienceId');

  Future<void> unsave({String? placeId, String? experienceId}) => placeId != null
      ? _api.delete('/v1/wishlist/places/$placeId')
      : _api.delete('/v1/wishlist/experiences/$experienceId');

  /// IDs of everything saved, to fill in the heart icons.
  static final Set<String> savedIds = {};

  Future<void> refreshSavedIds() async {
    final items = await wishlist();
    savedIds
      ..clear()
      ..addAll(items.map((i) => i.id));
  }

  // ---- cart

  Future<Cart> cart() async => Cart.fromJson(_m(await _api.get('/v1/travellers/me/cart')));

  Future<Cart> addToCart({
    String? placeId,
    String? experienceId,
    String? buddyId,
    required DateTime date,
    String? start,
    required String tripDuration,
    int travellers = 1,
    String? note,
  }) async =>
      Cart.fromJson(_m(await _api.post('/v1/travellers/me/cart/items', body: {
        'placeId': ?placeId,
        'experienceId': ?experienceId,
        'buddyId': ?buddyId,
        'date': isoDay(date),
        'start': ?start,
        'tripDuration': tripDuration,
        'travellers': travellers,
        'note': ?((note == null || note.isEmpty) ? null : note),
      })));

  Future<void> removeFromCart(String itemId) => _api.delete('/v1/travellers/me/cart/items/$itemId');

  Future<void> clearCart() => _api.delete('/v1/travellers/me/cart');

  // ---- recommendations

  Future<(List<Recommendation>, String)> recommendations(String city) async {
    final j = _m(await _api.get('/v1/recommendations', query: {'city': city, 'limit': 12}));
    return (
      [
        for (final i in (j['items'] as List?) ?? const [])
          if (i is Map)
            Recommendation(
              i['place'] is Map ? Place.fromJson(_m(i['place'])) : null,
              i['experience'] is Map ? Experience.fromJson(_m(i['experience'])) : null,
              (i['reason'] as Map?)?['code'] as String? ?? '',
              (i['reason'] as Map?)?['text'] as String? ?? '',
            ),
      ],
      j['basis'] as String? ?? 'popular',
    );
  }

  static String isoDay(DateTime d) =>
      '${d.year.toString().padLeft(4, '0')}-${d.month.toString().padLeft(2, '0')}-${d.day.toString().padLeft(2, '0')}';
}
