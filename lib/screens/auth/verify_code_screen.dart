import 'dart:async';

import 'package:firebase_auth/firebase_auth.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/models.dart';
import '../../services/phone_auth.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/form_widgets.dart';
import '../../web/responsive.dart';

/// Sends a 6-digit code and checks it.
///
/// Phone codes go through Firebase Authentication when the app has a
/// Firebase project (Google sends the SMS); otherwise, and for email, the
/// backend sends them.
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

  // Firebase phone codes.
  bool _firebase = false;
  String? _verificationId;
  int? _resendToken;

  bool get _phone => widget.purpose == 'verify_phone' || widget.purpose == 'login_phone';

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
    if (_phone && widget.destination != null && await FirebasePhone.available()) {
      _firebase = true;
      await _sendWithFirebase();
      return;
    }
    _firebase = false;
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

  Future<void> _sendWithFirebase() async {
    try {
      await FirebasePhone.send(
        widget.destination!,
        resendToken: _resendToken,
        onCodeSent: (id, token) {
          if (!mounted) return;
          setState(() {
            _verificationId = id;
            _resendToken = token;
            _busy = false;
          });
          _startCountdown(30);
        },
        onVerified: (idToken) => _finishWithFirebase(idToken),
        onFailed: _firebaseFailed,
      );
    } on FirebaseAuthException catch (e) {
      _firebaseFailed(e);
    }
  }

  void _firebaseFailed(FirebaseAuthException e) {
    if (!mounted) return;
    if (FirebasePhone.isSetupProblem(e) && _verificationId == null) {
      // Firebase can't send codes here: let the backend send one.
      if (kDebugMode) debugPrint('Firebase phone codes unavailable (${e.code}); using the backend');
      FirebasePhone.disable();
      _send();
      return;
    }
    setState(() {
      _error = FirebasePhone.message(e);
      _busy = false;
    });
  }

  Future<void> _finishWithFirebase(String idToken) async {
    if (!mounted) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    final session = Session.of(context);
    try {
      final r = await session.auth.firebasePhone(widget.purpose, idToken);
      if (r.auth != null) await session.signIn(r.auth!);
      if (r.user != null) session.setUser(r.user!);
      if (mounted) widget.onDone(context);
    } on ApiException catch (e) {
      if (e.status == 501) {
        // This server doesn't accept Firebase codes yet.
        FirebasePhone.disable();
        setState(() => _verificationId = null);
        _send();
        return;
      }
      if (mounted) setState(() => _error = e.message);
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
    if (_firebase) {
      final id = _verificationId;
      if (id == null) return;
      setState(() {
        _busy = true;
        _error = null;
      });
      try {
        final token = await FirebasePhone.confirm(id, code);
        await _finishWithFirebase(token);
      } on FirebaseAuthException catch (e) {
        if (mounted) {
          setState(() {
            _error = FirebasePhone.message(e);
            _busy = false;
          });
        }
      }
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
    WebFrame.use(context, WebPageLayout.card); // sign-in and sign-up: a card on big screens
    final what = switch (widget.purpose) {
      'verify_email' => 'Confirm your email',
      'verify_phone' => 'Confirm your phone',
      _ => 'Sign in with a code',
    };
    final sentTo = _firebase
        ? (_verificationId == null ? 'Sending a code…' : 'We sent a 6-digit code by SMS to ${widget.destination}.')
        : _challenge == null
            ? 'Sending a code…'
            : 'We sent a 6-digit code to ${_challenge!.sentTo}.';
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
        if (kDebugMode && !_firebase)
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
