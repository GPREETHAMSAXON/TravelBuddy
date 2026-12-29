import 'package:flutter/material.dart';

import '../api/api_error.dart';
import '../screens/screen0_onboarding.dart';
import '../theme/app_theme.dart';
import 'landing.dart';
import 'session.dart';

/// The app's first screen: resumes the saved session, then shows the
/// onboarding slides (signed out) or the user's landing screen.
class StartGate extends StatefulWidget {
  const StartGate({super.key});

  @override
  State<StartGate> createState() => _StartGateState();
}

class _StartGateState extends State<StartGate> {
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _start());
  }

  Future<void> _start() async {
    setState(() => _error = null);
    final session = Session.of(context);
    final navigator = Navigator.of(context);
    await session.start();
    if (!mounted) return;
    switch (session.status) {
      case SessionStatus.signedIn:
        try {
          final screen = await landingScreen(session);
          navigator.pushAndRemoveUntil(MaterialPageRoute(builder: (_) => screen), (_) => false);
        } on ApiException catch (e) {
          setState(() => _error = e.message);
        }
      case SessionStatus.signedOut:
        navigator.pushReplacement(MaterialPageRoute(builder: (_) => const OnboardingScreen()));
      case SessionStatus.offline:
        setState(() => _error = "Can't reach TravelBuddy. Check your internet connection.");
      case SessionStatus.starting:
        break;
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      body: Center(
        child: Padding(
          padding: const EdgeInsets.all(32),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text('Travel Buddy', style: AppTheme.serif(fontSize: 30)),
              const SizedBox(height: 24),
              if (_error == null)
                const CircularProgressIndicator(color: AppTheme.primaryOrange)
              else ...[
                Text(_error!, textAlign: TextAlign.center, style: AppTheme.sans(color: AppTheme.slateText)),
                const SizedBox(height: 16),
                ElevatedButton(onPressed: _start, child: const Text('Try again')),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
