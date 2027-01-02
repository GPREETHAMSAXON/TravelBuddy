import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:travelbuddy/models/buddy_profile.dart';
import 'package:travelbuddy/models/buddy_search.dart';
import 'package:travelbuddy/models/traveller_registration_data.dart';
import 'package:travelbuddy/screens/traveller_buddies_screen.dart';
import 'package:travelbuddy/screens/traveller_place_options_screen.dart';
import 'package:travelbuddy/screens/traveller_screen7_home.dart';
import 'package:travelbuddy/services/remote_content.dart';
import 'package:travelbuddy/theme/app_theme.dart';

BuddyProfile buddy(String id, String name, String city, List<String> interests,
        {List<String> languages = const ['English'], String experience = ''}) =>
    BuddyProfile(
      id: id,
      name: name,
      city: city,
      place: city,
      interests: interests,
      languages: languages,
      experience: experience,
    );

final buddies = [
  buddy('1', 'Example One', 'Visakhapatnam', ['Heritage', 'Night Life'],
      experience: 'Less than 1 Year'),
  buddy('2', 'Sample Two', 'Hyderabad', ['Food', 'Photography', 'Beaches', 'Culture'],
      languages: ['Telugu', 'Hindi', 'English', 'Tamil', 'Kannada'],
      experience: '1 – 3 Years'),
  buddy('3', 'A Buddy With A Very Long Name', 'Visakhapatnam', ['Beaches'],
      languages: ['Telugu'], experience: '5+ Years'),
  // An admin may add someone with few details.
  buddy('4', 'Bare', '', [], languages: []),
];

void main() {
  final search = BuddySearch.instance;

  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    RemoteContent.buddies.content.value = buddies;
    addTearDown(() async {
      RemoteContent.buddies.content.value = null;
      await search.clear();
    });
  });

  Future<void> open(WidgetTester tester,
      {double width = 360, double text = 1}) async {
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
    await tester.pumpWidget(MaterialApp(
      key: UniqueKey(),
      home: TravellerHomeScreen(data: TravellerRegistrationData()),
    ));
    await tester.pump();
    await tester.tap(find.text('Buddies'));
    await tester.pumpAndSettle();
  }

  List<String> order() => [for (final b in search.apply(buddies)) b.id];

  test('buddies are ranked, filtered and sorted', () {
    expect(order(), ['1', '2', '3', '4']);
    search.togglePreference(BuddyPreference.beaches);
    expect(order(), ['2', '3', '1', '4']);
    search.togglePreference(BuddyPreference.food);
    expect(order(), ['2', '3', '1', '4']);
    search.clearPreferences();
    search.togglePreference(BuddyPreference.heritage);
    expect(order(), ['1', '2', '3', '4']);
    search.sort = BuddySort.experience;
    expect(order(), ['3', '2', '1', '4']);
    search.sort = BuddySort.name;
    expect(order(), ['3', '4', '1', '2']);
    search.sort = BuddySort.saved;
    search.toggleSaved(buddies[3]);
    expect(order(), ['4', '1', '2', '3']);
    search.city = 'Visakhapatnam';
    expect(order(), ['1', '3']);
    search.toggleLanguage('Telugu');
    expect(order(), ['3']);
  });

  testWidgets('the tab shows real buddies and moves matches up',
      (tester) async {
    await open(tester);
    expect(find.byType(TravellerBuddiesScreen), findsOneWidget);
    expect(find.textContaining('reviews'), findsNothing);
    await tester.tap(find.text('Photography').first);
    await tester.pumpAndSettle();
    expect(tester.widget<Text>(find.text('Photography').first).style!.color,
        AppTheme.primaryOrange);
    expect(tester.getTopLeft(find.text('Sample Two')).dy,
        lessThan(tester.getTopLeft(find.text('Example One')).dy));

    await tester.tap(find.text('All cities'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(ListTile, 'Hyderabad'));
    await tester.pumpAndSettle();
    expect(find.text('Example One'), findsNothing);

    await tester.tap(find.text('Edit'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Kannada'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Done'));
    await tester.pumpAndSettle();
    expect(find.text('Speaks Kannada'), findsOneWidget);
    search.city = 'Visakhapatnam';
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('Show all buddies'));
    await tester.tap(find.text('Show all buddies'));
    await tester.pumpAndSettle();
    expect(find.text('All cities'), findsOneWidget);
    expect(find.text('Sample Two'), findsOneWidget);
  });

  testWidgets('hearts are kept, and a chosen buddy joins the next trip',
      (tester) async {
    await open(tester);
    await tester.tap(find.byIcon(Icons.favorite_border_rounded).first);
    await tester.pumpAndSettle();
    expect(search.isSaved(buddies[0]), isTrue);
    final kept = await SharedPreferences.getInstance();
    expect(kept.getStringList('buddies.saved'), ['1']);

    await tester.tap(find.text('View Profile').first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Choose Example'));
    await tester.pumpAndSettle();
    expect(find.text('Chosen'), findsOneWidget);
    expect(find.textContaining('Now pick a place'), findsOneWidget);

    await tester.pumpWidget(const MaterialApp(
      home: TravellerPlaceOptionsScreen(
        title: 'RK Beach',
        categorySubtitle: 'Beach • Vizag',
        imagePath: 'assets/images/booking_rk_beach.png',
      ),
    ));
    await tester.pumpAndSettle();
    expect(find.text('Selected'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());

    await search.clear();
    expect(kept.getStringList('buddies.saved'), isEmpty);
    expect(search.chosen, isNull);
  });

  testWidgets('a chosen buddy who is no longer listed is not suggested',
      (tester) async {
    search.chosen = buddy('gone', 'Gone', '', []);
    await tester.pumpWidget(const MaterialApp(
      home: TravellerPlaceOptionsScreen(
        title: 'RK Beach',
        categorySubtitle: 'Beach • Vizag',
        imagePath: 'assets/images/booking_rk_beach.png',
      ),
    ));
    await tester.pumpAndSettle();
    expect(find.text('Selected'), findsNothing);
  });

  testWidgets('missing buddies are explained, and Reels opens from Home',
      (tester) async {
    RemoteContent.buddies.content.value = null;
    await open(tester);
    expect(find.text('Buddies could not be loaded.'), findsOneWidget);
    RemoteContent.buddies.content.value = [];
    await tester.pumpAndSettle();
    expect(find.textContaining('No buddies are available'), findsOneWidget);
    await tester.tap(find.text('Home'));
    await tester.pumpAndSettle();
    expect(find.text('Watch Reels'), findsOneWidget);
  });

  testWidgets('the tab fits narrow phones and large text', (tester) async {
    for (final width in [320.0, 411.0]) {
      for (final text in [1.0, 1.3]) {
        await open(tester, width: width, text: text);
        await tester.drag(find.byType(ListView), const Offset(0, -500));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: '$width at $text');
      }
    }
  });
}
