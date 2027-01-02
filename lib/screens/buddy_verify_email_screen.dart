import 'dart:async';

import 'package:flutter/material.dart';

import '../services/auth_scope.dart';
import '../services/auth_service.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import '../widgets/gradient_button.dart';
import 'buddy_home.dart';

/// Keeps a buddy out of the portal until they open the link sent to their
/// email. Coming back to the app checks again on its own.
class BuddyVerifyEmailScreen extends StatefulWidget {
  const BuddyVerifyEmailScreen({super.key});

  @override
  State<BuddyVerifyEmailScreen> createState() => _BuddyVerifyEmailScreenState();
}

class _BuddyVerifyEmailScreenState extends State<BuddyVerifyEmailScreen>
    with WidgetsBindingObserver {
  static const _resendDelay = 60;

  bool _checking = false;
  bool _sending = false;
  int _wait = 0;
  Timer? _timer;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _timer?.cancel();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) _check(quiet: true);
  }

  Future<void> _check({bool quiet = false}) async {
    if (_checking) return;
    setState(() => _checking = true);
    String? problem;
    try {
      // Once verified, the portal replaces this screen.
      if (!await AuthScope.of(context).refreshEmailVerified()) {
        problem = 'Your email is not verified yet. Open the link we sent, '
            'then try again.';
      }
    } on AuthException catch (error) {
      problem = error.message;
    }
    if (!mounted) return;
    setState(() => _checking = false);
    if (problem != null && !quiet) _say(problem);
  }

  Future<void> _resend() async {
    if (_sending || _wait > 0) return;
    setState(() => _sending = true);
    String message;
    try {
      await AuthScope.of(context).sendEmailVerification();
      message = 'A new link has been sent. Check your spam folder too.';
      if (mounted) _startWait();
    } on AuthException catch (error) {
      message = error.message;
    }
    if (!mounted) return;
    setState(() => _sending = false);
    _say(message);
  }

  void _startWait() {
    _wait = _resendDelay;
    _timer?.cancel();
    _timer = Timer.periodic(const Duration(seconds: 1), (timer) {
      setState(() => _wait--);
      if (_wait == 0) timer.cancel();
    });
  }

  void _say(String message) => ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(
      SnackBar(
        content: Text(
          message,
          style: AppTypography.notification(color: Colors.white),
        ),
        backgroundColor: AppTheme.darkNavy,
      ),
    );

  @override
  Widget build(BuildContext context) {
    final email = AuthScope.of(context).currentUser?.email ?? 'your email';
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      body: SafeArea(
        child: Center(
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(24),
            child: Column(
              children: [
                Container(
                  width: 92,
                  height: 92,
                  decoration: const BoxDecoration(
                    color: AppTheme.iconBoxBg,
                    shape: BoxShape.circle,
                  ),
                  child: const Icon(
                    Icons.mark_email_unread_outlined,
                    color: AppTheme.primaryOrange,
                    size: 42,
                  ),
                ),
                const SizedBox(height: 24),
                Text(
                  'Verify your email',
                  textAlign: TextAlign.center,
                  style: AppTypography.headingLarge(),
                ),
                const SizedBox(height: 10),
                Text(
                  'Open the link we sent to',
                  textAlign: TextAlign.center,
                  style: AppTypography.body(color: AppTheme.slateText),
                ),
                const SizedBox(height: 2),
                Text(
                  email,
                  textAlign: TextAlign.center,
                  style: AppTypography.bodyEmphasis(color: AppTheme.darkNavy),
                ),
                const SizedBox(height: 10),
                Text(
                  'Then come back here to set up your buddy profile. If you '
                  'cannot find the email, check your spam folder.',
                  textAlign: TextAlign.center,
                  style: AppTypography.bodySmall(color: AppTheme.slateText),
                ),
                const SizedBox(height: 28),
                GradientButton(
                  text: _checking ? 'Checking...' : 'I Have Verified',
                  showArrow: false,
                  isLoading: _checking,
                  onPressed: _check,
                ),
                const SizedBox(height: 10),
                TextButton(
                  onPressed: _sending || _wait > 0 ? null : _resend,
                  child: Text(
                    _wait > 0 ? 'Send again in $_wait s' : 'Send the link again',
                    style: AppTypography.button(
                      color: _sending || _wait > 0
                          ? AppTheme.slateText
                          : AppTheme.primaryOrange,
                    ),
                  ),
                ),
                TextButton(
                  onPressed: () => signOutBuddy(context),
                  child: Text(
                    'Use another account',
                    style: AppTypography.button(color: AppTheme.slateText),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
