import 'api_client.dart';
import 'ids.dart';

Map<String, dynamic> _m(Object? o) => (o as Map).cast<String, dynamic>();

class ChatMessage {
  ChatMessage({required this.id, required this.senderId, required this.body, required this.masked, required this.clientId, required this.createdAt, this.pending = false, this.failed = false});
  final String id;
  final String? senderId; // null: a system message
  final String body;
  final bool masked; // the server hid a phone number or email
  final String? clientId;
  final DateTime createdAt;
  final bool pending;
  final bool failed;

  static ChatMessage fromJson(Map<String, dynamic> j) => ChatMessage(
        id: j['id'] as String,
        senderId: j['senderId'] as String?,
        body: j['body'] as String? ?? '',
        masked: j['masked'] as bool? ?? false,
        clientId: j['clientId'] as String?,
        createdAt: DateTime.tryParse(j['createdAt'] as String? ?? '')?.toLocal() ?? DateTime.now(),
      );
}

class Conversation {
  Conversation(this.j);
  final Map<String, dynamic> j;
  String get id => j['id'] as String;
  String get bookingId => j['bookingId'] as String? ?? '';
  String get bookingReference => j['bookingReference'] as String? ?? '';
  String get bookingStatus => j['bookingStatus'] as String? ?? '';
  Map<String, dynamic> get _with => (j['with'] as Map?)?.cast<String, dynamic>() ?? const {};
  String get withName => _with['displayName'] as String? ?? '';
  String? get withAvatar => _with['avatarUrl'] as String?;
  String get withRole => _with['role'] as String? ?? '';
  ChatMessage? get lastMessage => j['lastMessage'] is Map ? ChatMessage.fromJson(_m(j['lastMessage'])) : null;
  int get unread => (j['unread'] as num?)?.toInt() ?? 0;
  bool get canSend => j['canSend'] as bool? ?? false;
  bool get contactHidden => j['contactHidden'] as bool? ?? true;
}

class AppNotification {
  AppNotification(this.j);
  final Map<String, dynamic> j;
  String get id => j['id'] as String;
  String get kind => j['kind'] as String? ?? '';
  String get title => j['title'] as String? ?? '';
  String get body => j['body'] as String? ?? '';
  Map<String, dynamic> get data => (j['data'] as Map?)?.cast<String, dynamic>() ?? const {};
  DateTime get createdAt => DateTime.tryParse(j['createdAt'] as String? ?? '')?.toLocal() ?? DateTime.now();
  bool get read => j['read'] as bool? ?? false;
  String? get bookingId => data['bookingId'] as String?;
  String? get conversationId => data['conversationId'] as String?;
}

/// Chat between the two sides of a booking, and the notification bell.
class MessagingApi {
  MessagingApi(this._api);
  final ApiClient _api;

  Future<List<Conversation>> conversations() async => [
        for (final c in (_m(await _api.get('/v1/conversations'))['items'] as List?) ?? const [])
          if (c is Map) Conversation(c.cast<String, dynamic>()),
      ];

  /// Newest first. [before] pages back from a message ID.
  Future<(List<ChatMessage>, bool)> messages(String conversationId, {String? before}) async {
    final j = _m(await _api.get('/v1/conversations/$conversationId/messages', query: {'before': ?before, 'limit': 40}));
    return (
      [for (final m in (j['items'] as List?) ?? const []) if (m is Map) ChatMessage.fromJson(m.cast<String, dynamic>())],
      j['hasMore'] as bool? ?? false,
    );
  }

  Future<ChatMessage> send(String conversationId, String body, {String? clientId}) async => ChatMessage.fromJson(
        _m(await _api.post('/v1/conversations/$conversationId/messages', body: {'body': body, 'clientId': clientId ?? newUuid()})),
      );

  Future<void> markRead(String conversationId, String lastReadId) =>
      _api.post('/v1/conversations/$conversationId/read', body: {'lastReadId': lastReadId});

  Future<(List<AppNotification>, int, bool)> notifications({String? before}) async {
    final j = _m(await _api.get('/v1/notifications', query: {'before': ?before, 'limit': 30}));
    return (
      [for (final n in (j['items'] as List?) ?? const []) if (n is Map) AppNotification(n.cast<String, dynamic>())],
      (j['unread'] as num?)?.toInt() ?? 0,
      j['hasMore'] as bool? ?? false,
    );
  }

  Future<void> markNotificationsRead({List<String>? ids, bool all = false}) =>
      _api.post('/v1/notifications/read', body: all ? {'all': true} : {'ids': ids ?? const []});

  Future<String> registerDevice({required String platform, required String fcmToken, String? appVersion}) async {
    final j = _m(await _api.post('/v1/me/devices', body: {'platform': platform, 'fcmToken': fcmToken, 'appVersion': ?appVersion}));
    return j['id'] as String;
  }

  Future<void> unregisterDevice(String deviceId) => _api.delete('/v1/me/devices/$deviceId');
}
