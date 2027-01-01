import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/services/payments.dart';
import 'package:travelbuddy/web/app_only_note.dart';
import 'package:travelbuddy/web/razorpay_checkout.dart';
import 'package:travelbuddy/web/web_config.dart';

// The website's pieces must leave the apps exactly as they were.
void main() {
  test('without web settings Firebase on the web stays off', () async {
    expect(WebConfig.firebase, isNull);
    expect(await WebConfig.initFirebase(), isFalse); // never on a phone
  });

  test('the apps use the Razorpay plugin, not the web checkout', () {
    expect(PaymentFlow.supported, isTrue); // flutter test runs as Android
    expect(() => openWebCheckout(const {}), throwsUnsupportedError);
  });

  test('the Get the app link points at the newest APK', () {
    expect(WebConfig.apkUrl, endsWith('/releases/latest/download/TravelBuddy.apk'));
  });

  testWidgets('app-only notes show nothing in the apps', (tester) async {
    await tester.pumpWidget(const MaterialApp(home: Scaffold(body: AppOnlyNote(message: 'Only in the app'))));
    expect(find.text('Only in the app'), findsNothing);
    expect(find.text('Get the app'), findsNothing);
  });
}
