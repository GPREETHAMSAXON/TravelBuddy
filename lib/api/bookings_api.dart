import 'api_client.dart';
import 'catalog_api.dart';
import 'ids.dart';
import 'money.dart';

Map<String, dynamic> _m(Object? o) => (o as Map).cast<String, dynamic>();

class Quote {
  Quote({required this.hourlyRate, required this.hours, required this.base, required this.partySurcharge, required this.total, required this.note});
  final Money hourlyRate;
  final double hours;
  final Money base;
  final Money partySurcharge;
  final Money total;
  final String note;
  static Quote fromJson(Map<String, dynamic> j) => Quote(
        hourlyRate: Money.fromJson(j['hourlyRate']) ?? const Money(0),
        hours: (j['hours'] as num?)?.toDouble() ?? 0,
        base: Money.fromJson(j['base']) ?? const Money(0),
        partySurcharge: Money.fromJson(j['partySurcharge']) ?? const Money(0),
        total: Money.fromJson(j['total']) ?? const Money(0),
        note: j['note'] as String? ?? '',
      );
}

class BookingPerson {
  BookingPerson(this.id, this.displayName, this.avatarUrl, this.rating, this.reviewCount);
  final String id;
  final String displayName;
  final String? avatarUrl;
  final double? rating;
  final int reviewCount;
  static BookingPerson fromJson(Object? o) {
    final j = o is Map ? o.cast<String, dynamic>() : const <String, dynamic>{};
    return BookingPerson(
      j['id'] as String? ?? '',
      j['displayName'] as String? ?? '',
      j['avatarUrl'] as String?,
      (j['rating'] as num?)?.toDouble(),
      (j['reviewCount'] as num?)?.toInt() ?? 0,
    );
  }
}

class BookingEvent {
  BookingEvent(this.at, this.actor, this.from, this.to);
  final DateTime at;
  final String actor;
  final String? from;
  final String to;
}

/// A trip between a traveller and a buddy. The server decides which
/// buttons to show: [allowedActions].
class Booking {
  Booking(this.j)
      : id = j['id'] as String,
        reference = j['reference'] as String? ?? '',
        status = j['status'] as String? ?? '',
        start = DateTime.parse(j['start'] as String).toLocal(),
        end = DateTime.parse(j['end'] as String).toLocal(),
        tripDuration = j['tripDuration'] as String? ?? '',
        partySize = (j['partySize'] as num?)?.toInt() ?? 1,
        place = j['place'] is Map ? Place.fromJson(_m(j['place'])) : null,
        experience = j['experience'] is Map ? Experience.fromJson(_m(j['experience'])) : null,
        traveller = BookingPerson.fromJson(j['traveller']),
        buddy = BookingPerson.fromJson(j['buddy']),
        travellerNote = j['travellerNote'] as String? ?? '',
        buddyNote = j['buddyNote'] as String? ?? '',
        quote = j['quote'] is Map ? Quote.fromJson(_m(j['quote'])) : null,
        expiresAt = DateTime.tryParse(j['expiresAt'] as String? ?? '')?.toLocal(),
        declineReason = j['declineReason'] as String?,
        conversationId = j['conversationId'] as String?,
        contactPhone = j['contactPhone'] as String?,
        myRole = j['myRole'] as String? ?? 'traveller',
        allowedActions = {for (final a in (j['allowedActions'] as List?) ?? const []) a.toString()},
        paymentDueAt = DateTime.tryParse(j['paymentDueAt'] as String? ?? '')?.toLocal(),
        paid = Money.fromJson((j['payment'] as Map?)?['paid']),
        refunded = Money.fromJson((j['payment'] as Map?)?['refunded']),
        timeline = [
          for (final e in (j['timeline'] as List?) ?? const [])
            if (e is Map)
              BookingEvent(
                DateTime.tryParse(e['at'] as String? ?? '')?.toLocal() ?? DateTime.now(),
                e['actor'] as String? ?? '',
                e['from'] as String?,
                e['to'] as String? ?? '',
              ),
        ];

  final Map<String, dynamic> j;
  final String id;
  final String reference;
  final String status;
  final DateTime start;
  final DateTime end;
  final String tripDuration;
  final int partySize;
  final Place? place;
  final Experience? experience;
  final BookingPerson traveller;
  final BookingPerson buddy;
  final String travellerNote;
  final String buddyNote;
  final Quote? quote;
  final DateTime? expiresAt;
  final String? declineReason;
  final String? conversationId;
  final String? contactPhone;
  final String myRole;
  final Set<String> allowedActions;
  final DateTime? paymentDueAt;
  final Money? paid;
  final Money? refunded;
  final List<BookingEvent> timeline;

  bool can(String action) => allowedActions.contains(action);

  BookingPerson get other => myRole == 'buddy' ? traveller : buddy;

  String get title => place?.name ?? experience?.title ?? 'Local trip';

  CatalogImage get image => place?.image ?? experience?.image ?? const CatalogImage();

  /// What the status means to a person.
  String get statusLabel => statusLabels[status] ?? status;

  static const statusLabels = {
    'requested': 'Requested',
    'accepted': 'Accepted · pay to confirm',
    'confirmed': 'Confirmed',
    'in_progress': 'In progress',
    'completed': 'Completed',
    'declined': 'Declined',
    'expired': 'Expired',
    'cancelled': 'Cancelled',
    'disputed': 'Under review',
  };
}

class RefundPreview {
  RefundPreview(this.paid, this.percent, this.refund, this.policy);
  final Money paid;
  final int percent;
  final Money refund;
  final String policy;
}

class CheckoutOrder {
  CheckoutOrder(this.j);
  final Map<String, dynamic> j;
  String get keyId => j['keyId'] as String;
  String get orderId => j['orderId'] as String;
  int get amount => (j['amount'] as num).toInt();
  String get currency => j['currency'] as String? ?? 'INR';
  String get name => j['name'] as String? ?? 'TravelBuddy';
  String get description => j['description'] as String? ?? '';
  Map<String, dynamic> get prefill => (j['prefill'] as Map?)?.cast<String, dynamic>() ?? const {};
  Map<String, dynamic> get notes => (j['notes'] as Map?)?.cast<String, dynamic>() ?? const {};
  DateTime? get payBy => DateTime.tryParse(j['payBy'] as String? ?? '')?.toLocal();
}

const travellerCancelReasons = {
  'change_of_plans': 'My plans changed',
  'found_another_buddy': 'I found another buddy',
  'booked_by_mistake': 'Booked by mistake',
  'safety_concern': 'Safety concern',
  'other': 'Something else',
};

const buddyCancelReasons = {
  'unavailable': "I'm no longer available",
  'emergency': 'Emergency',
  'safety_concern': 'Safety concern',
  'other': 'Something else',
};

const declineReasons = {
  'busy': "I'm busy then",
  'too_far': 'Too far for me',
  'party_too_large': 'Group too large',
  'other': 'Something else',
};

/// Booking requests, the trip lifecycle, payment, refunds and reviews.
class BookingsApi {
  BookingsApi(this._api);
  final ApiClient _api;

  Future<Quote> quote({required String buddyId, required String tripDuration, int partySize = 1}) async =>
      Quote.fromJson(_m(await _api.post('/v1/bookings/quote', body: {
        'buddyId': buddyId,
        'tripDuration': tripDuration,
        'partySize': partySize,
      })));

  /// Sends a request. [idempotencyKey] stays the same when the user retries
  /// after a network error, so the trip is never booked twice.
  Future<Booking> request({
    required String idempotencyKey,
    required String buddyId,
    required DateTime date,
    required String start,
    required String tripDuration,
    int partySize = 1,
    String? placeId,
    String? experienceId,
    String? note,
    String? cartItemId,
  }) async =>
      Booking(_m(await _api.post(
        '/v1/bookings',
        headers: {'Idempotency-Key': idempotencyKey},
        body: {
          'buddyId': buddyId,
          'date': CatalogApi.isoDay(date),
          'start': start,
          'tripDuration': tripDuration,
          'partySize': partySize,
          'placeId': ?placeId,
          'experienceId': ?experienceId,
          'note': ?((note == null || note.isEmpty) ? null : note),
          'cartItemId': ?cartItemId,
        },
      )));

  static String newIdempotencyKey() => newUuid();

  Future<Booking> get(String id) async => Booking(_m(await _api.get('/v1/bookings/$id')));

  Future<(List<Booking>, String?)> mine({required bool asBuddy, required String status, String? cursor}) async {
    final j = _m(await _api.get(asBuddy ? '/v1/buddies/me/bookings' : '/v1/travellers/me/bookings',
        query: {'status': status, 'cursor': ?cursor, 'limit': 20}));
    final page = j['page'] is Map ? _m(j['page']) : const <String, dynamic>{};
    return (
      [for (final b in (j['items'] as List?) ?? const []) if (b is Map) Booking(b.cast<String, dynamic>())],
      page['hasMore'] == true ? page['nextCursor'] as String? : null,
    );
  }

  Future<Booking> accept(String id, {String? note}) async =>
      Booking(_m(await _api.post('/v1/bookings/$id/accept', body: {'note': ?((note == null || note.isEmpty) ? null : note)})));

  Future<Booking> decline(String id, String reason, {String? note}) async => Booking(_m(await _api.post('/v1/bookings/$id/decline',
      body: {'reason': reason, 'note': ?((note == null || note.isEmpty) ? null : note)})));

  Future<Booking> cancel(String id, String reason, {String? note}) async => Booking(_m(await _api.post('/v1/bookings/$id/cancel',
      body: {'reason': reason, 'note': ?((note == null || note.isEmpty) ? null : note)})));

  Future<Booking> start(String id) async => Booking(_m(await _api.post('/v1/bookings/$id/start', body: const {})));

  Future<Booking> complete(String id) async => Booking(_m(await _api.post('/v1/bookings/$id/complete', body: const {})));

  Future<Booking> dispute(String id, String reason) async =>
      Booking(_m(await _api.post('/v1/bookings/$id/dispute', body: {'reason': reason})));

  Future<Booking> setBuddyNote(String id, String note) async =>
      Booking(_m(await _api.patch('/v1/bookings/$id', body: {'buddyNote': note})));

  Future<RefundPreview> refundPreview(String id) async {
    final j = _m(await _api.get('/v1/bookings/$id/refund-preview'));
    return RefundPreview(
      Money.fromJson(j['paid']) ?? const Money(0),
      (j['refundPercent'] as num?)?.toInt() ?? 0,
      Money.fromJson(j['refund']) ?? const Money(0),
      j['policy'] as String? ?? '',
    );
  }

  // ---- payment (Razorpay)

  Future<CheckoutOrder> paymentOrder(String id) async => CheckoutOrder(_m(await _api.post('/v1/bookings/$id/payment-order', body: const {})));

  Future<Booking> verifyPayment({required String orderId, required String paymentId, required String signature}) async =>
      Booking(_m(await _api.post('/v1/payments/verify', body: {
        'razorpay_order_id': orderId,
        'razorpay_payment_id': paymentId,
        'razorpay_signature': signature,
      })));

  // ---- reviews

  Future<Review> writeReview(String bookingId, int rating, String body) async =>
      Review.fromJson(_m(await _api.put('/v1/bookings/$bookingId/review', body: {'rating': rating, 'body': body})));

  Future<List<Review>> reviews(String bookingId) async => [
        for (final r in (_m(await _api.get('/v1/bookings/$bookingId/reviews'))['items'] as List?) ?? const [])
          if (r is Map) Review.fromJson(r.cast<String, dynamic>()),
      ];
}
