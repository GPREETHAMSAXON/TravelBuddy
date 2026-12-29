import 'api_client.dart';
import 'catalog_api.dart';
import 'config.dart';
import 'money.dart';

Map<String, dynamic> _m(Object? o) => (o as Map).cast<String, dynamic>();

/// What a partner search returns: offers plus whether the partners answered.
class PartnerResult<T> {
  PartnerResult(this.available, this.note, this.items, this.failedProviders);
  final bool available;
  final String note;
  final List<T> items;
  final List<String> failedProviders;
}

class HotelOffer {
  HotelOffer(this.j);
  final Map<String, dynamic> j;
  String get provider => j['provider'] as String? ?? '';
  String get name => j['name'] as String? ?? '';
  int get stars => (j['stars'] as num?)?.toInt() ?? 0;
  double? get guestRating => (j['guestRating'] as num?)?.toDouble();
  String get address => j['address'] as String? ?? '';
  String get imageUrl => j['imageUrl'] as String? ?? '';
  Money get pricePerNight => Money.fromJson(j['pricePerNight']) ?? const Money(0);
  Money get totalPrice => Money.fromJson(j['totalPrice']) ?? const Money(0);
  bool get taxesIncluded => j['taxesIncluded'] as bool? ?? false;
  bool get freeCancellation => j['freeCancellation'] as bool? ?? false;
  bool get sample => j['sample'] as bool? ?? false;
  String get bookUrl => j['bookUrl'] as String? ?? '';
}

class RideOption {
  RideOption(this.j);
  final Map<String, dynamic> j;
  String get provider => j['provider'] as String? ?? '';
  String get mode => j['mode'] as String? ?? '';
  String get label => j['label'] as String? ?? '';
  int get seats => (j['seats'] as num?)?.toInt() ?? 0;
  Money get low => Money.fromJson(j['low']) ?? const Money(0);
  Money get high => Money.fromJson(j['high']) ?? const Money(0);
  bool get estimate => j['estimate'] as bool? ?? false;
  int? get etaMinutes => (j['etaMinutes'] as num?)?.toInt();
  String get bookUrl => j['bookUrl'] as String? ?? '';
  String get fareLabel => low.amountMinor == high.amountMinor ? low.label : '${low.label}–${high.label}';
}

class RentalOffer {
  RentalOffer(this.j);
  final Map<String, dynamic> j;
  String get provider => j['provider'] as String? ?? '';
  String get vehicle => j['vehicle'] as String? ?? '';
  String get vehicleClass => j['class'] as String? ?? '';
  int get seats => (j['seats'] as num?)?.toInt() ?? 0;
  String get transmission => j['transmission'] as String? ?? '';
  String get fuel => j['fuel'] as String? ?? '';
  bool get withDriver => j['withDriver'] as bool? ?? false;
  Money get price => Money.fromJson(j['price']) ?? const Money(0);
  int? get includedKm => (j['includedKm'] as num?)?.toInt();
  Money? get extraKmPrice => Money.fromJson(j['extraKmPrice']);
  Money? get deposit => Money.fromJson(j['deposit']);
  bool get sample => j['sample'] as bool? ?? false;
  String get bookUrl => j['bookUrl'] as String? ?? '';
}

/// Hotels, rides and car rentals from partners. Booking happens on the
/// partner's site: [link] turns an offer's bookUrl into a full address.
class PartnersApi {
  PartnersApi(this._api);
  final ApiClient _api;

  PartnerResult<T> _result<T>(Map<String, dynamic> j, T Function(Map<String, dynamic>) f) => PartnerResult(
        j['available'] as bool? ?? false,
        j['note'] as String? ?? '',
        [for (final i in (j['items'] as List?) ?? const []) if (i is Map) f(i.cast<String, dynamic>())],
        [
          for (final p in (j['providers'] as List?) ?? const [])
            if (p is Map && p['ok'] != true) p['name'] as String,
        ],
      );

  Future<PartnerResult<HotelOffer>> hotels(String city, {required DateTime checkIn, required DateTime checkOut, int guests = 2, int rooms = 1}) async =>
      _result(
        _m(await _api.get('/v1/partners/hotels', query: {
          'city': city,
          'checkIn': CatalogApi.isoDay(checkIn),
          'checkOut': CatalogApi.isoDay(checkOut),
          'guests': guests,
          'rooms': rooms,
        })),
        HotelOffer.new,
      );

  Future<PartnerResult<RideOption>> transport(String city, {String? from, String? to, String? toPlaceId, DateTime? at}) async => _result(
        _m(await _api.get('/v1/partners/transport', query: {
          'city': city,
          'from': ?from,
          'to': ?to,
          'toPlace': ?toPlaceId,
          'at': ?at?.toUtc().toIso8601String(),
        })),
        RideOption.new,
      );

  Future<PartnerResult<RentalOffer>> rentals(String city, {required DateTime pickupAt, required DateTime dropoffAt, bool withDriver = false}) async =>
      _result(
        _m(await _api.get('/v1/partners/rentals', query: {
          'city': city,
          'pickupAt': pickupAt.toUtc().toIso8601String(),
          'dropoffAt': dropoffAt.toUtc().toIso8601String(),
          'withDriver': withDriver,
        })),
        RentalOffer.new,
      );

  /// bookUrl is a path on our API (/v1/partners/go/…) that records the click
  /// and redirects to the partner.
  static Uri link(String bookUrl) =>
      bookUrl.startsWith('http') ? Uri.parse(bookUrl) : Uri.parse('${AppConfig.apiBaseUrl}$bookUrl');
}
