import 'package:firebase_messaging/firebase_messaging.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:maplibre_gl/maplibre_gl.dart';

import 'api/config.dart';
import 'app_nav.dart';
import 'l10n/app_locale.dart';
import 'models/buddy_registration_data.dart';
import 'screens/screen1_login.dart';
import 'services/content_bridge.dart';
import 'services/live.dart';
import 'services/push.dart';
import 'session/session.dart';
import 'session/start_gate.dart';
import 'theme/app_theme.dart';
import 'web/responsive.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  if (kIsWeb) {
    // The website serves MapLibre GL JS itself (web/vendor/), so no outside
    // script host is needed (see the site's Content-Security-Policy).
    MapLibreMap.webLibrarySource = const MapLibreJsSource.urls(
      scriptUrl: '/vendor/maplibre-gl-6.4.1/maplibre-gl.mjs',
      styleUrl: '/vendor/maplibre-gl-6.4.1/maplibre-gl.css',
    );
  }
  if (!kIsWeb) {
    try {
      FirebaseMessaging.onBackgroundMessage(firebaseBackgroundMessage);
    } catch (_) {
      // No Firebase project in this build: pushes stay off.
    }
  }
  SystemChrome.setSystemUIOverlayStyle(
    const SystemUiOverlayStyle(
      statusBarColor: Colors.transparent,
      statusBarIconBrightness: Brightness.dark,
    ),
  );
  final problem = AppConfig.releaseProblem();
  if (problem != null) {
    runApp(MaterialApp(home: Scaffold(body: Center(child: Padding(padding: const EdgeInsets.all(24), child: Text(problem))))));
    return;
  }
  runApp(TravelBuddyApp(session: Session.production()));
}

class TravelBuddyApp extends StatefulWidget {
  const TravelBuddyApp({super.key, required this.session});

  final Session session;

  @override
  State<TravelBuddyApp> createState() => _TravelBuddyAppState();
}

class _TravelBuddyAppState extends State<TravelBuddyApp> {
  final BuddyRegistrationData _registrationData = BuddyRegistrationData();
  late SessionStatus _lastStatus = widget.session.status;

  @override
  void initState() {
    super.initState();
    widget.session.addListener(_onSessionChanged);
    widget.session.beforeSignOut = PushService.instance.unregister;
    // Reels, Explore map and plan-a-trip book and save through this backend.
    ContentBridge.attach(widget.session);
  }

  @override
  void dispose() {
    widget.session.removeListener(_onSessionChanged);
    super.dispose();
  }

  // When the server ends the session (expired, signed out on another
  // device, account suspended), go back to the login screen.
  void _onSessionChanged() {
    final s = widget.session.status;
    final locale = widget.session.user?.locale;
    if (locale != null) {
      widget.session.api.locale = locale;
      AppLocale.set(locale);
    }
    if (s == SessionStatus.signedIn && _lastStatus != SessionStatus.signedIn) {
      LiveUpdates.instance.connect(widget.session.api);
      PushService.instance.register(widget.session.api);
    } else if (s != SessionStatus.signedIn) {
      LiveUpdates.instance.disconnect();
    }
    if (_lastStatus == SessionStatus.signedIn && s == SessionStatus.signedOut && widget.session.signedOutReason != null) {
      appNavigatorKey.currentState?.pushAndRemoveUntil(
        MaterialPageRoute(builder: (_) => const Screen1Login()),
        (_) => false,
      );
    }
    _lastStatus = s;
  }

  @override
  Widget build(BuildContext context) {
    return SessionScope(
      session: widget.session,
      child: RegistrationScope(
        data: _registrationData,
        child: ValueListenableBuilder<Locale>(
          valueListenable: AppLocale.current,
          builder: (context, locale, _) => MaterialApp(
          title: 'Travel Buddy',
          locale: locale,
          supportedLocales: AppLocale.supported,
          localizationsDelegates: const [
            GlobalMaterialLocalizations.delegate,
            GlobalWidgetsLocalizations.delegate,
            GlobalCupertinoLocalizations.delegate,
          ],
          navigatorKey: appNavigatorKey,
          debugShowCheckedModeBanner: false,
          theme: ThemeData(
            useMaterial3: true,
            scaffoldBackgroundColor: AppTheme.creamBg,
            colorScheme: ColorScheme.fromSeed(
              seedColor: AppTheme.primaryOrange,
              primary: AppTheme.primaryOrange,
              surface: AppTheme.creamBg,
            ),
            fontFamily: 'Poppins',
            // The website on big screens: pages in a centred column (lib/web/responsive.dart).
            pageTransitionsTheme: kIsWeb ? WebPageTransitions.theme : null,
          ),
          home: const StartGate(),
          ),
        ),
      ),
    );
  }
}
