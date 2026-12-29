import 'dart:convert';

import 'package:dio/dio.dart';

import 'api_client.dart';
import 'api_error.dart';

Map<String, dynamic> _m(Object? o) => (o as Map).cast<String, dynamic>();

class QuickAction {
  QuickAction(this.id, this.label, this.prompt, this.icon);
  final String id;
  final String label;
  final String prompt;
  final String icon;
}

class AssistantMessage {
  AssistantMessage({
    required this.id,
    required this.role,
    required this.content,
    required this.cards,
    required this.status,
    this.feedback,
    this.quickAction,
  });
  String id;
  final String role; // user | assistant
  String content;
  final List<Map<String, dynamic>> cards;
  String status; // streaming | complete | failed | blocked | stopped
  String? feedback; // up | down
  final String? quickAction;
  String? lookingUp; // "Estimating fares…" while streaming

  static AssistantMessage fromJson(Map<String, dynamic> j) => AssistantMessage(
        id: j['id'] as String,
        role: j['role'] as String? ?? 'assistant',
        content: j['content'] as String? ?? '',
        cards: [for (final c in (j['cards'] as List?) ?? const []) if (c is Map) c.cast<String, dynamic>()],
        status: j['status'] as String? ?? 'complete',
        feedback: j['feedback'] as String?,
        quickAction: j['quickAction'] as String?,
      );
}

class AssistantSession {
  AssistantSession(this.id, this.title, this.city, this.area, this.lastMessageAt, this.messages);
  final String id;
  final String title;
  final String city;
  final String area;
  final DateTime lastMessageAt;
  final List<AssistantMessage> messages;

  static AssistantSession fromJson(Map<String, dynamic> j) => AssistantSession(
        j['id'] as String,
        j['title'] as String? ?? '',
        j['city'] as String? ?? '',
        j['area'] as String? ?? '',
        DateTime.tryParse(j['lastMessageAt'] as String? ?? '')?.toLocal() ?? DateTime.now(),
        [for (final m in (j['messages'] as List?) ?? const []) if (m is Map) AssistantMessage.fromJson(m.cast<String, dynamic>())],
      );
}

/// One server-sent event from a streaming reply.
class StreamEvent {
  StreamEvent(this.event, this.data);
  final String event; // start | status | delta | card | error | done
  final Map<String, dynamic> data;
}

/// The AI travel assistant. Replies stream as server-sent events.
class AssistantApi {
  AssistantApi(this._api);
  final ApiClient _api;

  Future<List<QuickAction>> quickActions(String city) async => [
        for (final q in (_m(await _api.get('/v1/assistant/quick-actions', query: {'city': city}))['items'] as List?) ?? const [])
          if (q is Map) QuickAction(q['id'] as String, q['label'] as String? ?? '', q['prompt'] as String? ?? '', q['icon'] as String? ?? ''),
      ];

  Future<AssistantSession> start({String? city, String? area}) async => AssistantSession.fromJson(
        _m(await _api.post('/v1/assistant/sessions', body: {'city': ?city, 'area': ?((area == null || area.isEmpty) ? null : area)})),
      );

  Future<List<AssistantSession>> sessions() async => [
        for (final s in (_m(await _api.get('/v1/assistant/sessions'))['items'] as List?) ?? const [])
          if (s is Map) AssistantSession.fromJson(s.cast<String, dynamic>()),
      ];

  Future<AssistantSession> session(String id) async => AssistantSession.fromJson(_m(await _api.get('/v1/assistant/sessions/$id')));

  Future<void> delete(String id) => _api.delete('/v1/assistant/sessions/$id');

  Future<void> feedback(String messageId, String rating, {String? reason, String? comment}) =>
      _api.put('/v1/assistant/messages/$messageId/feedback', body: {
        'rating': rating,
        'reason': ?reason,
        'comment': ?((comment == null || comment.isEmpty) ? null : comment),
      });

  /// Asks and streams the answer. Cancel [cancel] to stop it.
  Stream<StreamEvent> ask(String sessionId, {String? text, String? quickAction, CancelToken? cancel}) async* {
    final dio = Dio(BaseOptions(
      baseUrl: _api.baseUrl,
      connectTimeout: const Duration(seconds: 10),
      receiveTimeout: const Duration(seconds: 120),
      validateStatus: (_) => true,
      responseType: ResponseType.stream,
    ));
    Future<Response<ResponseBody>> send() {
      if (!_api.hasAccessToken) return Future.error(ApiException(status: 401, code: 'unauthorized', message: 'Please sign in again.'));
      return dio.post<ResponseBody>(
        '/v1/assistant/sessions/$sessionId/messages',
        data: {'text': ?text, 'quickAction': ?quickAction},
        cancelToken: cancel,
        options: Options(headers: {
          'Authorization': 'Bearer ${_api.accessToken}',
          'Accept': 'text/event-stream',
          'Accept-Language': _api.locale,
        }),
      );
    }

    Response<ResponseBody> r;
    try {
      r = await send();
      if (r.statusCode == 401 && await _api.refresh()) r = await send();
    } on DioException catch (e) {
      throw ApiException.network(e);
    }
    final status = r.statusCode ?? 0;
    final body = r.data;
    if (status >= 400 || body == null) {
      final bytes = <int>[];
      if (body != null) {
        await for (final chunk in body.stream) {
          bytes.addAll(chunk);
        }
      }
      Object? decoded;
      try {
        decoded = jsonDecode(utf8.decode(bytes));
      } catch (_) {}
      throw ApiException.fromResponse(Response(requestOptions: r.requestOptions, statusCode: status, data: decoded, headers: r.headers));
    }

    yield* parseSse(body.stream);
  }

  /// Splits a text/event-stream body into events.
  static Stream<StreamEvent> parseSse(Stream<List<int>> bytes) async* {
    var event = 'message';
    final data = StringBuffer();
    final lines = bytes.transform(utf8.decoder).transform(const LineSplitter());
    await for (final line in lines) {
      if (line.isEmpty) {
        if (data.isNotEmpty) yield _event(event, data.toString());
        event = 'message';
        data.clear();
      } else if (line.startsWith('event:')) {
        event = line.substring(6).trim();
      } else if (line.startsWith('data:')) {
        if (data.isNotEmpty) data.write('\n');
        data.write(line.substring(5).trimLeft());
      }
    }
    if (data.isNotEmpty) yield _event(event, data.toString());
  }

  static StreamEvent _event(String event, String data) {
    try {
      return StreamEvent(event, _m(jsonDecode(data)));
    } catch (_) {
      return StreamEvent(event, {'text': data});
    }
  }
}
