import 'dart:async';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/ids.dart';
import '../../api/messaging_api.dart';
import '../../services/live.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import 'booking_screen.dart';

/// Chat for one booking, live over the WebSocket. The server masks phone
/// numbers and emails until the trip is confirmed.
class ChatScreen extends StatefulWidget {
  const ChatScreen({super.key, required this.conversationId, this.title});
  final String conversationId;
  final String? title;

  @override
  State<ChatScreen> createState() => _ChatScreenState();
}

class _ChatScreenState extends State<ChatScreen> {
  final List<ChatMessage> _messages = []; // newest first
  final _text = TextEditingController();
  bool _loading = true;
  bool _hasMore = false;
  bool _loadingMore = false;
  String? _error;
  Conversation? _conv;
  StreamSubscription<LiveEvent>? _live;
  StreamSubscription<void>? _reconnect;

  MessagingApi get _api => MessagingApi(Session.of(context).api);
  String? get _me => Session.of(context).user?.id;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
    _live = LiveUpdates.instance.on('chat.message').listen((e) {
      if (e.data['conversationId'] != widget.conversationId || e.data['message'] is! Map) return;
      final m = ChatMessage.fromJson((e.data['message'] as Map).cast<String, dynamic>());
      _merge(m);
      _markRead();
    });
    _reconnect = LiveUpdates.instance.reconnected.listen((_) => _load());
  }

  @override
  void dispose() {
    _live?.cancel();
    _reconnect?.cancel();
    _text.dispose();
    super.dispose();
  }

  void _merge(ChatMessage m) {
    if (!mounted) return;
    setState(() {
      final i = _messages.indexWhere((x) => x.id == m.id || (m.clientId != null && x.clientId == m.clientId));
      if (i >= 0) {
        _messages[i] = m;
      } else {
        _messages.insert(0, m);
      }
    });
  }

  Future<void> _load() async {
    try {
      final (items, more) = await _api.messages(widget.conversationId);
      final convs = await _api.conversations();
      if (!mounted) return;
      setState(() {
        final pending = _messages.where((m) => m.pending || m.failed).toList();
        _messages
          ..clear()
          ..addAll(pending)
          ..addAll(items);
        _hasMore = more;
        _error = null;
        for (final c in convs) {
          if (c.id == widget.conversationId) _conv = c;
        }
      });
      _markRead();
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _older() async {
    if (!_hasMore || _loadingMore || _messages.isEmpty) return;
    setState(() => _loadingMore = true);
    try {
      final (items, more) = await _api.messages(widget.conversationId, before: _messages.last.id);
      setState(() {
        _messages.addAll(items);
        _hasMore = more;
      });
    } on ApiException {
      // Try again on the next scroll.
    } finally {
      if (mounted) setState(() => _loadingMore = false);
    }
  }

  void _markRead() {
    final newest = _messages.where((m) => !m.pending && !m.failed).firstOrNull;
    if (newest != null) _api.markRead(widget.conversationId, newest.id).catchError((_) {});
  }

  Future<void> _send([ChatMessage? retry]) async {
    final body = retry?.body ?? _text.text.trim();
    if (body.isEmpty) return;
    final clientId = retry?.clientId ?? newUuid();
    final local = ChatMessage(id: 'local-$clientId', senderId: _me, body: body, masked: false, clientId: clientId, createdAt: DateTime.now(), pending: true);
    if (retry == null) _text.clear();
    _merge(local);
    try {
      final sent = await _api.send(widget.conversationId, body, clientId: clientId);
      _merge(sent);
    } on ApiException catch (e) {
      _merge(ChatMessage(id: local.id, senderId: _me, body: body, masked: false, clientId: clientId, createdAt: local.createdAt, failed: true));
      if (mounted) ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(e.message)));
    }
  }

  @override
  Widget build(BuildContext context) {
    final conv = _conv;
    final canSend = conv?.canSend ?? true;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(
        backgroundColor: AppTheme.creamBg,
        foregroundColor: AppTheme.darkNavy,
        title: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(widget.title ?? conv?.withName ?? 'Chat'),
          if (conv != null) Text('Trip ${conv.bookingReference}', style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
        ]),
        actions: [
          if (conv != null)
            IconButton(
              tooltip: 'Trip details',
              onPressed: () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => BookingScreen(bookingId: conv.bookingId))),
              icon: const Icon(Icons.receipt_long_outlined),
            ),
        ],
      ),
      body: Column(
        children: [
          if (conv != null && conv.contactHidden)
            Container(
              width: double.infinity,
              color: const Color(0xFFFFF7ED),
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
              child: Text(
                'Phone numbers and emails are hidden until the trip is confirmed. Keep payments inside TravelBuddy.',
                style: AppTheme.sans(fontSize: 11.5, color: const Color(0xFF9A3412)),
              ),
            ),
          Expanded(
            child: _loading
                ? const Center(child: CircularProgressIndicator())
                : _error != null && _messages.isEmpty
                    ? LoadError(message: _error!, onRetry: _load)
                    : _messages.isEmpty
                        ? const EmptyState(icon: Icons.chat_bubble_outline_rounded, title: 'Say hello', message: 'Agree on where to meet and what to see.')
                        : NotificationListener<ScrollNotification>(
                            onNotification: (n) {
                              if (n.metrics.pixels > n.metrics.maxScrollExtent - 200) _older();
                              return false;
                            },
                            child: ListView.builder(
                              reverse: true,
                              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
                              itemCount: _messages.length,
                              itemBuilder: (context, i) => _bubble(_messages[i]),
                            ),
                          ),
          ),
          SafeArea(
            top: false,
            child: Padding(
              padding: const EdgeInsets.fromLTRB(12, 6, 8, 8),
              child: canSend
                  ? Row(children: [
                      Expanded(
                        child: TextField(
                          controller: _text,
                          minLines: 1,
                          maxLines: 4,
                          maxLength: 2000,
                          textInputAction: TextInputAction.send,
                          onSubmitted: (_) => _send(),
                          decoration: InputDecoration(
                            hintText: 'Message',
                            counterText: '',
                            filled: true,
                            fillColor: Colors.white,
                            border: OutlineInputBorder(borderRadius: BorderRadius.circular(24), borderSide: BorderSide.none),
                            contentPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
                          ),
                        ),
                      ),
                      const SizedBox(width: 6),
                      IconButton.filled(
                        style: IconButton.styleFrom(backgroundColor: AppTheme.primaryOrange),
                        onPressed: () => _send(),
                        icon: const Icon(Icons.send_rounded, color: Colors.white),
                      ),
                    ])
                  : Text('This chat is closed.', textAlign: TextAlign.center, style: AppTheme.sans(color: AppTheme.slateText)),
            ),
          ),
        ],
      ),
    );
  }

  Widget _bubble(ChatMessage m) {
    if (m.senderId == null) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: 6),
        child: Center(child: Text(m.body, textAlign: TextAlign.center, style: AppTheme.sans(fontSize: 11.5, color: AppTheme.slateText))),
      );
    }
    final mine = m.senderId == _me;
    final t = '${m.createdAt.hour.toString().padLeft(2, '0')}:${m.createdAt.minute.toString().padLeft(2, '0')}';
    return Align(
      alignment: mine ? Alignment.centerRight : Alignment.centerLeft,
      child: GestureDetector(
        onTap: m.failed ? () => _send(m) : null,
        child: Container(
          constraints: BoxConstraints(maxWidth: MediaQuery.of(context).size.width * 0.75),
          margin: const EdgeInsets.symmetric(vertical: 3),
          padding: const EdgeInsets.fromLTRB(12, 8, 12, 6),
          decoration: BoxDecoration(
            color: mine ? AppTheme.primaryOrange : Colors.white,
            borderRadius: BorderRadius.only(
              topLeft: const Radius.circular(16),
              topRight: const Radius.circular(16),
              bottomLeft: Radius.circular(mine ? 16 : 4),
              bottomRight: Radius.circular(mine ? 4 : 16),
            ),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: [
              Text(m.body, style: AppTheme.sans(fontSize: 14, color: mine ? Colors.white : AppTheme.darkNavy)),
              const SizedBox(height: 2),
              Text(
                m.failed ? 'Not sent · tap to retry' : (m.pending ? 'Sending…' : '$t${m.masked ? ' · contact hidden' : ''}'),
                style: AppTheme.sans(fontSize: 10, color: mine ? Colors.white70 : AppTheme.slateText),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// All chats, most recent first.
class ConversationsScreen extends StatefulWidget {
  const ConversationsScreen({super.key});
  @override
  State<ConversationsScreen> createState() => _ConversationsScreenState();
}

class _ConversationsScreenState extends State<ConversationsScreen> {
  Key _key = UniqueKey();
  StreamSubscription<LiveEvent>? _live;

  @override
  void initState() {
    super.initState();
    _live = LiveUpdates.instance.on('chat.message').listen((_) {
      if (mounted) setState(() => _key = UniqueKey());
    });
  }

  @override
  void dispose() {
    _live?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final api = MessagingApi(Session.of(context).api);
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(backgroundColor: AppTheme.creamBg, foregroundColor: AppTheme.darkNavy, title: const Text('Messages')),
      body: Loader<List<Conversation>>(
        key: _key,
        load: api.conversations,
        builder: (context, items, reload) => items.isEmpty
            ? const EmptyState(icon: Icons.forum_outlined, title: 'No chats yet', message: 'A chat opens with each trip request.')
            : RefreshIndicator(
                onRefresh: reload,
                child: ListView.separated(
                  itemCount: items.length,
                  separatorBuilder: (_, _) => const Divider(height: 1, indent: 72),
                  itemBuilder: (context, i) {
                    final c = items[i];
                    return ListTile(
                      leading: PersonAvatar(name: c.withName, url: c.withAvatar),
                      title: Text(c.withName, style: AppTheme.sans(fontWeight: c.unread > 0 ? FontWeight.w800 : FontWeight.w600)),
                      subtitle: Text(c.lastMessage?.body ?? 'Trip ${c.bookingReference}', maxLines: 1, overflow: TextOverflow.ellipsis),
                      trailing: c.unread > 0
                          ? CircleAvatar(radius: 11, backgroundColor: AppTheme.primaryOrange, child: Text('${c.unread}', style: const TextStyle(fontSize: 11, color: Colors.white)))
                          : null,
                      onTap: () async {
                        await Navigator.of(context).push(MaterialPageRoute(builder: (_) => ChatScreen(conversationId: c.id, title: c.withName)));
                        if (mounted) setState(() => _key = UniqueKey());
                      },
                    );
                  },
                ),
              ),
      ),
    );
  }
}
