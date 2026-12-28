import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/main.dart';
import 'package:travelbuddy/screens/screen1_login.dart';
import 'package:travelbuddy/widgets/login_input_field.dart';

import 'widget_test.dart' show FakeAuthService;

void main() {
  testWidgets('login fits phones and keeps the fields clear of the photo',
      (tester) async {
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
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);

    for (final width in [320.0, 360.0, 411.0]) {
      for (final scale in [1.0, 1.3]) {
        tester.view.physicalSize = Size(width, 804);
        tester.view.padding = const FakeViewPadding(top: 36);
        tester.platformDispatcher.textScaleFactorTestValue = scale;
        await tester.pumpWidget(TravelBuddyApp(
          key: UniqueKey(),
          authService: FakeAuthService(),
        ));
        await tester.pumpAndSettle();
        await tester.tap(find.text('Skip'));
        await tester.pumpAndSettle();

        final photo = find.byWidgetPredicate((w) =>
            w is Image &&
            w.image is AssetImage &&
            (w.image as AssetImage).assetName.contains('beach_login'));
        await tester.runAsync(
            () => precacheImage(tester.widget<Image>(photo).image,
                tester.element(find.byType(Screen1Login))));
        await tester.pumpAndSettle();

        final fields = find.byType(LoginInputField);
        expect(
          tester.getTopLeft(fields.first).dy - tester.getBottomLeft(photo).dy,
          20,
        );
        expect(tester.getSize(fields.at(0)).height,
            tester.getSize(fields.at(1)).height);
        expect(tester.takeException(), isNull, reason: '$width at $scale');
        // SHOT
      }
    }
  });
}
