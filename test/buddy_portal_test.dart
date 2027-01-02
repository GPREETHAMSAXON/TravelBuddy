import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/main.dart';
import 'package:travelbuddy/screens/buddy_profile_form_screen.dart';
import 'package:travelbuddy/screens/buddy_verify_email_screen.dart';
import 'package:travelbuddy/screens/screen1_login.dart';
import 'package:travelbuddy/screens/screen2_identity.dart';
import 'package:travelbuddy/screens/screen5_dashboard.dart';
import 'package:travelbuddy/services/app_functions.dart';
import 'package:travelbuddy/services/auth_service.dart';
import 'package:travelbuddy/services/buddy_service.dart';
import 'package:travelbuddy/widgets/login_input_field.dart';

import 'widget_test.dart' show FakeAuthService;

/// Stands in for the app-buddy function.
class FakeServer {
  Map<String, dynamic> record = {
    'full_name': 'Example Buddy',
    'email': 'buddy@example.com',
    'phone_number': null,
    'languages': <String>[],
    'verification_status': 'pending',
  };
  Object? failure;
  final actions = <Object?>[];

  Future<Map<String, dynamic>> call(Map<String, Object?> body) async {
    actions.add(body['action']);
    if (failure != null) throw failure!;
    if (body['action'] == 'save') {
      record = {...record, ...body['profile']! as Map<String, Object?>};
    }
    return {'buddy': record};
  }

  void fillIn() => record = {
        ...record,
        'phone_number': '+91 9000000000',
        'city': 'Visakhapatnam',
        'state': 'Andhra Pradesh',
        'languages': ['Telugu', 'Odia'],
        'areas_covered': ['Kailasagiri', 'Araku Valley'],
        'interests': ['Beaches', 'Food'],
        'guide_experience': '1 – 3 Years',
        'about': 'Shows travellers quiet beaches and good local food.',
        'available_days': ['Sat', 'Sun'],
        'id_type': 'Voter ID',
        'id_submitted_at': '2026-12-31T10:00:00Z',
      };
}

void main() {
  late FakeServer server;
  late FakeAuthService auth;

  setUp(() {
    server = FakeServer();
    auth = FakeAuthService();
    final original = BuddyService.instance;
    addTearDown(() => BuddyService.instance = original);
    BuddyService.instance = BuddyService(send: server.call);
  });

  Future<void> open(WidgetTester tester,
      {double width = 360, double text = 1, bool verified = true}) async {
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
    tester.view.physicalSize = Size(width, 804);
    tester.view.devicePixelRatio = 1;
    tester.platformDispatcher.textScaleFactorTestValue = text;
    addTearDown(tester.view.reset);
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
    await auth.signInWithEmailPassword(
        email: 'buddy@example.com', password: 'x', role: UserRole.buddy);
    auth.linkOpened = verified;
    if (verified) await auth.refreshEmailVerified();
    BuddyService.instance.clear();
    await tester
        .pumpWidget(TravelBuddyApp(key: UniqueKey(), authService: auth));
    await tester.pumpAndSettle();
  }

  Future<void> tap(WidgetTester tester, String text) async {
    await tester.ensureVisible(find.text(text).first);
    await tester.pumpAndSettle();
    await tester.tap(find.text(text).first);
    await tester.pumpAndSettle();
  }

  testWidgets('nothing is stored until the email is verified', (tester) async {
    await open(tester, verified: false);
    expect(find.byType(BuddyVerifyEmailScreen), findsOneWidget);
    expect(find.text('buddy@example.com'), findsOneWidget);

    await tap(tester, 'I Have Verified');
    expect(find.textContaining('not verified yet'), findsOneWidget);
    expect(server.actions, isEmpty);

    await tap(tester, 'Send the link again');
    expect(auth.verificationEmails, 1);
    expect(find.textContaining('Send again in'), findsOneWidget);
    await tester.tap(find.textContaining('Send again in'));
    expect(auth.verificationEmails, 1);
    await tester.pump(const Duration(seconds: 61));
    expect(find.text('Send the link again'), findsOneWidget);

    // Opening the link and coming back is enough.
    auth.linkOpened = true;
    for (final state in [
      AppLifecycleState.inactive,
      AppLifecycleState.hidden,
      AppLifecycleState.paused,
      AppLifecycleState.hidden,
      AppLifecycleState.inactive,
      AppLifecycleState.resumed,
    ]) {
      tester.binding.handleAppLifecycleStateChanged(state);
    }
    await tester.pumpAndSettle();
    expect(find.byType(BuddyProfileFormScreen), findsOneWidget);
    expect(server.actions, ['get']);
  });

  testWidgets('a new buddy fills in the profile, then sends the ID',
      (tester) async {
    await open(tester);
    await tap(tester, 'Save and Continue');
    expect(find.text('Enter a valid mobile number.'), findsOneWidget);
    expect(server.actions, ['get']);

    await tester.enterText(find.byType(TextField).at(1), '+91 9000000000');
    await tap(tester, 'Visakhapatnam');
    await tap(tester, 'Telugu');
    await tap(tester, '+ Add a language');
    await tester.enterText(find.byType(TextField).last, 'Odia');
    await tester.tap(find.text('Add'));
    await tester.pumpAndSettle();
    await tap(tester, 'Sun');
    await tap(tester, 'Sat');

    server.failure =
        const AppFunctionConflict('Another buddy already uses this number.');
    await tap(tester, 'Save and Continue');
    expect(find.text('Another buddy already uses this number.'), findsOneWidget);

    server.failure = null;
    await tap(tester, 'Save and Continue');
    expect(find.byType(Screen2IdentityVerification), findsOneWidget);
    expect(server.record['city'], 'Visakhapatnam');
    expect(server.record['languages'], ['Telugu', 'Odia']);
    expect(server.record['available_days'], ['Sat', 'Sun']);
  });

  testWidgets('the profile tab shows only what was saved', (tester) async {
    server.fillIn();
    await open(tester);
    await tester.tap(find.text('View\nProfile'), warnIfMissed: false);
    await tester.ensureVisible(find.text('View\nProfile'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('View\nProfile'));
    await tester.pumpAndSettle();
    expect(find.byIcon(Icons.verified_rounded), findsNothing);
    expect(find.textContaining('50 reviews'), findsNothing);
    expect(find.text('Hindi'), findsNothing);

    await tester.tap(find.text('Edit'));
    await tester.pumpAndSettle();
    expect(find.text('Araku Valley'), findsOneWidget);
    await tap(tester, 'Food');
    await tap(tester, 'Save Profile');
    expect(server.record['interests'], ['Beaches']);
    expect(server.record['state'], 'Andhra Pradesh');
    expect(find.byType(BuddyProfileFormScreen), findsNothing);
  });

  testWidgets('prices, photos and details are saved for travellers',
      (tester) async {
    server.fillIn();
    server.record['photo_paths'] = ['one.jpg', 'two.jpg'];
    await open(tester);
    await tap(tester, 'Edit Profile');
    final form = find.byType(BuddyProfileFormScreen);
    Finder field(String label) => find.descendant(
        of: find.widgetWithText(LoginInputField, label),
        matching: find.byType(TextField));
    Future<void> type(String label, String text) async {
      await tester.ensureVisible(field(label));
      await tester.enterText(field(label), text);
    }

    await type('One Hour (₹)', '20');
    await tap(tester, 'Save Profile');
    expect(find.textContaining('Enter prices between'), findsOneWidget);
    await type('One Hour (₹)', '1,350');
    await type('Headline', 'Local Guide');
    await tap(tester, 'Solo / Group');
    await tap(tester, 'Great Photos');

    await tester.ensureVisible(find.bySemanticsLabel('Photo 2'));
    await tester.pump(const Duration(seconds: 1));
    await tester.tap(find.bySemanticsLabel('Photo 2'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Make Main Photo'));
    await tester.pumpAndSettle();
    expect(server.actions.last, 'main_photo');

    await tap(tester, 'Save Profile');
    expect(form, findsNothing);
    expect(server.record['hourly_rate'], 1350);
    expect(server.record['half_day_rate'], isNull);
    expect(server.record['headline'], 'Local Guide');
    expect(server.record['travels_with'], 'Solo / Group');
    expect(server.record['highlights'], ['Great Photos']);
  });

  testWidgets('an approved name cannot be edited', (tester) async {
    server.fillIn();
    server.record['verification_status'] = 'verified';
    await open(tester);
    expect(find.text('You are live'), findsOneWidget);
    await tap(tester, 'Edit Profile');
    expect(find.textContaining('Your approved name'), findsOneWidget);
    expect(find.text('Full Name'), findsNothing);
  });

  testWidgets('a refused account sees why and can sign out', (tester) async {
    server.failure =
        const AppFunctionConflict('This account is registered as a traveller.');
    await open(tester);
    expect(find.text('This account is registered as a traveller.'),
        findsOneWidget);

    server.failure = Exception('offline');
    await tap(tester, 'Try Again');
    expect(find.textContaining('could not be loaded'), findsOneWidget);

    await tap(tester, 'Sign in with another account');
    expect(find.byType(Screen1Login), findsOneWidget);
    expect(auth.currentUser, isNull);
  });

  testWidgets('a reply after signing out is dropped', (tester) async {
    final loading = BuddyService.instance.load();
    BuddyService.instance.clear();
    await loading;
    expect(BuddyService.instance.account, isNull);
  });

  testWidgets('the buddy screens fit narrow phones and large text',
      (tester) async {
    for (final width in [320.0, 411.0]) {
      for (final text in [1.0, 1.3]) {
        final reason = '$width at $text';
        await open(tester, width: width, text: text, verified: false);
        expect(tester.takeException(), isNull, reason: 'verify $reason');
        server = FakeServer();
        BuddyService.instance = BuddyService(send: server.call);
        await open(tester, width: width, text: text);
        expect(find.byType(BuddyProfileFormScreen), findsOneWidget);
        expect(tester.takeException(), isNull, reason: 'form $reason');
        server.fillIn();
        server.record['verification_status'] = 'verified';
        await open(tester, width: width, text: text);
        expect(find.byType(Screen5BuddyDashboard), findsOneWidget);
        expect(tester.takeException(), isNull, reason: 'home $reason');
        await tester.ensureVisible(find.text('View\nProfile'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('View\nProfile'));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: 'profile $reason');
      }
    }
  });
}
