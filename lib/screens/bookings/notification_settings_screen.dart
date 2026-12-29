import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/messaging_api.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';

/// What to be notified about, and quiet hours.
class NotificationSettingsScreen extends StatefulWidget {
  const NotificationSettingsScreen({super.key});

  @override
  State<NotificationSettingsScreen> createState() => _NotificationSettingsScreenState();
}

class _NotificationSettingsScreenState extends State<NotificationSettingsScreen> {
  NotificationPreferences? _p;
  String? _error;
  bool _saving = false;

  MessagingApi get _api => MessagingApi(Session.of(context).api);

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  Future<void> _load() async {
    try {
      final p = await _api.notificationPreferences();
      if (mounted) {
        setState(() {
          _p = p;
          _error = null;
        });
      }
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    }
  }

  Future<void> _save(void Function(NotificationPreferences p) change) async {
    final p = _p;
    if (p == null) return;
    setState(() {
      change(p);
      _saving = true;
    });
    try {
      final saved = await _api.saveNotificationPreferences(p);
      if (mounted) setState(() => _p = saved);
    } on ApiException catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(e.message)));
        _load();
      }
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  TimeOfDay _time(String hhmm) => TimeOfDay(hour: int.parse(hhmm.substring(0, 2)), minute: int.parse(hhmm.substring(3)));

  String _hhmm(TimeOfDay t) => '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}';

  Future<void> _pick({required bool start}) async {
    final p = _p;
    if (p == null) return;
    final picked = await showTimePicker(context: context, initialTime: _time(start ? p.quietStart : p.quietEnd));
    if (picked == null) return;
    _save((p) {
      if (start) {
        p.quietStart = _hhmm(picked);
      } else {
        p.quietEnd = _hhmm(picked);
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final p = _p;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(
        backgroundColor: AppTheme.creamBg,
        foregroundColor: AppTheme.darkNavy,
        title: const Text('Notification settings'),
        actions: [
          if (_saving) const Padding(padding: EdgeInsets.all(16), child: SizedBox(width: 18, height: 18, child: CircularProgressIndicator(strokeWidth: 2))),
        ],
      ),
      body: p == null
          ? (_error != null ? LoadError(message: _error!, onRetry: _load) : const Center(child: CircularProgressIndicator()))
          : ListView(
              children: [
                const _Header('Always on'),
                const ListTile(
                  leading: Icon(Icons.lock_outline, color: AppTheme.slateText),
                  title: Text('Bookings, payments and SOS'),
                  subtitle: Text('Requests, confirmations, failed payments, refunds and safety alerts are always sent.'),
                ),
                const _Header('You choose'),
                SwitchListTile(
                  secondary: const Icon(Icons.chat_bubble_outline_rounded),
                  title: const Text('Messages'),
                  subtitle: const Text('When your buddy or traveller writes'),
                  value: p.chat,
                  onChanged: (v) => _save((p) => p.chat = v),
                ),
                SwitchListTile(
                  secondary: const Icon(Icons.alarm_outlined),
                  title: const Text('Trip reminders'),
                  subtitle: const Text('The day before and an hour before'),
                  value: p.reminders,
                  onChanged: (v) => _save((p) => p.reminders = v),
                ),
                SwitchListTile(
                  secondary: const Icon(Icons.restaurant_outlined),
                  title: const Text('Meal-time ideas'),
                  subtitle: const Text('Breakfast, lunch, snacks and dinner picks near you'),
                  value: p.mealIdeas,
                  onChanged: (v) => _save((p) => p.mealIdeas = v),
                ),
                SwitchListTile(
                  secondary: const Icon(Icons.local_offer_outlined),
                  title: const Text('Offers and news'),
                  subtitle: const Text('Discounts and announcements'),
                  value: p.offers,
                  onChanged: (v) => _save((p) => p.offers = v),
                ),
                const _Header('Quiet hours'),
                Padding(
                  padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
                  child: Text('No ideas, offers or news during these hours. Trips, payments and SOS still come through.',
                      style: AppTheme.sans(fontSize: 12.5, color: AppTheme.slateText)),
                ),
                ListTile(
                  leading: const Icon(Icons.bedtime_outlined),
                  title: const Text('From'),
                  trailing: Text(_time(p.quietStart).format(context), style: AppTheme.sans(fontWeight: FontWeight.w700)),
                  onTap: () => _pick(start: true),
                ),
                ListTile(
                  leading: const Icon(Icons.wb_sunny_outlined),
                  title: const Text('Until'),
                  trailing: Text(_time(p.quietEnd).format(context), style: AppTheme.sans(fontWeight: FontWeight.w700)),
                  onTap: () => _pick(start: false),
                ),
                const SizedBox(height: 24),
              ],
            ),
    );
  }
}

class _Header extends StatelessWidget {
  const _Header(this.text);
  final String text;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.fromLTRB(16, 20, 16, 6),
        child: Text(text.toUpperCase(),
            style: AppTheme.sans(fontSize: 11.5, fontWeight: FontWeight.w700, color: AppTheme.slateText, letterSpacing: 0.8)),
      );
}
