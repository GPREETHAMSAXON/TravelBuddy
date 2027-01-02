import 'dart:async';

import 'package:flutter/material.dart';

import '../services/auth_scope.dart';
import '../services/buddy_service.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import '../widgets/gradient_button.dart';
import 'buddy_profile_form_screen.dart';
import 'buddy_verify_email_screen.dart';
import 'screen1_login.dart';
import 'screen2_identity.dart';
import 'screen5_dashboard.dart';

/// Ends the buddy's session and goes back to the login page.
Future<void> signOutBuddy(BuildContext context) async {
  final navigator = Navigator.of(context);
  await AuthScope.of(context).signOut();
  if (!navigator.mounted) return;
  navigator.pushAndRemoveUntil(
    MaterialPageRoute(builder: (_) => const Screen1Login()),
    (route) => false,
  );
}

/// The Buddy portal. The dashboard opens once the email is verified, the
/// profile is filled in and the ID photos are sent.
class BuddyHome extends StatefulWidget {
  const BuddyHome({super.key});

  @override
  State<BuddyHome> createState() => _BuddyHomeState();
}

class _BuddyHomeState extends State<BuddyHome> {
  String? _loadedUid;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final user = AuthScope.of(context).currentUser;
    if (user == null || !user.emailVerified || user.uid == _loadedUid) return;
    _loadedUid = user.uid;
    // Not during the build: loading tells its listeners right away.
    scheduleMicrotask(BuddyService.instance.load);
  }

  @override
  Widget build(BuildContext context) {
    final user = AuthScope.of(context).currentUser;
    if (user == null) return const _Waiting();
    if (!user.emailVerified) return const BuddyVerifyEmailScreen();
    return ListenableBuilder(
      listenable: BuddyService.instance,
      builder: (context, _) {
        final account = BuddyService.instance.account;
        if (account == null) {
          final error = BuddyService.instance.error;
          return error == null ? const _Waiting() : _Failed(error);
        }
        if (!account.isComplete) {
          return BuddyProfileFormScreen(account: account, firstTime: true);
        }
        // Buddies the team already approved are not asked again.
        if (!account.identitySent && !account.isVerified) {
          return Screen2IdentityVerification(account: account, firstTime: true);
        }
        return Screen5BuddyDashboard(account: account);
      },
    );
  }
}

class _Waiting extends StatelessWidget {
  const _Waiting();

  @override
  Widget build(BuildContext context) => const Scaffold(
        backgroundColor: AppTheme.creamBg,
        body: Center(
          child: CircularProgressIndicator(color: AppTheme.primaryOrange),
        ),
      );
}

class _Failed extends StatelessWidget {
  const _Failed(this.message);

  final String message;

  @override
  Widget build(BuildContext context) => Scaffold(
        backgroundColor: AppTheme.creamBg,
        body: SafeArea(
          child: Center(
            child: SingleChildScrollView(
              padding: const EdgeInsets.all(24),
              child: Column(
                children: [
                  const Icon(
                    Icons.info_outline_rounded,
                    color: AppTheme.primaryOrange,
                    size: 44,
                  ),
                  const SizedBox(height: 16),
                  Text(
                    message,
                    textAlign: TextAlign.center,
                    style: AppTypography.body(color: AppTheme.darkNavy),
                  ),
                  const SizedBox(height: 24),
                  GradientButton(
                    text: 'Try Again',
                    showArrow: false,
                    onPressed: BuddyService.instance.load,
                  ),
                  const SizedBox(height: 8),
                  TextButton(
                    onPressed: () => signOutBuddy(context),
                    child: Text(
                      'Sign in with another account',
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
