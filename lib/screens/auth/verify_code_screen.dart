import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/models.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/form_widgets.dart';

/// Sends a 6-digit code and checks it.
///
/// purpose `verify_email` / `verify_phone` confirm the signed-in user's
/// email or a phone to add; `login_phone` signs in with a phone number.
/// [onDone] runs after a correct code (the session is already updated).
class VerifyCodeScreen extends StatefulWidget {
  const VerifyCodeScreen({
    super.key,
    required this.purpose,
    required this.onDone,
    this.destination,
    this.onSkip,
  });

  final String purpose;
  final String? destination;
  final void Function(BuildContext context) onDone;
  final void Function(BuildContext context)? onSkip;

  @override
  State<VerifyCodeScreen> createState() => _VerifyCodeScreenState();
}

class _VerifyCodeScreenState extends State<VerifyCodeScreen> {
  final _code = TextEditingController();
  CodeChallenge? _challenge;
  bool _busy = false;
  String? _error;
  int _wait = 0;
  Timer? _timer;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _send());
  }

  @override
  void dispose() {
    _timer?.cancel();
    _code.dispose();
    super.dispose();
  }

  Future<void> _send() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final c = await Session.of(context).auth.sendCode(widget.purpose, destination: widget.destination);
      _startCountdown(c.resendAfter.inSeconds);
      setState(() => _challenge = c);
    } on ApiException catch (e) {
      if (e.retryAfter != null) _startCountdown(e.retryAfter!.inSeconds);
      setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  void _startCountdown(int seconds) {
    _timer?.cancel();
    setState(() => _wait = seconds);
    _timer = Timer.periodic(const Duration(seconds: 1), (t) {
      if (!mounted || _wait <= 1) {
        t.cancel();
        if (mounted) setState(() => _wait = 0);
        return;
      }
      setState(() => _wait--);
    });
  }

  Future<void> _verify() async {
    final code = _code.text.trim();
    if (!RegExp(r'^[0-9]{6}$').hasMatch(code)) {
      setState(() => _error = 'Enter the 6-digit code.');
      return;
    }
    if (_challenge == null) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    final session = Session.of(context);
    try {
      final signIn = widget.purpose == 'login_phone';
      final r = await session.auth.verifyCode(_challenge!.challengeId, code, signIn: signIn);
      if (r.auth != null) await session.signIn(r.auth!);
      if (r.user != null) session.setUser(r.user!);
      if (mounted) widget.onDone(context);
    } on ApiException catch (e) {
      setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final what = switch (widget.purpose) {
      'verify_email' => 'Confirm your email',
      'verify_phone' => 'Confirm your phone',
      _ => 'Sign in with a code',
    };
    final sentTo = _challenge == null ? 'Sending a code…' : 'We sent a 6-digit code to ${_challenge!.sentTo}.';
    return SimplePage(
      title: what,
      subtitle: sentTo,
      children: [
        ErrorBanner(_error),
        AppField(
          label: '6-digit code',
          controller: _code,
          icon: Icons.pin_outlined,
          keyboardType: TextInputType.number,
          maxLength: 6,
          autofillHints: const [AutofillHints.oneTimeCode],
          textInputAction: TextInputAction.done,
          onSubmitted: (_) => _verify(),
        ),
        if (kDebugMode)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text('Local backend: the code is printed in `make logs`.',
                style: AppTheme.sans(fontSize: 11.5, color: AppTheme.lightSlate)),
          ),
        const SizedBox(height: 20),
        BusyButton(text: 'Confirm', busy: _busy, onPressed: _verify),
        const SizedBox(height: 12),
        Center(
          child: TextButton(
            onPressed: _wait > 0 || _busy ? null : _send,
            child: Text(_wait > 0 ? 'Send a new code in ${_wait}s' : 'Send a new code'),
          ),
        ),
        if (widget.onSkip != null)
          Center(
            child: TextButton(
              onPressed: () => widget.onSkip!(context),
              child: Text('Do this later', style: AppTheme.sans(color: AppTheme.slateText)),
            ),
          ),
      ],
    );
  }
}
