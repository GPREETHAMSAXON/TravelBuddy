import 'dart:convert';

import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';

import '../web/web_config.dart';
import '../api/api_error.dart';
import 'bookings/notification_settings_screen.dart';
import '../session/session.dart';
import '../api/config.dart';
import '../l10n/app_locale.dart';
import '../models/traveller_registration_data.dart';
import '../session/landing.dart';
import '../theme/app_theme.dart';
import '../widgets/form_widgets.dart';
import 'auth/verify_code_screen.dart';
import 'emergency_contacts_screen.dart';
import 'screen1_login.dart';
import 'traveller_screen6_passport.dart';

/// Account settings: name, email and phone confirmation, sign out, data
/// export and account deletion (both app stores require the last two).
class AccountScreen extends StatefulWidget {
  const AccountScreen({super.key});

  @override
  State<AccountScreen> createState() => _AccountScreenState();
}

class _AccountScreenState extends State<AccountScreen> {
  bool _busy = false;

  Future<void> _guard(Future<void> Function() f) async {
    setState(() => _busy = true);
    final messenger = ScaffoldMessenger.of(context);
    try {
      await f();
    } on ApiException catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(e.message)));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  void _toLogin() {
    Navigator.of(context).pushAndRemoveUntil(MaterialPageRoute(builder: (_) => const Screen1Login()), (_) => false);
  }

  Future<void> _editName() async {
    final session = Session.of(context);
    final controller = TextEditingController(text: session.user?.displayName ?? '');
    final name = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Your name'),
        content: TextField(controller: controller, autofocus: true, maxLength: 100),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('Cancel')),
          TextButton(onPressed: () => Navigator.pop(ctx, controller.text.trim()), child: const Text('Save')),
        ],
      ),
    );
    if (name == null || name.isEmpty) return;
    await _guard(() async => session.setUser(await session.auth.updateMe(displayName: name)));
  }

  void _verify(String purpose, {String? destination}) {
    Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => VerifyCodeScreen(
        purpose: purpose,
        destination: destination,
        onDone: (c) => Navigator.of(c).pop(),
      ),
    ));
  }

  Future<void> _addPhone() async {
    final controller = TextEditingController();
    final number = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Your mobile number'),
        content: TextField(
          controller: controller,
          autofocus: true,
          keyboardType: TextInputType.phone,
          decoration: const InputDecoration(hintText: '98765 43210', prefixText: '+91 '),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('Cancel')),
          TextButton(onPressed: () => Navigator.pop(ctx, controller.text), child: const Text('Send code')),
        ],
      ),
    );
    if (number == null || number.trim().isEmpty) return;
    final phone = toE164(number);
    if (!RegExp(r'^\+[1-9][0-9]{7,14}$').hasMatch(phone)) {
      if (mounted) ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('That is not a valid mobile number.')));
      return;
    }
    _verify('verify_phone', destination: phone);
  }

  Future<void> _export() => _guard(() async {
        final data = await Session.of(context).auth.exportData();
        if (!mounted) return;
        final text = const JsonEncoder.withIndent('  ').convert(data);
        await Navigator.of(context).push(MaterialPageRoute(builder: (_) => _ExportPage(text: text)));
      });

  Future<void> _signOut({bool everywhere = false}) => _guard(() async {
        await Session.of(context).signOut(everywhere: everywhere);
        if (mounted) _toLogin();
      });

  Future<void> _delete() async {
    final session = Session.of(context);
    final needsPassword = session.user?.hasPassword ?? true;
    final password = TextEditingController();
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Delete your account?'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text(
              'Your profile, photos and chats are deleted. Records the law requires us to keep '
              '(payments, safety incidents) are kept without your name. This can\'t be undone.',
            ),
            if (needsPassword) ...[
              const SizedBox(height: 12),
              TextField(
                controller: password,
                obscureText: true,
                decoration: const InputDecoration(labelText: 'Your password'),
              ),
            ],
          ],
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Cancel')),
          TextButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Delete', style: TextStyle(color: AppTheme.primaryRed)),
          ),
        ],
      ),
    );
    if (ok != true) return;
    await _guard(() async {
      await session.auth.deleteAccount(password: needsPassword ? password.text : null);
      await session.forget();
      if (mounted) _toLogin();
    });
  }

  Future<void> _open(Uri uri) async {
    if (!await launchUrl(uri, mode: LaunchMode.externalApplication) && mounted) {
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text('Could not open $uri')));
    }
  }

  Future<void> _pickLanguage() async {
    final session = Session.of(context);
    final code = await showDialog<String>(
      context: context,
      builder: (ctx) => SimpleDialog(
        title: Text(tr('language')),
        children: [
          for (final e in AppLocale.names.entries)
            SimpleDialogOption(onPressed: () => Navigator.pop(ctx, e.key), child: Text(e.value)),
        ],
      ),
    );
    if (code == null || code == session.user?.locale) return;
    await _guard(() async {
      final u = await session.auth.updateMe(locale: code);
      session.api.locale = code;
      AppLocale.set(code);
      session.setUser(u);
      if (mounted) await goToLanding(context);
    });
  }

  @override
  Widget build(BuildContext context) {
    final user = Session.of(context, listen: true).user;
    if (user == null) return const SizedBox.shrink();
    Widget tile(IconData icon, String title, {String? subtitle, VoidCallback? onTap, Color? color, Widget? trailing}) =>
        ListTile(
          leading: Icon(icon, color: color ?? AppTheme.primaryOrange),
          title: Text(title, style: AppTheme.sans(fontWeight: FontWeight.w600, color: color ?? AppTheme.darkNavy)),
          subtitle: subtitle == null ? null : Text(subtitle, style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
          trailing: trailing,
          onTap: _busy ? null : onTap,
        );
    return SimplePage(
      title: 'Account',
      subtitle: user.roles.map((r) => r[0].toUpperCase() + r.substring(1)).join(' · '),
      children: [
        if (_busy) const LinearProgressIndicator(color: AppTheme.primaryOrange),
        tile(Icons.badge_outlined, user.displayName, subtitle: 'Name', onTap: _editName, trailing: const Icon(Icons.edit_outlined, size: 18)),
        tile(
          Icons.mail_outline_rounded,
          user.email ?? 'No email',
          subtitle: user.emailVerified ? 'Email confirmed' : 'Email not confirmed — tap to confirm',
          onTap: user.email == null || user.emailVerified ? null : () => _verify('verify_email'),
        ),
        tile(
          Icons.phone_outlined,
          user.phone ?? 'No phone number',
          subtitle: user.phone == null
              ? 'Tap to add. Needed for SOS alerts and phone sign-in'
              : (user.phoneVerified ? 'Phone confirmed — tap to change' : 'Phone not confirmed — tap to confirm'),
          onTap: user.phone == null
              ? _addPhone
              : (!user.phoneVerified ? () => _verify('verify_phone', destination: user.phone) : _addPhone),
        ),
        tile(
          Icons.health_and_safety_outlined,
          'Emergency contacts',
          subtitle: 'Who gets an SMS when you press SOS',
          onTap: () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => const EmergencyContactsScreen())),
        ),
        if (user.isTraveller)
          tile(
            Icons.menu_book_outlined,
            'Passport verification',
            subtitle: 'Earn the Verified Explorer badge',
            onTap: () => Navigator.of(context).push(MaterialPageRoute(
              builder: (_) => TravellerPassportScreen(
                data: TravellerRegistrationData(fullName: user.displayName, email: user.email ?? ''),
              ),
            )),
          ),
        tile(
          Icons.translate_rounded,
          tr('language'),
          subtitle: AppLocale.names[user.locale] ?? 'English',
          onTap: _pickLanguage,
        ),
        if (kIsWeb)
          tile(Icons.phone_android_rounded, 'Get the Android app',
              subtitle: 'Background SOS, trip reminders and offline photos',
              onTap: () => _open(Uri.parse(WebConfig.apkUrl))),
        const Divider(height: 32),
        tile(Icons.notifications_outlined, 'Notifications',
            subtitle: 'Messages, reminders, meal-time ideas, offers, quiet hours',
            onTap: () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => const NotificationSettingsScreen()))),
        tile(Icons.description_outlined, tr('terms'), onTap: () => _open(Uri.parse(AppConfig.termsUrl))),
        tile(Icons.privacy_tip_outlined, tr('privacy'), onTap: () => _open(Uri.parse(AppConfig.privacyUrl))),
        tile(
          Icons.support_agent_rounded,
          'Contact support',
          subtitle: AppConfig.supportEmail,
          onTap: () => _open(Uri(scheme: 'mailto', path: AppConfig.supportEmail)),
        ),
        tile(
          Icons.gavel_rounded,
          tr('grievance'),
          subtitle: AppConfig.grievanceEmail,
          onTap: () => _open(Uri(scheme: 'mailto', path: AppConfig.grievanceEmail)),
        ),
        const Divider(height: 32),
        tile(Icons.download_rounded, 'Download my data', subtitle: 'Everything we hold about you, as JSON', onTap: _export),
        tile(Icons.logout_rounded, 'Sign out', onTap: () => _signOut()),
        tile(Icons.devices_other_rounded, 'Sign out on all devices', onTap: () => _signOut(everywhere: true)),
        const Divider(height: 32),
        tile(Icons.delete_forever_rounded, 'Delete my account', color: AppTheme.primaryRed, onTap: _delete),
      ],
    );
  }
}

class _ExportPage extends StatelessWidget {
  const _ExportPage({required this.text});
  final String text;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('Your data'),
        actions: [
          IconButton(
            tooltip: 'Copy',
            icon: const Icon(Icons.copy_rounded),
            onPressed: () async {
              await Clipboard.setData(ClipboardData(text: text));
              if (context.mounted) {
                ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('Copied')));
              }
            },
          ),
        ],
      ),
      body: SingleChildScrollView(
        padding: const EdgeInsets.all(16),
        child: SelectableText(text, style: const TextStyle(fontFamily: 'monospace', fontSize: 12)),
      ),
    );
  }
}
