import 'api_client.dart';
import 'api_error.dart';
import 'money.dart';

Map<String, dynamic> _m(Object? o) => (o as Map).cast<String, dynamic>();

class BuddyDashboard {
  BuddyDashboard(Map<String, dynamic> j)
      : pendingRequests = (j['pendingRequests'] as num?)?.toInt() ?? 0,
        upcomingTrips = (j['upcomingTrips'] as num?)?.toInt() ?? 0,
        completedTrips = (j['completedTrips'] as num?)?.toInt() ?? 0,
        totalEarnings = Money.fromJson(j['totalEarnings']) ?? const Money(0),
        thisMonth = Money.fromJson(j['thisMonth']) ?? const Money(0),
        onHold = Money.fromJson(j['onHold']) ?? const Money(0),
        rating = (j['rating'] as num?)?.toDouble(),
        reviewCount = (j['reviewCount'] as num?)?.toInt() ?? 0,
        verified = j['verified'] as bool? ?? false,
        hasPayoutAccount = j['hasPayoutAccount'] as bool? ?? false,
        hourlyRate = Money.fromJson(j['hourlyRate']);
  final int pendingRequests;
  final int upcomingTrips;
  final int completedTrips;
  final Money totalEarnings;
  final Money thisMonth;
  final Money onHold;
  final double? rating;
  final int reviewCount;
  final bool verified;
  final bool hasPayoutAccount;
  final Money? hourlyRate;
}

class PayoutAccount {
  PayoutAccount(Map<String, dynamic> j)
      : beneficiaryName = j['beneficiaryName'] as String? ?? '',
        accountLast4 = j['accountLast4'] as String? ?? '',
        ifsc = j['ifsc'] as String? ?? '',
        status = j['status'] as String? ?? '';
  final String beneficiaryName;
  final String accountLast4;
  final String ifsc;
  final String status;
}

class Earnings {
  Earnings(Map<String, dynamic> j)
      : onHold = Money.fromJson(j['onHold']) ?? const Money(0),
        processing = Money.fromJson(j['processing']) ?? const Money(0),
        paidOut = Money.fromJson(j['paidOut']) ?? const Money(0),
        lifetime = Money.fromJson(j['lifetime']) ?? const Money(0),
        periodEarned = Money.fromJson((j['period'] as Map?)?['earned']) ?? const Money(0),
        periodTrips = ((j['period'] as Map?)?['trips'] as num?)?.toInt() ?? 0,
        byDay = [
          for (final d in ((j['period'] as Map?)?['byDay'] as List?) ?? const [])
            if (d is Map) (DateTime.parse(d['date'] as String), Money.fromJson(d['amount']) ?? const Money(0)),
        ],
        payoutAccount = j['payoutAccount'] is Map ? PayoutAccount(_m(j['payoutAccount'])) : null,
        commissionPercent = (j['commissionPercent'] as num?)?.toInt() ?? 0;
  final Money onHold;
  final Money processing;
  final Money paidOut;
  final Money lifetime;
  final Money periodEarned;
  final int periodTrips;
  final List<(DateTime, Money)> byDay;
  final PayoutAccount? payoutAccount;
  final int commissionPercent;
}

class Payout {
  Payout(Map<String, dynamic> j)
      : id = j['id'] as String,
        bookingId = j['bookingId'] as String? ?? '',
        bookingReference = j['bookingReference'] as String? ?? '',
        tripDate = j['tripDate'] as String? ?? '',
        amount = Money.fromJson(j['amount']) ?? const Money(0),
        status = j['status'] as String? ?? '',
        releaseAt = DateTime.tryParse(j['releaseAt'] as String? ?? '')?.toLocal(),
        paidAt = DateTime.tryParse(j['paidAt'] as String? ?? '')?.toLocal();
  final String id;
  final String bookingId;
  final String bookingReference;
  final String tripDate;
  final Money amount;
  final String status;
  final DateTime? releaseAt;
  final DateTime? paidAt;

  String get statusLabel => switch (status) {
        'waiting_for_bank_details' => 'Add bank details',
        'on_hold' => 'On hold',
        'processing' => 'On its way',
        'paid' => 'Paid',
        'refunded' => 'Refunded',
        _ => status,
      };
}

class AvailabilityException {
  AvailabilityException(Map<String, dynamic> j)
      : id = j['id'] as String,
        date = j['date'] as String? ?? '',
        available = j['available'] as bool? ?? false,
        start = j['start'] as String?,
        end = j['end'] as String?,
        note = j['note'] as String? ?? '';
  final String id;
  final String date;
  final bool available;
  final String? start;
  final String? end;
  final String note;
}

/// The buddy's own home, earnings, payouts, bank details and hours.
class BuddyApi {
  BuddyApi(this._api);
  final ApiClient _api;

  Future<BuddyDashboard> dashboard() async => BuddyDashboard(_m(await _api.get('/v1/buddies/me/dashboard')));

  Future<Earnings> earnings(String period) async => Earnings(_m(await _api.get('/v1/buddies/me/earnings', query: {'period': period})));

  Future<List<Payout>> payouts() async => [
        for (final p in (_m(await _api.get('/v1/buddies/me/payouts', query: {'limit': 50}))['items'] as List?) ?? const [])
          if (p is Map) Payout(p.cast<String, dynamic>()),
      ];

  /// null when no account has been added yet (the API answers 404).
  Future<PayoutAccount?> payoutAccount() async {
    try {
      final j = await _api.get('/v1/buddies/me/payout-account');
      return j is Map && j['accountLast4'] != null ? PayoutAccount(j.cast<String, dynamic>()) : null;
    } on ApiException catch (e) {
      if (e.status == 404) return null;
      rethrow;
    }
  }

  Future<PayoutAccount> addPayoutAccount({required String name, required String accountNumber, required String ifsc}) async =>
      PayoutAccount(_m(await _api.put('/v1/buddies/me/payout-account', body: {
        'beneficiaryName': name,
        'accountNumber': accountNumber,
        'ifsc': ifsc.toUpperCase(),
        'acceptTerms': true,
      })));

  Future<(String, List<Map<String, String>>, List<AvailabilityException>)> availability() async {
    final j = _m(await _api.get('/v1/buddies/me/availability'));
    return (
      j['timezone'] as String? ?? 'Asia/Kolkata',
      [
        for (final s in (j['weekly'] as List?) ?? const [])
          if (s is Map) {'day': s['day'] as String, 'start': s['start'] as String, 'end': s['end'] as String},
      ],
      [for (final e in (j['exceptions'] as List?) ?? const []) if (e is Map) AvailabilityException(e.cast<String, dynamic>())],
    );
  }

  Future<void> addException({required DateTime date, required bool available, String? start, String? end, String? note}) =>
      _api.post('/v1/buddies/me/availability/exceptions', body: {
        'date': '${date.year.toString().padLeft(4, '0')}-${date.month.toString().padLeft(2, '0')}-${date.day.toString().padLeft(2, '0')}',
        'available': available,
        'start': ?start,
        'end': ?end,
        'note': ?note,
      });

  Future<void> removeException(String id) => _api.delete('/v1/buddies/me/availability/exceptions/$id');
}
