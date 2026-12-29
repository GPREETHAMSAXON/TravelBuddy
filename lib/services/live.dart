import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:web_socket_channel/web_socket_channel.dart';

import '../api/api_client.dart';

/// One event from the server: booking.updated, chat.message or notification.
class LiveEvent {
  LiveEvent(this.type, this.data);
  final String type;
  final Map<String, dynamic> data;
}

/// The WebSocket for live updates (GET /v1/ws). Events are hints: on
/// [reconnected], screens refetch what they show.
class LiveUpdates {
  LiveUpdates._();
  static final LiveUpdates instance = LiveUpdates._();

  final _events = StreamController<LiveEvent>.broadcast();
  final _reconnected = StreamController<void>.broadcast();

  Stream<LiveEvent> get events => _events.stream;
  Stream<void> get reconnected => _reconnected.stream;

  Stream<LiveEvent> on(String type) => events.where((e) => e.type == type);

  ApiClient? _api;
  WebSocketChannel? _channel;
  StreamSubscription<dynamic>? _sub;
  Timer? _ping;
  Timer? _reauth;
  Timer? _retry;
  int _attempt = 0;
  bool _wanted = false;
  bool _everConnected = false;

  bool get connected => _channel != null;

  void connect(ApiClient api) {
    _api = api;
    if (_wanted) return;
    _wanted = true;
    _open();
  }

  void disconnect() {
    _wanted = false;
    _everConnected = false;
    _close();
    _retry?.cancel();
  }

  Uri _url() {
    final base = Uri.parse(_api!.baseUrl);
    return base.replace(scheme: base.scheme == 'https' ? 'wss' : 'ws', path: '/v1/ws');
  }

  Future<void> _open() async {
    if (!_wanted || _api == null) return;
    try {
      if (!_api!.hasAccessToken) await _api!.refresh();
      final ch = WebSocketChannel.connect(_url());
      await ch.ready;
      _channel = ch;
      _send({'type': 'auth', 'token': _api!.accessToken});
      _sub = ch.stream.listen(_onData, onDone: _onClosed, onError: (_) => _onClosed());
      _ping = Timer.periodic(const Duration(seconds: 25), (_) => _send({'type': 'ping'}));
      // Access tokens last about 15 minutes; send a fresh one before then.
      _reauth = Timer.periodic(const Duration(minutes: 10), (_) async {
        if (await _api!.refresh()) _send({'type': 'auth', 'token': _api!.accessToken});
      });
    } catch (e) {
      if (kDebugMode) debugPrint('Live updates: could not connect ($e)');
      _onClosed();
    }
  }

  void _send(Map<String, dynamic> m) {
    try {
      _channel?.sink.add(jsonEncode(m));
    } catch (_) {}
  }

  void _onData(dynamic raw) {
    if (raw is! String) return;
    final Object? decoded;
    try {
      decoded = jsonDecode(raw);
    } catch (_) {
      return;
    }
    if (decoded is! Map) return;
    final m = decoded.cast<String, dynamic>();
    final type = m['type'] as String? ?? '';
    if (type == 'ready') {
      _attempt = 0;
      if (_everConnected) _reconnected.add(null);
      _everConnected = true;
      return;
    }
    if (type == 'pong') return;
    if (type == 'error' && (m['code'] == 'unauthorized' || m['code'] == 'token-expired')) {
      _api?.refresh().then((ok) {
        if (ok) _send({'type': 'auth', 'token': _api!.accessToken});
      });
      return;
    }
    final data = m['data'] is Map ? Map<String, dynamic>.from(m['data'] as Map) : <String, dynamic>{};
    _events.add(LiveEvent(type, data));
  }

  void _close() {
    _ping?.cancel();
    _reauth?.cancel();
    _sub?.cancel();
    _sub = null;
    try {
      _channel?.sink.close();
    } catch (_) {}
    _channel = null;
  }

  void _onClosed() {
    _close();
    if (!_wanted) return;
    _retry?.cancel();
    // 1 s, 2 s, 4 s … up to 30 s.
    final delay = Duration(seconds: (1 << _attempt.clamp(0, 5)).clamp(1, 30));
    _attempt++;
    _retry = Timer(delay, _open);
  }
}
