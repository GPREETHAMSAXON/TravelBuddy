import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/app_features.dart';
import 'package:travelbuddy/models/traveller_registration_data.dart';
import 'package:travelbuddy/models/trip_booking.dart';
import 'package:travelbuddy/models/trip_cart_item.dart';
import 'package:travelbuddy/screens/traveller_booking_step1_complete.dart';
import 'package:travelbuddy/screens/traveller_booking_step3_payment.dart';
import 'package:travelbuddy/screens/traveller_booking_step4_confirmed.dart';
import 'package:travelbuddy/screens/traveller_place_options_screen.dart';
import 'package:travelbuddy/screens/traveller_plan_trip_results_screen.dart';
import 'package:travelbuddy/screens/traveller_screen7_home.dart';

void main() {
  final person = TravellerRegistrationData(fullName: 'Asha Rao');
  final trip = TripCartItem(
    id: 'cart',
    title: 'Rushikonda Beach',
    subtitle: 'Beach • Vizag',
    imagePath: 'assets/images/booking_rushikonda.png',
    dateLabel: '5 Jan 2027',
    timeslot: '11:00 AM',
    adults: 2,
    children: 0,
    infants: 0,
    totalPrice: 998,
  );
  final screens = <String, Widget>{
    'home': TravellerHomeScreen(data: person),
    'options': const TravellerPlaceOptionsScreen(
      title: 'Rushikonda Beach',
      categorySubtitle: 'Beach • Vizag',
      imagePath: 'assets/images/booking_rushikonda.png',
    ),
    'results': TravellerPlanTripResultsScreen(
      registrationData: person,
      destination: 'Visakhapatnam',
      dateLabel: '5 Jan 2027',
      startDate: DateTime(2027, 1, 5),
      endDate: DateTime(2027, 1, 6),
    ),
    'step1':
        TravellerCompleteBookingScreen(item: trip, registrationData: person),
    'confirm': TravellerPaymentScreen(
      item: trip,
      registrationData: person,
      finalAmount: 998,
      selectedAddons: const ['Local Guide Tour'],
      contact: const BookingContact(
        name: 'Asha Rao',
        email: 'asha@example.com',
        phone: '+91 5550100',
        travellers: [],
      ),
    ),
    'confirmed': TravellerBookingConfirmedScreen(
      item: trip,
      registrationData: person,
      bookingCode: 'TB-000001',
      paidAmount: 0,
      paymentMethod: 'None',
    ),
  };

  for (final MapEntry(key: name, value: screen) in screens.entries) {
    testWidgets('$name shows no trip price', (tester) async {
      // The real fonts, because the test font is far wider.
      await tester.runAsync(() async {
        final families = jsonDecode(
            await rootBundle.loadString('FontManifest.json')) as List;
        for (final family in families) {
          final loader = FontLoader(family['family'] as String);
          for (final font in family['fonts'] as List) {
            loader.addFont(rootBundle.load(font['asset'] as String));
          }
          await loader.load();
        }
      });
      // Tall, so that lists build everything.
      tester.view.physicalSize = const Size(360, 1500);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(MaterialApp(home: screen));
      await tester.pump(const Duration(seconds: 1));
      if (name == 'home') {
        // It opens on Reels.
        await tester.tap(find.text('Home'));
        await tester.pump(const Duration(seconds: 1));
      }
      expect(find.textContaining('₹', findRichText: true), findsNothing);
      expect(find.textContaining('per person', findRichText: true),
          findsNothing);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 1));
    }, skip: AppFeatures.tripPricing);
  }
}
