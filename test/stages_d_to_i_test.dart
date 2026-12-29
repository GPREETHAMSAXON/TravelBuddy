import 'dart:convert';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/api/api_client.dart';
import 'package:travelbuddy/api/assistant_api.dart';
import 'package:travelbuddy/api/bookings_api.dart';
import 'package:travelbuddy/api/catalog_api.dart';
import 'package:travelbuddy/api/models.dart';
import 'package:travelbuddy/api/money.dart';
import 'package:travelbuddy/api/token_store.dart';
import 'package:travelbuddy/l10n/app_locale.dart';

import 'fake_server.dart';

Map<String, dynamic> _place(String id, String name) => {
      'id': id,
      'slug': name.toLowerCase(),
      'citySlug': 'visakhapatnam',
      'name': name,
      'category': {'slug': 'beach', 'name': 'Beach', 'icon': 'beach'},
      'tagline': 'Sea and sand',
      'shortDescription': '',
      'location': {'lat': 17.7, 'lng': 83.3},
      'address': '',
      'image': {'url': null, 'thumbUrl': null, 'asset': 'assets/images/booking_rushikonda.png'},
      'priceFrom': {'amountMinor': 49900, 'currency': 'INR'},
      'priceNote': 'Activity packages',
      'featuredTag': '',
      'distanceKm': null,
      'rating': null,
      'reviewCount': 0,
      'isPublished': true,
    };

Map<String, dynamic> _booking({String status = 'accepted', List<String> actions = const ['pay', 'cancel']}) => {
      'id': 'b1',
      'reference': 'TB-7Q2K',
      'status': status,
      'start': '2026-12-20T03:30:00Z',
      'end': '2026-12-20T07:30:00Z',
      'timezone': 'Asia/Kolkata',
      'tripDuration': 'three_to_five_hours',
      'partySize': 2,
      'place': _place('p1', 'Rushikonda'),
      'experience': null,
      'traveller': {'id': 'u1', 'displayName': 'Saxon', 'avatarUrl': null, 'rating': null, 'reviewCount': 0},
      'buddy': {'id': 'u2', 'displayName': 'Ravi', 'avatarUrl': null, 'rating': 4.8, 'reviewCount': 12},
      'travellerNote': '',
      'buddyNote': 'Meet at the gate',
      'quote': {
        'hourlyRate': {'amountMinor': 25000, 'currency': 'INR'},
        'hours': 4,
        'base': {'amountMinor': 100000, 'currency': 'INR'},
        'partySurcharge': {'amountMinor': 0, 'currency': 'INR'},
        'total': {'amountMinor': 100000, 'currency': 'INR'},
        'note': '',
      },
      'expiresAt': null,
      'declineReason': null,
      'cancellation': null,
      'conversationId': 'c1',
      'contactPhone': null,
      'myRole': 'traveller',
      'allowedActions': actions,
      'createdAt': '2026-12-11T10:00:00Z',
      'paymentDueAt': '2026-12-11T10:30:00Z',
      'payment': null,
    };

void main() {
  test('money uses Indian digit grouping', () {
    expect(const Money(49900).label, '₹499');
    expect(const Money(12345650).label, '₹1,23,456.50');
    expect(const Money(1000000000).label, '₹1,00,00,000');
  });

  test('a booking exposes only the server\'s allowed actions', () {
    final b = Booking(_booking());
    expect(b.can('pay'), isTrue);
    expect(b.can('accept'), isFalse);
    expect(b.other.displayName, 'Ravi');
    expect(b.title, 'Rushikonda');
    expect(b.quote!.total.label, '₹1,000');
    expect(b.statusLabel, contains('pay'));
  });

  test('server-sent events are split into typed events', () async {
    const raw = 'event: start\ndata: {"userMessageId":"m1"}\n\n'
        'event: delta\ndata: {"text":"Hello "}\n\n'
        'event: delta\ndata: {"text":"there"}\n\n'
        'event: card\ndata: {"type":"place","id":"p1","name":"Rushikonda"}\n\n'
        'event: done\ndata: {"messageId":"m2","status":"complete"}\n\n';
    // Deliver in awkward chunks, as a network would.
    final bytes = utf8.encode(raw);
    final chunks = [bytes.sublist(0, 7), bytes.sublist(7, 50), bytes.sublist(50)];
    final events = await AssistantApi.parseSse(Stream.fromIterable(chunks)).toList();
    expect(events.map((e) => e.event), ['start', 'delta', 'delta', 'card', 'done']);
    expect(events.where((e) => e.event == 'delta').map((e) => e.data['text']).join(), 'Hello there');
    expect(events[3].data['type'], 'place');
  });

  test('booking requests carry an idempotency key', () async {
    final server = FakeServer();
    final api = ApiClient(baseUrl: 'http://api.test', tokens: MemoryTokenStore(), dio: Dio()..httpClientAdapter = server);
    await api.setSession(AuthResponse.fromJson(authJson('a1', 'r1')));
    String? key;
    server.on('POST /v1/bookings', (r) async {
      key = r.headers.entries.firstWhere((e) => e.key.toLowerCase() == 'idempotency-key').value as String?;
      expect(r.data['date'], '2026-12-20');
      expect(r.data['start'], '09:00');
      return (201, _booking(status: 'requested', actions: ['cancel']));
    });
    final k = BookingsApi.newIdempotencyKey();
    final b = await BookingsApi(api).request(
      idempotencyKey: k,
      buddyId: 'u2',
      date: DateTime(2026, 12, 20),
      start: '09:00',
      tripDuration: 'three_to_five_hours',
      partySize: 2,
    );
    expect(key, k);
    expect(key!.length, 36);
    expect(b.status, 'requested');
  });

  test('city home parses places with null ratings', () async {
    final h = CityHome.fromJson({
      'city': {'id': 'c', 'slug': 'visakhapatnam', 'name': 'Visakhapatnam', 'state': 'AP', 'timezone': 'Asia/Kolkata', 'center': {'lat': 17.7, 'lng': 83.3}},
      'categories': [
        {'slug': 'beach', 'name': 'Beach', 'icon': 'beach'},
      ],
      'featured': [_place('p1', 'Rushikonda')],
      'experiences': [],
      'trending': [],
      'picks': {'reason': 'popular', 'items': []},
    });
    expect(h.featured.single.rating, isNull);
    expect(h.featured.single.priceLine, 'Activity packages from ₹499');
  });

  test('labels fall back to English', () {
    AppLocale.set('te');
    expect(tr('home'), 'హోమ్');
    expect(tr('no_such_key'), 'no_such_key');
    AppLocale.set('xx');
    expect(tr('home'), 'Home');
  });
}
