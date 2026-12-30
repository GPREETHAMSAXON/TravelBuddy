import 'dart:convert';

import 'package:firebase_messaging/firebase_messaging.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/api/messaging_api.dart';
import 'package:travelbuddy/services/push.dart';

void main() {
  test('an offer notification reads its link, picture and buttons', () {
    final n = AppNotification({
      'id': 'n1',
      'kind': 'meal.lunch',
      'title': '🍛 20% OFF · Beach café',
      'body': 'Free coffee. Use code VIZAG20.',
      'createdAt': '2026-12-29T07:15:00Z',
      'read': false,
      'data': {
        'link': 'tb://offers/o1',
        'image': 'https://media.example/x.jpg',
        'actions': jsonEncode([
          {'id': 'view', 'title': 'View offer', 'link': 'tb://offers/o1'},
          {'id': 'later', 'title': 'Remind me later'},
        ]),
      },
    });
    expect(n.isOffer, isTrue);
    expect(n.link, 'tb://offers/o1');
    expect(n.image, 'https://media.example/x.jpg');
    expect(n.actions.map((a) => a.id), ['view', 'later']);
    expect(n.actions.first.link, 'tb://offers/o1');
    expect(n.actions.last.link, isNull);
  });

  test('older notifications without buttons still open their booking', () {
    final n = AppNotification({
      'id': 'n2',
      'kind': 'booking.accepted',
      'title': 'Trip accepted',
      'body': 'Ravi accepted',
      'data': {'bookingId': 'b1', 'actions': 'not json'},
    });
    expect(n.isOffer, isFalse);
    expect(n.bookingId, 'b1');
    expect(n.actions, isEmpty);
    expect(n.link, isNull);
  });

  test('notification preferences round-trip', () {
    final p = NotificationPreferences.fromJson({'chat': false, 'quietStart': '23:00'});
    expect(p.chat, isFalse);
    expect(p.mealIdeas, isTrue);
    expect(p.toJson(), {
      'chat': false,
      'reminders': true,
      'offers': true,
      'mealIdeas': true,
      'quietStart': '23:00',
      'quietEnd': '08:00',
    });
  });

  test('Firebase console messages become app notifications', () {
    final d = pushData({'link': 'tb://reels'},
        const RemoteNotification(title: 'New year offer', body: '20% off trips', android: AndroidNotification(imageUrl: 'https://x/y.jpg')));
    expect(d['tb_title'], 'New year offer');
    expect(d['tb_body'], '20% off trips');
    expect(d['tb_image'], 'https://x/y.jpg');
    expect(d['tb_channel'], 'offers');
    expect(d['tb_link'], 'tb://reels');
    final ours = {'tb_title': 'Payment received'};
    expect(pushData(ours, const RemoteNotification(title: 'x')), same(ours));
    expect(pushData({'a': 1}, null), {'a': 1});
  });
}
