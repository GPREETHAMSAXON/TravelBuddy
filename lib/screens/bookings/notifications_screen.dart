import 'dart:async';

import 'package:flutter/material.dart';

import '../../api/api_client.dart';
import '../../api/api_error.dart';
import '../../api/messaging_api.dart';
import '../../services/deep_links.dart';
import '../../services/live.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import 'chat_screen.dart';
import 'notification_settings_screen.dart';

/// The bell: booking updates, payments, messages, safety alerts, offers and
/// reminders, newest first.
class NotificationsScreen extends StatefulWidget {
  const NotificationsScreen({super.key});

  static Future<int> unreadCount(ApiClient api) async {
    final (_, unread, _) = await MessagingApi(api).notifications();
    return unread;
  }

  @override
  State<NotificationsScreen> createState() => _NotificationsScreenState();
}

class _NotificationsScreenState extends State<NotificationsScreen> {
  final List<AppNotification> _items = [];
  bool _loading = true;
  bool _hasMore = false;
  String? _error;
  StreamSubscription<LiveEvent>? _live;

  MessagingApi get _api => MessagingApi(Session.of(context).api);

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
    _live = LiveUpdates.instance.on('notification').listen((_) => _load());
  }

  @override
  void dispose() {
    _live?.cancel();
    super.dispose();
  }

  Future<void> _load({bool more = false}) async {
    try {
      final (items, _, hasMore) = await _api.notifications(before: more && _items.isNotEmpty ? _items.last.id : null);
      if (!mounted) return;
      setState(() {
        if (!more) _items.clear();
        _items.addAll(items);
        _hasMore = hasMore;
        _error = null;
      });
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _readAll() async {
    try {
      await _api.markNotificationsRead(all: true);
      _load();
    } on ApiException catch (e) {
      if (mounted) ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(e.message)));
    }
  }

  Future<void> _open(AppNotification n, {NotificationButton? button}) async {
    if (!n.read || button != null) {
      _api.notificationOpened(n.id, action: button?.id).catchError((_) {});
    }
    final link = button?.link ?? n.link;
    await DeepLinks.open(link, data: {
      ...n.data,
      'tb_title': n.title,
      'tb_body': n.body,
      if (n.image != null) 'tb_image': n.image,
    });
    _load();
  }

  IconData _icon(String kind) {
    if (kind.startsWith('meal')) return Icons.restaurant_outlined;
    if (kind.startsWith('campaign')) return Icons.local_offer_outlined;
    if (kind.startsWith('reminder')) return Icons.alarm_outlined;
    if (kind.startsWith('chat')) return Icons.chat_bubble_outline_rounded;
    if (kind.startsWith('sos')) return Icons.sos_rounded;
    if (kind.contains('payment') || kind.contains('payout')) return Icons.payments_outlined;
    if (kind.contains('review')) return Icons.star_outline_rounded;
    if (kind.contains('kyc') || kind.contains('verif')) return Icons.verified_user_outlined;
    return Icons.event_note_outlined;
  }

  String _ago(DateTime t) {
    final d = DateTime.now().difference(t);
    if (d.inMinutes < 1) return 'now';
    if (d.inHours < 1) return '${d.inMinutes} min';
    if (d.inDays < 1) return '${d.inHours} h';
    if (d.inDays < 7) return '${d.inDays} d';
    return '${t.day}/${t.month}';
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(
        backgroundColor: AppTheme.creamBg,
        foregroundColor: AppTheme.darkNavy,
        title: const Text('Notifications'),
        actions: [
          IconButton(
            tooltip: 'Notification settings',
            onPressed: () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => const NotificationSettingsScreen())),
            icon: const Icon(Icons.tune_rounded),
          ),
          IconButton(
            tooltip: 'Messages',
            onPressed: () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => const ConversationsScreen())),
            icon: const Icon(Icons.forum_outlined),
          ),
          if (_items.any((n) => !n.read)) TextButton(onPressed: _readAll, child: const Text('Mark all read')),
        ],
      ),
      body: _loading
          ? const Center(child: CircularProgressIndicator())
          : _error != null && _items.isEmpty
              ? LoadError(message: _error!, onRetry: _load)
              : _items.isEmpty
                  ? const EmptyState(icon: Icons.notifications_none_rounded, title: 'All caught up')
                  : RefreshIndicator(
                      onRefresh: _load,
                      child: ListView.builder(
                        itemCount: _items.length + (_hasMore ? 1 : 0),
                        itemBuilder: (context, i) {
                          if (i >= _items.length) {
                            return TextButton(onPressed: () => _load(more: true), child: const Text('Show older'));
                          }
                          final n = _items[i];
                          final buttons = n.actions.where((a) => a.id != 'later').toList();
                          return Material(
                            color: n.read ? Colors.transparent : const Color(0xFFFFF4EC),
                            child: InkWell(
                              onTap: () => _open(n),
                              child: Padding(
                                padding: const EdgeInsets.fromLTRB(16, 12, 16, 12),
                                child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                                  CircleAvatar(
                                    backgroundColor: AppTheme.iconBoxBg,
                                    child: Icon(_icon(n.kind), color: AppTheme.primaryOrange),
                                  ),
                                  const SizedBox(width: 14),
                                  Expanded(
                                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                                      Row(children: [
                                        Expanded(
                                          child: Text(n.title,
                                              style: AppTheme.sans(fontWeight: n.read ? FontWeight.w600 : FontWeight.w800)),
                                        ),
                                        Text(_ago(n.createdAt), style: AppTheme.sans(fontSize: 11, color: AppTheme.slateText)),
                                      ]),
                                      const SizedBox(height: 2),
                                      Text(n.body, style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText)),
                                      if (n.image != null) ...[
                                        const SizedBox(height: 8),
                                        ClipRRect(
                                          borderRadius: BorderRadius.circular(12),
                                          child: AspectRatio(
                                            aspectRatio: 2,
                                            child: Image.network(n.image!, fit: BoxFit.cover,
                                                errorBuilder: (_, _, _) => const SizedBox.shrink()),
                                          ),
                                        ),
                                      ],
                                      if (buttons.isNotEmpty)
                                        Wrap(spacing: 8, children: [
                                          for (final b in buttons)
                                            ActionChip(
                                              label: Text(b.title),
                                              labelStyle: AppTheme.sans(fontSize: 12, fontWeight: FontWeight.w700, color: AppTheme.primaryOrange),
                                              backgroundColor: Colors.white,
                                              side: const BorderSide(color: AppTheme.softBorder),
                                              onPressed: () => _open(n, button: b),
                                            ),
                                        ]),
                                    ]),
                                  ),
                                ]),
                              ),
                            ),
                          );
                        },
                      ),
                    ),
    );
  }
}
