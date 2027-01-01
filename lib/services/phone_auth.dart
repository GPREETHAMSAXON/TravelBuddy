import 'dart:async';

import 'package:firebase_auth/firebase_auth.dart';
import 'package:firebase_core/firebase_core.dart';
import 'package:flutter/foundation.dart';

import '../web/web_config.dart';

/// Phone codes through Firebase Authentication: Google sends the SMS and
/// the app gets an ID token that proves the number, which the backend
/// checks (POST /v1/auth/phone/firebase). The Firebase session itself is
/// not kept; the app signs in to TravelBuddy, not to Firebase.
///
/// Needs android/app/google-services.json with the app's signing
/// fingerprints registered, and the Phone provider on in the Firebase
/// console. Real SMS need the Blaze plan; test numbers work without it.
class FirebasePhone {
  FirebasePhone._();

  static bool? _available;

  /// Whether this build has a Firebase project to send codes with.
  static Future<bool> available() async {
    if (_available != null) return _available!;
    // The website: Firebase with the web app's config and a reCAPTCHA check.
    if (kIsWeb) return _available = await WebConfig.initFirebase();
    if (!(defaultTargetPlatform == TargetPlatform.android || defaultTargetPlatform == TargetPlatform.iOS)) {
      return _available = false;
    }
    try {
      if (Firebase.apps.isEmpty) await Firebase.initializeApp();
      return _available = true;
    } catch (_) {
      return _available = false;
    }
  }

  /// Stops using Firebase for the rest of this run (the server has no
  /// Firebase project, or SMS sending is off for it).
  static void disable() => _available = false;

  /// Sends a code. [onCodeSent] gets the verification ID to confirm with.
  /// On Android the code may be read automatically; then [onVerified] gets
  /// the ID token straight away.
  static Future<void> send(
    String phoneE164, {
    required void Function(String verificationId, int? resendToken) onCodeSent,
    required void Function(String idToken) onVerified,
    required void Function(FirebaseAuthException error) onFailed,
    int? resendToken,
  }) async {
    if (kIsWeb) {
      // Browsers: Firebase shows an invisible reCAPTCHA, then sends the SMS.
      try {
        final result = await FirebaseAuth.instance.signInWithPhoneNumber(phoneE164);
        final id = 'web:${++_webSeq}';
        _webResults[id] = result;
        onCodeSent(id, null);
      } on FirebaseAuthException catch (e) {
        onFailed(e);
      }
      return;
    }
    await FirebaseAuth.instance.verifyPhoneNumber(
      phoneNumber: phoneE164,
      timeout: const Duration(seconds: 60),
      forceResendingToken: resendToken,
      verificationCompleted: (credential) async {
        try {
          onVerified(await _token(credential));
        } on FirebaseAuthException catch (e) {
          onFailed(e);
        }
      },
      verificationFailed: onFailed,
      codeSent: onCodeSent,
      codeAutoRetrievalTimeout: (_) {},
    );
  }

  /// Checks a typed code and returns the ID token.
  static Future<String> confirm(String verificationId, String code) async {
    final web = _webResults[verificationId];
    if (web != null) {
      final result = await web.confirm(code);
      _webResults.remove(verificationId);
      return _idToken(result);
    }
    return _token(PhoneAuthProvider.credential(verificationId: verificationId, smsCode: code));
  }

  // Website sign-ins waiting for their code, by the ID given to onCodeSent.
  static final Map<String, ConfirmationResult> _webResults = {};
  static int _webSeq = 0;

  static Future<String> _token(PhoneAuthCredential credential) async =>
      _idToken(await FirebaseAuth.instance.signInWithCredential(credential));

  static Future<String> _idToken(UserCredential result) async {
    final token = await result.user?.getIdToken(true);
    await FirebaseAuth.instance.signOut();
    if (token == null) {
      throw FirebaseAuthException(code: 'no-token', message: 'Verification failed. Request a new code.');
    }
    return token;
  }

  /// A short message for people, in place of Firebase's technical one.
  static String message(FirebaseAuthException e) => switch (e.code) {
        'invalid-verification-code' => 'That code is not right. Check the SMS and try again.',
        'session-expired' || 'code-expired' => 'The code expired. Request a new one.',
        'too-many-requests' => 'Too many attempts. Wait a few minutes and try again.',
        'invalid-phone-number' => 'Enter a valid mobile number.',
        'quota-exceeded' => 'We can’t send more codes today. Try again tomorrow.',
        'network-request-failed' => 'No connection. Check your internet and try again.',
        _ => e.message ?? 'Verification failed. Try again.',
      };

  /// Errors that mean Firebase can't send codes at all here, so the app
  /// should use the backend's own codes instead.
  static bool isSetupProblem(FirebaseAuthException e) => const {
        'operation-not-allowed',
        'billing-not-enabled',
        'app-not-authorized',
        'invalid-app-credential',
        // The website's domain isn't authorised in Firebase, or reCAPTCHA failed.
        'unauthorized-domain',
        'captcha-check-failed',
        'missing-client-identifier',
        'internal-error',
      }.contains(e.code);
}
