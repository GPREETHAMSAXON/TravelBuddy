import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:travelbuddy/models/buddy_package.dart';
import 'package:travelbuddy/models/buddy_profile.dart';
import 'package:travelbuddy/models/traveller_registration_data.dart';
import 'package:travelbuddy/models/trip_booking.dart';
import 'package:travelbuddy/models/trip_cart_item.dart';
import 'package:travelbuddy/screens/book_buddy_screen.dart';
import 'package:travelbuddy/screens/buddy_profile_screen.dart';
import 'package:travelbuddy/screens/traveller_booking_step3_payment.dart';
import 'package:travelbuddy/screens/traveller_my_plans_screen.dart';
import 'package:travelbuddy/screens/traveller_screen7_home.dart';
import 'package:travelbuddy/services/app_functions.dart';
import 'package:travelbuddy/services/booking_service.dart';
import 'package:travelbuddy/services/buddy_reviews.dart';
import 'package:travelbuddy/services/remote_content.dart';

/// A Monday morning, before the first slot.
final monday = DateTime(2027, 1, 4, 8);

BuddyProfile guide({
  List<String> days = const [],
  int? hourly = 350,
  int? halfDay = 1200,
  int? fullDay = 2200,
}) =>
    BuddyProfile(
      id: 'b1',
      name: 'Example Buddy',
      city: 'Visakhapatnam',
      place: 'Visakhapatnam, Andhra Pradesh',
      photos: [
        for (final name in ['rk_beach', 'rk_beach', 'rk_beach', 'rk_beach', 'rk_beach', 'rk_beach', 'rk_beach'])
          'assets/images/booking_$name.png',
      ],
      headline: 'Local Guide & Trekker',
      interests: const [
        'Beaches', 'Trekking', 'Food', 'Photography', 'Adventure', 'Culture', //
      ],
      languages: const ['English', 'Telugu', 'Hindi'],
      experience: '3 – 5 Years',
      education: 'Graduate',
      travelsWith: 'Solo / Group',
      age: 24,
      about: 'I love quiet beaches and scenic trails, and I enjoy helping '
          'travellers see the city safely.',
      highlights: const [
        'Local Insights', 'Safe & Friendly', 'Flexible Itineraries', //
        'Great Photos',
      ],
      quote: "Let's explore the real Vizag together!",
      areas: const ['RK Beach'],
      days: days,
      hourlyRate: hourly,
      halfDayRate: halfDay,
      fullDayRate: fullDay,
      rating: 4.8,
      reviewCount: 2,
      tripCount: 14,
    );

void main() {
  late List<Map<String, Object?>> requests;
  late Future<Map<String, dynamic>> Function(Map<String, Object?>) server;

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    requests = [];
    server = (body) async => {'busy': <Object>[], 'bookings': <Object>[]};
    final service = BookingService.instance;
    final load = BuddyReviews.load;
    BookingService.instance = BookingService(send: (body) {
      requests.add(body);
      return server(body);
    });
    BuddyReviews.load = (_) async => [
          BuddyReview.fromJson(const {
            'reviewer_name': 'Sample',
            'rating': 5,
            'comment': 'A lovely day.',
            'created_at': '2026-12-20T06:00:00Z',
          }),
        ];
    addTearDown(() {
      BookingService.instance = service;
      BuddyReviews.load = load;
      RemoteContent.buddies.content.value = null;
      TripCartStore.instance.clear();
    });
  });

  Future<void> show(WidgetTester tester, Widget screen,
      {double width = 390, double height = 1000, double text = 1}) async {
    // The real fonts, because the test font is far wider.
    await tester.runAsync(() async {
      final families =
          jsonDecode(await rootBundle.loadString('FontManifest.json')) as List;
      for (final family in families) {
        final loader = FontLoader(family['family'] as String);
        for (final font in family['fonts'] as List) {
          loader.addFont(rootBundle.load(font['asset'] as String));
        }
        await loader.load();
      }
    });
    tester.view.physicalSize = Size(width, height);
    tester.view.devicePixelRatio = 1;
    tester.platformDispatcher.textScaleFactorTestValue = text;
    addTearDown(tester.view.reset);
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
    await tester.pumpWidget(MaterialApp(key: UniqueKey(), home: screen));
    await tester.pumpAndSettle();
  }

  Future<void> tap(WidgetTester tester, Finder finder) async {
    await tester.ensureVisible(finder);
    await tester.pumpAndSettle();
    await tester.tap(finder);
    await tester.pumpAndSettle();
  }

  testWidgets('hours, half days and full days are priced from the rates',
      (tester) async {
    await show(tester, BookBuddyScreen(guide(), now: () => monday),
        height: 1300);
    expect(find.text('Hourly Guide with Example'), findsOneWidget);
    expect(find.text('₹350'), findsOneWidget);
    for (var i = 0; i < 5; i++) {
      await tap(tester, find.byTooltip('More hours'));
    }
    // The morning has four hours.
    expect(find.text('₹1,400'), findsOneWidget);
    expect(find.textContaining('(4 hours)'), findsOneWidget);

    await tap(tester, find.text('Half-Day Tour'));
    await tap(tester, find.text('Afternoon'));
    expect(find.textContaining('01:00 PM – 05:00 PM'), findsNWidgets(2));
    expect(find.text('₹1,200'), findsNWidgets(2));

    await tap(tester, find.text('Full-Day Tour'));
    await tap(tester, find.byTooltip('More adults'));
    await tap(tester, find.byTooltip('More children (below 12)'));
    await tap(tester, find.text('Add to Cart'));
    final item = TripCartStore.instance.items.single;
    expect(item.totalPrice, 2200);
    expect(item.timeslot, '09:00 AM – 05:00 PM');
    expect(item.dateLabel, '4 Jan 2027');
    expect(item.guestSummary, '2 Adults, 1 Child');
    expect(item.package!.toJson(),
        {'type': 'full_day', 'slot': null, 'hours': 8});
  });

  testWidgets('past, taken and off times cannot be chosen', (tester) async {
    server = (_) async => {
          'busy': [
            {
              'date': '2027-01-04',
              'slots': ['afternoon']
            },
          ],
        };
    // At ten, the morning has begun. Tuesday is a day off.
    await show(
        tester,
        BookBuddyScreen(guide(days: ['Mon', 'Wed']),
            now: () => DateTime(2027, 1, 4, 10)),
        height: 1300);
    expect(find.text('No longer available today'), findsOneWidget);
    expect(find.text('Already booked'), findsOneWidget);
    expect(find.textContaining('06:00 PM – 10:00 PM (1 hour)'), findsOneWidget);
    await tap(tester, find.text('5 Jan'));
    expect(find.textContaining('Today, 4 Jan 2027'), findsOneWidget);
    // A full day no longer fits today, so the next working day is chosen.
    await tap(tester, find.text('Full-Day Tour'));
    expect(find.textContaining('6 Jan 2027 • 09:00 AM'), findsOneWidget);
    await tap(tester, find.text('Add to Cart'));

    // What is in the cart is not offered again.
    await show(
        tester,
        BookBuddyScreen(guide(days: ['Mon', 'Wed']),
            now: () => DateTime(2027, 1, 6, 8)),
        height: 1300);
    expect(find.text('Already booked'), findsNWidgets(2));
  });

  testWidgets('only offered packages show, also when busy times fail',
      (tester) async {
    server = (_) async => throw Exception('offline');
    await show(
        tester,
        BookBuddyScreen(guide(hourly: null, fullDay: null),
            now: () => monday));
    expect(find.text('Hourly Guide'), findsNothing);
    expect(find.text('Full-Day Tour'), findsNothing);
    await tap(tester, find.text('Add to Cart'));
    expect(TripCartStore.instance.items.single.totalPrice, 1200);
  });

  testWidgets('a buddy is booked from their profile through to the server',
      (tester) async {
    server = (body) async => switch (body['action']) {
          'busy' => {'busy': <Object>[]},
          'create' => throw const AppFunctionConflict(
              'Example is already booked at this time.'),
          _ => {'bookings': <Object>[]},
        };
    RemoteContent.buddies.content.value = [guide()];
    await show(tester, TravellerHomeScreen(data: TravellerRegistrationData()),
        height: 900);
    await tap(tester, find.text('Buddies'));
    expect(find.text('4.8 (2 reviews)'), findsOneWidget);
    await tap(tester, find.text('View Profile'));
    expect(find.text('14 past trips'), findsOneWidget);
    expect(find.text('+2'), findsOneWidget);
    await tap(tester, find.text('Reviews'));
    expect(find.text('A lovely day.'), findsOneWidget);

    await tap(tester, find.text('Book with Example'));
    await tap(tester, find.text('Add to Cart'));
    expect(find.byType(BuddyProfileScreen), findsNothing);
    await tap(tester, find.text('View Cart'));
    expect(find.textContaining('1 Adult • ₹350'), findsOneWidget);
    // Straight to the traveller's details, as packages have no add-ons.
    await tap(tester, find.textContaining('Proceed to Booking'));
    expect(find.text('Review Booking'), findsOneWidget);

    final item = TripCartStore.instance.items.single;
    await show(
      tester,
      TravellerPaymentScreen(
        item: item,
        registrationData: TravellerRegistrationData(),
        finalAmount: item.totalPrice,
        selectedAddons: const [],
        contact: const BookingContact(
            name: 'A', email: 'a@example.com', phone: '1', travellers: []),
      ),
    );
    expect(find.textContaining('No payment is taken'), findsOneWidget);
    expect(find.textContaining('Promo'), findsNothing);
    expect(find.text('₹350'), findsNWidgets(2));
    await tester.tap(find.text('Confirm Booking'));
    await tester.pumpAndSettle();
    final sent = requests.last['booking']! as Map<String, Object?>;
    expect(sent['amount'], 350);
    expect(sent['discount'], 0);
    expect(sent['payment_method'], 'None');
    expect((sent['buddy_package']! as Map)['type'], 'hourly');
    expect(find.textContaining('already booked at this time'), findsOneWidget);
    expect(TripCartStore.instance.items, hasLength(1));
  });

  testWidgets('the buddy of a past trip can be rated once', (tester) async {
    final trip = <String, dynamic>{
      'id': 't1', 'booking_code': 'TB-1', 'title': 'Hourly Guide', //
      'date_label': '1 Jan 2020', 'start_date': '2020-01-01',
      'adults': 1, 'children': 0, 'infants': 0, 'total': 350,
      'payment_method': 'None', 'buddy_id': 'b1', 'buddy_name': 'Example',
    };
    server = (body) async {
      if (body['action'] == 'review') trip['review_rating'] = body['rating'];
      return {
        'bookings': [trip],
      };
    };
    await show(tester, const TravellerMyPlansScreen());
    expect(find.text('₹350'), findsOneWidget);
    await tap(tester, find.text('Hourly Guide'));
    expect(find.text('Not paid yet'), findsOneWidget);
    await tap(tester, find.text('Send Review'));
    expect(find.text('Choose how many stars to give.'), findsOneWidget);
    await tap(tester, find.byTooltip('4 stars'));
    await tap(tester, find.text('Send Review'));
    expect(find.text('Your Review'), findsOneWidget);
    expect(
        requests.singleWhere((body) => body['action'] == 'review')['rating'], 4);
  });

  testWidgets('both pages fit narrow phones and large text', (tester) async {
    for (final width in [320.0, 411.0]) {
      for (final text in [1.0, 1.3]) {
        for (final screen in [
          BookBuddyScreen(guide(), now: () => monday),
          BuddyProfileScreen(guide(), selected: false, canBook: true),
          const BuddyProfileScreen(BuddyProfile(id: 'x', name: 'Bare'),
              selected: true, canBook: false),
        ]) {
          await show(tester, screen, width: width, height: 760, text: text);
          await tester.drag(
              find.byType(SingleChildScrollView).first, const Offset(0, -500));
          await tester.pumpAndSettle();
          expect(tester.takeException(), isNull,
              reason: '$screen $width at $text');
        }
      }
    }
  });
}
