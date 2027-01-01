import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:geolocator/geolocator.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../web/app_only_note.dart';
import '../../api/api_error.dart';
import '../../api/profile_api.dart';
import '../../l10n/app_locale.dart';
import '../../services/sos.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../emergency_contacts_screen.dart';

/// Safety: press and hold for SOS, call 112, manage emergency contacts.
/// While SOS is on, this screen shows who was alerted and the live link.
class SosScreen extends StatefulWidget {
  const SosScreen({super.key});

  /// At start-up: if an SOS is still open (the app was closed or crashed),
  /// resume sending the location and show this screen.
  static Future<void> resumeIfOpen(BuildContext context) async {
    final api = Session.of(context).api;
    final nav = Navigator.of(context);
    final inc = await SosController.instance.resume(api);
    if (inc != null && inc.open) {
      nav.push(MaterialPageRoute(builder: (_) => const SosScreen()));
    }
  }

  @override
  State<SosScreen> createState() => _SosScreenState();
}

class _SosScreenState extends State<SosScreen> with SingleTickerProviderStateMixin {
  final sos = SosController.instance;
  late final AnimationController _hold = AnimationController(vsync: this, duration: const Duration(milliseconds: 1500));
  int? _contacts;

  @override
  void initState() {
    super.initState();
    sos.addListener(_changed);
    _hold.addStatusListener((s) {
      if (s == AnimationStatus.completed) _press();
    });
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      try {
        final c = await ProfileApi(Session.of(context).api).emergencyContacts();
        if (mounted) setState(() => _contacts = c.length);
      } on ApiException {
        // Unknown; the nudge stays hidden.
      }
      if (!sos.active && mounted) sos.clear();
    });
  }

  @override
  void dispose() {
    sos.removeListener(_changed);
    _hold.dispose();
    super.dispose();
  }

  void _changed() {
    if (mounted) setState(() {});
  }

  Future<bool> _locationOk() async {
    var p = await Geolocator.checkPermission();
    if (p == LocationPermission.always || p == LocationPermission.whileInUse) return true;
    if (!mounted) return false;
    final go = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Share your location during SOS?'),
        content: const Text(
          'Your location is shared with your emergency contacts and our safety team only while SOS is on. '
          'It stops when you tap "I\'m safe".',
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Send without location')),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('Allow location')),
        ],
      ),
    );
    if (go != true) return false;
    p = await Geolocator.requestPermission();
    return p == LocationPermission.always || p == LocationPermission.whileInUse;
  }

  Future<void> _press() async {
    _hold.reset();
    HapticFeedback.heavyImpact();
    await _locationOk();
    if (!mounted) return;
    await sos.open(Session.of(context).api);
  }

  Future<void> _call() async {
    Position? at;
    try {
      at = await Geolocator.getLastKnownPosition();
    } catch (_) {}
    if (!mounted) return;
    await SosController.callEmergency(Session.of(context).api, number: sos.incident?.emergencyNumber ?? '112', at: at);
  }

  Future<void> _resolve() async {
    final outcome = await showDialog<String>(
      context: context,
      builder: (ctx) => SimpleDialog(
        title: const Text('Turn off SOS?'),
        children: [
          SimpleDialogOption(onPressed: () => Navigator.pop(ctx, 'safe'), child: const Text("I'm safe now")),
          SimpleDialogOption(onPressed: () => Navigator.pop(ctx, 'false_alarm'), child: const Text('It was a false alarm')),
          SimpleDialogOption(onPressed: () => Navigator.pop(ctx), child: const Text('Keep SOS on')),
        ],
      ),
    );
    if (outcome == null || !mounted) return;
    final messenger = ScaffoldMessenger.of(context);
    try {
      await sos.resolve(outcome);
      messenger.showSnackBar(const SnackBar(content: Text('SOS is off. Your contacts have been told you are safe.')));
    } on ApiException catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(e.message)));
    }
  }

  @override
  Widget build(BuildContext context) {
    final inc = sos.incident;
    final on = sos.active;
    return PopScope(
      canPop: true,
      child: Scaffold(
        backgroundColor: on ? const Color(0xFFFFF1F0) : AppTheme.creamBg,
        appBar: AppBar(
          backgroundColor: Colors.transparent,
          foregroundColor: AppTheme.darkNavy,
          title: Text(on ? tr('sos_on') : tr('safety')),
        ),
        body: ListView(
          padding: const EdgeInsets.fromLTRB(20, 8, 20, 40),
          children: [
            if (!on) ...[
              Text(
                'Press and hold the button for SOS. Your emergency contacts get an SMS with a live map link, '
                'and our safety team is alerted.',
                textAlign: TextAlign.center,
                style: AppTheme.sans(fontSize: 13.5, height: 1.45, color: AppTheme.slateText),
              ),
              const SizedBox(height: 28),
              Center(
                child: GestureDetector(
                  onTapDown: (_) => _hold.forward(),
                  onTapUp: (_) => _hold.status == AnimationStatus.completed ? null : _hold.reverse(),
                  onTapCancel: () => _hold.reverse(),
                  child: AnimatedBuilder(
                    animation: _hold,
                    builder: (context, _) => Stack(
                      alignment: Alignment.center,
                      children: [
                        SizedBox(
                          width: 200,
                          height: 200,
                          child: CircularProgressIndicator(value: _hold.value, strokeWidth: 8, color: AppTheme.primaryRed, backgroundColor: const Color(0xFFFFD6D1)),
                        ),
                        Container(
                          width: 170,
                          height: 170,
                          decoration: const BoxDecoration(
                            shape: BoxShape.circle,
                            gradient: LinearGradient(colors: [Color(0xFFFF5E36), Color(0xFFE53935)], begin: Alignment.topCenter, end: Alignment.bottomCenter),
                          ),
                          child: Center(
                            child: sos.opening
                                ? const CircularProgressIndicator(color: Colors.white)
                                : Text('SOS', style: AppTheme.sans(fontSize: 44, fontWeight: FontWeight.w900, color: Colors.white)),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
              const SizedBox(height: 10),
              Text(tr('hold_for_sos'), textAlign: TextAlign.center, style: AppTheme.sans(color: AppTheme.slateText)),
              const AppOnlyNote(
                message: 'On the website, SOS shares your location only while this page stays open. '
                    'The app keeps sharing it in the background.',
              ),
              if (sos.error != null)
                Padding(
                  padding: const EdgeInsets.only(top: 12),
                  child: Text(sos.error!, textAlign: TextAlign.center, style: AppTheme.sans(color: AppTheme.primaryRed, fontWeight: FontWeight.w700)),
                ),
            ] else ...[
              Container(
                padding: const EdgeInsets.all(16),
                decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(18), border: Border.all(color: const Color(0xFFFFC9C2))),
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Row(children: [
                    const Icon(Icons.sos_rounded, color: AppTheme.primaryRed, size: 30),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Text(
                        inc!.acknowledged ? 'Our safety team is on it.' : 'Alert sent. Our safety team has been notified.',
                        style: AppTheme.sans(fontSize: 15, fontWeight: FontWeight.w800),
                      ),
                    ),
                  ]),
                  const SizedBox(height: 8),
                  Text(
                    sos.lastSent == null
                        ? 'Waiting for your location…'
                        : 'Location shared ${DateTime.now().difference(sos.lastSent!).inSeconds}s ago${sos.queued > 0 ? ' · ${sos.queued} waiting to send' : ''}',
                    style: AppTheme.sans(fontSize: 12.5, color: AppTheme.slateText),
                  ),
                  if (inc.trackingUrl.isNotEmpty) ...[
                    const SizedBox(height: 8),
                    Row(children: [
                      Expanded(child: Text(inc.trackingUrl, maxLines: 1, overflow: TextOverflow.ellipsis, style: AppTheme.sans(fontSize: 12))),
                      IconButton(
                        tooltip: 'Copy live link',
                        onPressed: () {
                          Clipboard.setData(ClipboardData(text: inc.trackingUrl));
                          ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('Live link copied')));
                        },
                        icon: const Icon(Icons.copy_rounded, size: 18),
                      ),
                    ]),
                  ],
                ]),
              ),
              const SizedBox(height: 14),
              Text('Alerts', style: AppTheme.serif(fontSize: 16, fontWeight: FontWeight.bold)),
              for (final a in inc.alerts.where((a) => a.kind == 'sos'))
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  leading: Icon(a.channel == 'sms' ? Icons.sms_outlined : Icons.notifications_active_outlined),
                  title: Text(a.name.isEmpty ? a.phone : a.name),
                  subtitle: Text(a.channel == 'sms' ? 'SMS' : 'App notification', style: AppTheme.sans(fontSize: 11.5, color: AppTheme.slateText)),
                  trailing: Text(
                    switch (a.status) { 'sent' => 'Sent', 'failed' => a.channel == 'sms' ? 'Not sent' : 'Failed', _ => 'Sending…' },
                    style: AppTheme.sans(fontWeight: FontWeight.w700, color: a.status == 'failed' ? AppTheme.primaryRed : AppTheme.successGreen),
                  ),
                ),
              if (inc.alerts.isEmpty) Text('No emergency contacts to alert. Call ${inc.emergencyNumber} if you need help now.', style: AppTheme.sans()),
              if (inc.trackingUrl.isNotEmpty && inc.alerts.isNotEmpty) _TextContacts(incident: inc),
              const SizedBox(height: 16),
              FilledButton(
                style: FilledButton.styleFrom(backgroundColor: AppTheme.successGreen, minimumSize: const Size.fromHeight(52)),
                onPressed: _resolve,
                child: Text(tr('im_safe')),
              ),
            ],
            const SizedBox(height: 16),
            OutlinedButton.icon(
              style: OutlinedButton.styleFrom(
                minimumSize: const Size.fromHeight(52),
                foregroundColor: AppTheme.primaryRed,
                side: const BorderSide(color: AppTheme.primaryRed),
              ),
              onPressed: _call,
              icon: const Icon(Icons.call_rounded),
              label: Text('${tr('call')} ${inc?.emergencyNumber ?? '112'}'),
            ),
            const SizedBox(height: 16),
            if (_contacts == 0)
              Card(
                color: const Color(0xFFFFF7ED),
                child: ListTile(
                  leading: const Icon(Icons.contact_emergency_outlined, color: AppTheme.primaryOrange),
                  title: const Text('Add an emergency contact'),
                  subtitle: const Text('Without one, SOS can only alert our safety team.'),
                  onTap: () async {
                    await Navigator.of(context).push(MaterialPageRoute(builder: (_) => const EmergencyContactsScreen()));
                    if (!context.mounted) return;
                    final c = await ProfileApi(Session.of(context).api).emergencyContacts();
                    if (mounted) setState(() => _contacts = c.length);
                  },
                ),
              )
            else
              ListTile(
                leading: const Icon(Icons.contact_emergency_outlined),
                title: Text(_contacts == null ? 'Emergency contacts' : 'Emergency contacts ($_contacts)'),
                trailing: const Icon(Icons.chevron_right_rounded),
                onTap: () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => const EmergencyContactsScreen())),
              ),
          ],
        ),
      ),
    );
  }
}

/// Lets the user text their live link to their contacts from their own
/// phone: one SMS to all of them, or WhatsApp to each. Shown during every
/// SOS, and first in line when our SMS could not be sent.
class _TextContacts extends StatelessWidget {
  const _TextContacts({required this.incident});

  final SosIncident incident;

  String get _message => 'SOS: I need help. My live location: ${incident.trackingUrl} (sent from TravelBuddy)';

  List<({String name, String phone})> get _contacts {
    final seen = <String>{};
    return [
      for (final a in incident.alerts.where((a) => a.kind == 'sos'))
        if (a.phone.isNotEmpty && seen.add(a.phone)) (name: a.name.isEmpty ? a.phone : a.name, phone: a.phone),
    ];
  }

  Future<void> _open(BuildContext context, Uri uri) async {
    final ok = await launchUrl(uri, mode: LaunchMode.externalApplication);
    if (!ok && context.mounted) {
      Clipboard.setData(ClipboardData(text: _message));
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Could not open the app. The message is copied: paste it to your contacts.')),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final contacts = _contacts;
    if (contacts.isEmpty) return const SizedBox.shrink();
    final notSent = incident.alerts.any((a) => a.kind == 'sos' && a.channel == 'sms' && a.status == 'failed');
    return Container(
      margin: const EdgeInsets.only(top: 12),
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: notSent ? const Color(0xFFFFF1EE) : Colors.white,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: notSent ? const Color(0xFFFFB4A8) : AppTheme.softBorder),
      ),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Text(notSent ? 'Text your contacts yourself' : 'Also text your contacts',
            style: AppTheme.sans(fontSize: 14.5, fontWeight: FontWeight.w800)),
        const SizedBox(height: 4),
        Text(
          notSent
              ? 'Our SMS could not be sent. Send your live link from your phone now.'
              : 'Send your live link from your own phone too, in case our SMS is slow.',
          style: AppTheme.sans(fontSize: 12.5, color: AppTheme.slateText),
        ),
        const SizedBox(height: 10),
        FilledButton.icon(
          style: FilledButton.styleFrom(backgroundColor: AppTheme.primaryRed, minimumSize: const Size.fromHeight(46)),
          onPressed: () => _open(
            context,
            Uri(scheme: 'sms', path: contacts.map((c) => c.phone).join(','), queryParameters: {'body': _message}),
          ),
          icon: const Icon(Icons.sms_rounded),
          label: Text(contacts.length == 1 ? 'SMS ${contacts.first.name}' : 'SMS all ${contacts.length} contacts'),
        ),
        const SizedBox(height: 6),
        Wrap(spacing: 8, runSpacing: 4, children: [
          for (final c in contacts)
            OutlinedButton.icon(
              onPressed: () => _open(
                context,
                Uri.https('wa.me', '/${c.phone.replaceAll(RegExp(r'[^0-9]'), '')}', {'text': _message}),
              ),
              icon: const Icon(Icons.chat_rounded, size: 18, color: Color(0xFF25D366)),
              label: Text('WhatsApp ${c.name}'),
            ),
        ]),
      ]),
    );
  }
}
