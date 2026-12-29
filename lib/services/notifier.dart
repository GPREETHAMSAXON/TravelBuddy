import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_local_notifications/flutter_local_notifications.dart';
import 'package:http/http.dart' as http;
import 'package:timezone/data/latest_all.dart' as tzdata;
import 'package:timezone/timezone.dart' as tz;

/// Draws the app's notifications: channels, pictures, buttons and
/// "remind me later". Pushes arrive as data (see the backend's fcmData):
/// tb_title, tb_body, tb_channel, tb_image, tb_link, tb_id, tb_actions.
class Notifier {
  Notifier._();

  static final FlutterLocalNotificationsPlugin _plugin = FlutterLocalNotificationsPlugin();
  static bool _ready = false;

  /// Called when a notification or one of its buttons is tapped, with the
  /// notification's data, the button's id (null for the notification itself)
  /// and the link to open.
  static void Function(Map<String, dynamic> data, String? action, String? link)? onOpen;

  static const _icon = 'ic_stat_travelbuddy';
  static const _brand = Color(0xFFFF5E36);

  /// One per kind, so people can mute offers but keep bookings.
  static const channels = <AndroidNotificationChannel>[
    AndroidNotificationChannel('bookings', 'Trips and requests',
        description: 'Booking requests, acceptances and trip updates', importance: Importance.high),
    AndroidNotificationChannel('payments', 'Payments',
        description: 'Payment confirmed or failed, refunds and payouts', importance: Importance.high),
    AndroidNotificationChannel('chat', 'Messages', description: 'Messages from your buddy or traveller', importance: Importance.high),
    AndroidNotificationChannel('safety', 'Safety alerts', description: 'SOS alerts', importance: Importance.max),
    AndroidNotificationChannel('reminders', 'Trip reminders', description: 'Your trip tomorrow and in an hour', importance: Importance.high),
    AndroidNotificationChannel('offers', 'Offers and ideas',
        description: 'Meal-time ideas, discounts and news', importance: Importance.defaultImportance),
  ];

  static bool get _supported =>
      !kIsWeb && (defaultTargetPlatform == TargetPlatform.android || defaultTargetPlatform == TargetPlatform.iOS);

  /// Safe to call more than once and from a background isolate.
  static Future<void> init() async {
    if (_ready || !_supported) return;
    tzdata.initializeTimeZones();
    await _plugin.initialize(
      settings: const InitializationSettings(
        android: AndroidInitializationSettings(_icon),
        iOS: DarwinInitializationSettings(
          requestAlertPermission: false,
          requestBadgePermission: false,
          requestSoundPermission: false,
        ),
      ),
      onDidReceiveNotificationResponse: _respond,
      onDidReceiveBackgroundNotificationResponse: notificationBackgroundResponse,
    );
    final android = _plugin.resolvePlatformSpecificImplementation<AndroidFlutterLocalNotificationsPlugin>();
    for (final c in channels) {
      await android?.createNotificationChannel(c);
    }
    _ready = true;
  }

  /// Android 13 and later ask before showing notifications.
  static Future<void> askPermission() async {
    await init();
    final android = _plugin.resolvePlatformSpecificImplementation<AndroidFlutterLocalNotificationsPlugin>();
    await android?.requestNotificationsPermission();
  }

  /// If a tap on a notification started the app, handle it once the first
  /// screen is up.
  static Future<void> handleLaunch() async {
    if (!_supported) return;
    await init();
    final details = await _plugin.getNotificationAppLaunchDetails();
    final r = details?.notificationResponse;
    if (details?.didNotificationLaunchApp == true && r != null) {
      Future.delayed(const Duration(milliseconds: 900), () => _respond(r));
    }
  }

  static int _idFor(Map<String, dynamic> data) =>
      ((data['tb_id'] as String?) ?? '${data['tb_title']}${DateTime.now().millisecondsSinceEpoch}').hashCode & 0x7fffffff;

  static AndroidNotificationChannel _channel(String? id) =>
      channels.firstWhere((c) => c.id == id, orElse: () => channels.first);

  static List<Map<String, dynamic>> _actions(Map<String, dynamic> data) {
    try {
      final raw = data['tb_actions'];
      final list = raw is String ? jsonDecode(raw) : raw;
      if (list is List) return [for (final a in list) if (a is Map) a.cast<String, dynamic>()];
    } catch (_) {}
    return const [];
  }

  static Future<Uint8List?> _download(String url) async {
    if (!url.startsWith('https://')) return null;
    try {
      final r = await http.get(Uri.parse(url)).timeout(const Duration(seconds: 8));
      if (r.statusCode == 200 && r.bodyBytes.length < 4 << 20) return r.bodyBytes;
    } catch (_) {}
    return null;
  }

  static NotificationDetails _details(Map<String, dynamic> data, {Uint8List? picture, bool buttons = true}) {
    final ch = _channel(data['tb_channel'] as String?);
    final title = data['tb_title'] as String? ?? '';
    final body = data['tb_body'] as String? ?? '';
    final StyleInformation style = picture != null
        ? BigPictureStyleInformation(
            ByteArrayAndroidBitmap(picture),
            contentTitle: title,
            summaryText: body,
            hideExpandedLargeIcon: true,
          )
        : BigTextStyleInformation(body, contentTitle: title);
    return NotificationDetails(
      android: AndroidNotificationDetails(
        ch.id,
        ch.name,
        channelDescription: ch.description,
        importance: ch.importance,
        priority: ch.id == 'offers' ? Priority.defaultPriority : Priority.high,
        icon: _icon,
        color: _brand,
        largeIcon: picture != null ? ByteArrayAndroidBitmap(picture) : null,
        styleInformation: style,
        category: switch (ch.id) {
          'chat' => AndroidNotificationCategory.message,
          'safety' => AndroidNotificationCategory.alarm,
          'reminders' => AndroidNotificationCategory.reminder,
          'offers' => AndroidNotificationCategory.recommendation,
          _ => AndroidNotificationCategory.event,
        },
        actions: buttons
            ? [
                for (final a in _actions(data))
                  AndroidNotificationAction(
                    a['id'] as String? ?? 'open',
                    a['title'] as String? ?? 'Open',
                    // "Remind me later" works without opening the app.
                    showsUserInterface: a['id'] != 'later',
                  ),
              ]
            : null,
      ),
      iOS: const DarwinNotificationDetails(presentAlert: true, presentSound: true),
    );
  }

  /// Draws a push. Returns false when it isn't one of ours.
  static Future<bool> show(Map<String, dynamic> data) async {
    if (!_supported || data['tb_title'] == null) return false;
    await init();
    final image = data['tb_image'] as String?;
    final picture = image == null ? null : await _download(image);
    await _plugin.show(
      id: _idFor(data),
      title: data['tb_title'] as String?,
      body: data['tb_body'] as String?,
      notificationDetails: _details(data, picture: picture),
      payload: jsonEncode(data),
    );
    return true;
  }

  /// Shows the notification again in an hour, without the button.
  static Future<void> remindLater(NotificationResponse r) async {
    await init();
    final data = _decode(r.payload);
    if (data['tb_title'] == null) return;
    data['tb_actions'] = jsonEncode([
      for (final a in _actions(data))
        if (a['id'] != 'later') a,
    ]);
    await _plugin.zonedSchedule(
      id: (r.id ?? _idFor(data)) ^ 0x1000,
      title: data['tb_title'] as String?,
      body: data['tb_body'] as String?,
      scheduledDate: tz.TZDateTime.now(tz.UTC).add(const Duration(hours: 1)),
      notificationDetails: _details(data),
      androidScheduleMode: AndroidScheduleMode.inexactAllowWhileIdle,
      payload: jsonEncode(data),
    );
  }

  static Map<String, dynamic> _decode(String? payload) {
    try {
      final d = jsonDecode(payload ?? '');
      if (d is Map) return d.cast<String, dynamic>();
    } catch (_) {}
    return <String, dynamic>{};
  }

  static void _respond(NotificationResponse r) {
    if (r.actionId == 'later') {
      remindLater(r);
      return;
    }
    final data = _decode(r.payload);
    String? link = data['tb_link'] as String?;
    if (r.actionId != null) {
      for (final a in _actions(data)) {
        if (a['id'] == r.actionId && a['link'] is String) link = a['link'] as String;
      }
    }
    onOpen?.call(data, r.actionId, link);
  }
}

/// Button taps that don't open the app ("Remind me later") run here, in a
/// background isolate.
@pragma('vm:entry-point')
void notificationBackgroundResponse(NotificationResponse r) {
  if (r.actionId == 'later') {
    WidgetsFlutterBinding.ensureInitialized();
    Notifier.remindLater(r);
  }
}
