import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/models.dart';
import '../../session/session.dart';
import '../../widgets/form_widgets.dart';
import '../../web/responsive.dart';

/// Resets a forgotten password with a code sent by email or SMS.
class ForgotPasswordScreen extends StatefulWidget {
  const ForgotPasswordScreen({super.key, this.initial = ''});
  final String initial;

  @override
  State<ForgotPasswordScreen> createState() => _ForgotPasswordScreenState();
}

class _ForgotPasswordScreenState extends State<ForgotPasswordScreen> {
  late final _identifier = TextEditingController(text: widget.initial);
  final _code = TextEditingController();
  final _password = TextEditingController();
  CodeChallenge? _challenge;
  bool _busy = false;
  bool _obscure = true;
  String? _error;

  @override
  void dispose() {
    _identifier.dispose();
    _code.dispose();
    _password.dispose();
    super.dispose();
  }

  String get _id {
    final t = _identifier.text.trim();
    return t.contains('@') ? t : toE164(t);
  }

  Future<void> _run(Future<void> Function() f) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await f();
    } on ApiException catch (e) {
      setState(() => _error = e.fieldErrors.values.firstOrNull ?? e.message);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _send() => _run(() async {
        if (_identifier.text.trim().isEmpty) throw _local('Enter your email or mobile number.');
        final c = await Session.of(context).auth.forgotPassword(_id);
        setState(() => _challenge = c);
      });

  Future<void> _reset() => _run(() async {
        if (!RegExp(r'^[0-9]{6}$').hasMatch(_code.text.trim())) throw _local('Enter the 6-digit code.');
        if (_password.text.length < 8) throw _local('Use at least 8 characters for the new password.');
        final messenger = ScaffoldMessenger.of(context);
        final navigator = Navigator.of(context);
        await Session.of(context).auth.resetPassword(_challenge!.challengeId, _code.text.trim(), _password.text);
        navigator.pop();
        messenger.showSnackBar(const SnackBar(content: Text('Password changed. Sign in with your new password.')));
      });

  ApiException _local(String m) => ApiException(status: 0, code: 'local', message: m);

  @override
  Widget build(BuildContext context) {
    WebFrame.use(context, WebPageLayout.card); // sign-in and sign-up: a card on big screens
    if (_challenge == null) {
      return SimplePage(
        title: 'Reset your password',
        subtitle: 'We\'ll send a code to your email or phone. If there is no account for it, no code is sent.',
        children: [
          ErrorBanner(_error),
          AppField(
            label: 'Email or mobile number',
            controller: _identifier,
            icon: Icons.alternate_email_rounded,
            keyboardType: TextInputType.emailAddress,
          ),
          const SizedBox(height: 20),
          BusyButton(text: 'Send code', busy: _busy, onPressed: _send),
        ],
      );
    }
    return SimplePage(
      title: 'Choose a new password',
      subtitle: 'Enter the code we sent to ${_challenge!.sentTo}.',
      children: [
        ErrorBanner(_error),
        AppField(
          label: '6-digit code',
          controller: _code,
          icon: Icons.pin_outlined,
          keyboardType: TextInputType.number,
          maxLength: 6,
          autofillHints: const [AutofillHints.oneTimeCode],
        ),
        const SizedBox(height: 12),
        AppField(
          label: 'New password (8 or more characters)',
          controller: _password,
          icon: Icons.lock_outline_rounded,
          obscure: _obscure,
          onToggleObscure: () => setState(() => _obscure = !_obscure),
          autofillHints: const [AutofillHints.newPassword],
        ),
        const SizedBox(height: 20),
        BusyButton(text: 'Change password', busy: _busy, onPressed: _reset),
      ],
    );
  }
}
