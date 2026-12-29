import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/services/app_update.dart';
import 'package:travelbuddy/services/content_bridge.dart';

void main() {
  group('ContentBridge.start24h', () {
    test('converts the time slots the place screen offers', () {
      expect(ContentBridge.start24h('09:00 AM'), '09:00');
      expect(ContentBridge.start24h('11:00 AM'), '11:00');
      expect(ContentBridge.start24h('01:00 PM'), '13:00');
      expect(ContentBridge.start24h('04:00 PM'), '16:00');
      expect(ContentBridge.start24h('12:00 PM'), '12:00');
      expect(ContentBridge.start24h('12:30 AM'), '00:30');
      expect(ContentBridge.start24h('17:45'), '17:45');
    });

    test('leaves unknown formats to the server', () {
      expect(ContentBridge.start24h('Morning'), isNull);
      expect(ContentBridge.start24h('25:00'), isNull);
    });
  });

  group('AppUpdate.buildOf', () {
    test('reads the build number from release tags', () {
      expect(AppUpdate.buildOf('app-v12'), 12);
      expect(AppUpdate.buildOf(' app-v3 '), 3);
    });

    test('ignores other tags', () {
      expect(AppUpdate.buildOf('v1.0.0'), isNull);
      expect(AppUpdate.buildOf('app-v'), isNull);
    });

    test('local builds never ask to update', () {
      expect(AppUpdate.currentBuild, 0);
    });
  });
}
