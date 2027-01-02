import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/models/buddy_profile.dart';
import 'package:travelbuddy/models/traveller_registration_data.dart';
import 'package:travelbuddy/models/trip_booking.dart';
import 'package:travelbuddy/models/trip_cart_item.dart';
import 'package:travelbuddy/screens/traveller_booking_step3_payment.dart';
import 'package:travelbuddy/screens/traveller_place_options_screen.dart';
import 'package:travelbuddy/services/app_functions.dart';
import 'package:travelbuddy/services/booking_service.dart';
import 'package:travelbuddy/services/remote_content.dart';

final buddies = [
  BuddyProfile.fromJson(const {
    'id': 'b1',
    'full_name': 'Example Buddy One',
    'city': 'Visakhapatnam',
    'state': 'Andhra Pradesh',
    'areas_covered': ['RK Beach', 'Kailasagiri', 'Rushikonda'],
    'languages': ['Telugu', 'English', 'Hindi'],
    'interests': ['Beaches', 'Food'],
    'guide_experience': '3 years',
    'about': 'Shows travellers the quiet beaches and the best local food.',
  }),
  // Accounts copied from sign-in may hold only a name.
  BuddyProfile.fromJson(const {'id': 'b2', 'full_name': 'Sample'}),
  BuddyProfile.fromJson(const {
    'id': 'b3',
    'full_name': 'A Buddy With A Very Long Name',
    'languages': ['English'],
  }),
];

void main() {
  setUp(() => addTearDown(() {
        RemoteContent.buddies.content.value = null;
        TripCartStore.instance.clear();
      }));

  Future<void> open(WidgetTester tester, {double width = 360, double text = 1}) async {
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
    tester.view.physicalSize = Size(width, 900);
    tester.view.devicePixelRatio = 1;
    tester.platformDispatcher.textScaleFactorTestValue = text;
    addTearDown(tester.view.reset);
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
    await tester.pumpWidget(const MaterialApp(home: Text('Home')));
    tester.state<NavigatorState>(find.byType(Navigator)).push(
          MaterialPageRoute<void>(
            builder: (_) => const TravellerPlaceOptionsScreen(
              title: 'RK Beach',
              categorySubtitle: 'Beach • Vizag',
              imagePath: 'assets/images/booking_rk_beach.png',
            ),
          ),
        );
    await tester.pumpAndSettle();
  }

  testWidgets('a buddy is chosen from their profile and kept with the trip',
      (tester) async {
    RemoteContent.buddies.content.value = buddies;
    await open(tester);
    expect(find.text('Select Quantity'), findsNothing);

    // Looking at a profile does not choose the buddy.
    await tester.tap(find.text('Example Buddy One'));
    await tester.pumpAndSettle();
    expect(find.text('Visakhapatnam, Andhra Pradesh'), findsOneWidget);
    await tester.tap(find.text('Experience').first);
    await tester.pumpAndSettle();
    expect(find.text('Kailasagiri'), findsOneWidget);
    await tester.tap(find.byTooltip('Back'));
    await tester.pumpAndSettle();
    expect(find.text('Selected'), findsNothing);

    await tester.tap(find.text('Example Buddy One'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Choose Example'));
    await tester.pumpAndSettle();
    expect(find.text('Selected'), findsOneWidget);

    await tester.tap(find.text('Example Buddy One'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Remove from Trip'));
    await tester.pumpAndSettle();
    expect(find.text('Selected'), findsNothing);

    await tester.tap(find.text('Sample'));
    await tester.pumpAndSettle();
    expect(find.textContaining('has not written'), findsOneWidget);
    await tester.tap(find.text('Choose Sample'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Add to Cart'));
    await tester.pumpAndSettle();
    final item = TripCartStore.instance.items.single;
    expect(item.buddy?.id, 'b2');
    expect(item.guestSummary, '1 Adult');
    expect(tester.takeException(), isNull);
  });

  testWidgets('a trip can be added without a buddy', (tester) async {
    await open(tester);
    expect(find.textContaining('could not be loaded'), findsOneWidget);
    RemoteContent.buddies.content.value = [];
    await tester.pumpAndSettle();
    expect(find.textContaining('No buddies are available'), findsOneWidget);
    await tester.tap(find.text('Add to Cart'));
    await tester.pumpAndSettle();
    expect(TripCartStore.instance.items.single.buddy, isNull);
  });

  testWidgets('the picker fits narrow phones and large text', (tester) async {
    RemoteContent.buddies.content.value = buddies;
    for (final width in [320.0, 411.0]) {
      for (final text in [1.0, 1.3]) {
        await open(tester, width: width, text: text);
        await tester.ensureVisible(find.text('Example Buddy One'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('Example Buddy One'));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: '$width at $text');
      }
    }
  });

  testWidgets('the booking sends the buddy and says when they are gone',
      (tester) async {
    Map<String, Object?>? sent;
    final original = BookingService.instance;
    addTearDown(() => BookingService.instance = original);
    BookingService.instance = BookingService(send: (body) async {
      sent = body['booking']! as Map<String, Object?>;
      throw const AppFunctionConflict();
    });
    await tester.pumpWidget(MaterialApp(
      home: TravellerPaymentScreen(
        item: TripCartItem(
          id: 'cart',
          title: 'RK Beach',
          subtitle: 'Beach',
          imagePath: 'assets/images/booking_rk_beach.png',
          dateLabel: '5 Jan 2027',
          timeslot: '11:00 AM',
          adults: 1,
          children: 0,
          infants: 0,
          totalPrice: 499,
          buddy: buddies.first,
        ),
        registrationData: TravellerRegistrationData(),
        finalAmount: 499,
        selectedAddons: const [],
        contact: const BookingContact(
            name: 'A', email: 'a@example.com', phone: '1', travellers: []),
      ),
    ));
    expect(find.text('Buddy: Example Buddy One'), findsOneWidget);
    await tester.tap(find.byIcon(Icons.arrow_forward_rounded));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(sent!['buddy_id'], 'b1');
    expect(find.textContaining('Example Buddy One is no longer available'),
        findsOneWidget);
  });
}
