import 'package:flutter/material.dart';

import '../api/api_error.dart';
import '../api/kyc_api.dart';
import '../models/traveller_registration_data.dart';
import '../screens/screen2_identity.dart';
import '../screens/screen3_personal_details.dart';
import '../screens/screen5_dashboard.dart';
import '../screens/traveller_screen2_profile.dart';
import '../screens/traveller_screen7_home.dart';
import 'session.dart';

/// Picks the first screen for a signed-in user: their role's home if the
/// profile is set up, otherwise the first onboarding step.
///
/// [preferRole] is the portal chosen on the login screen ("traveller" or
/// "buddy"); it wins when the account has that role.
Future<Widget> landingScreen(Session session, {String? preferRole}) async {
  final user = session.user!;
  final role = (preferRole != null && user.roles.contains(preferRole))
      ? preferRole
      : (user.isBuddy && !user.isTraveller ? 'buddy' : 'traveller');

  if (role == 'buddy') {
    final p = (await session.api.get('/v1/buddies/me') as Map).cast<String, dynamic>();
    // Onboarding order: personal details, interests (which saves the date
    // of birth), then identity verification.
    if (p['dateOfBirth'] == null) return const Screen3PersonalDetails();
    final kyc = await KycApi(session.api).status();
    final c = kyc.buddyIdentity;
    if (c == null || c.needsNewSubmission) return const Screen2IdentityVerification();
    return const Screen5BuddyDashboard();
  }

  final p = (await session.api.get('/v1/travellers/me') as Map).cast<String, dynamic>();
  final data = TravellerRegistrationData(fullName: user.displayName, email: user.email ?? '');
  if (p['dateOfBirth'] == null) return TravellerProfileScreen(data: data);
  data.nationality = p['nationality'] as String? ?? '';
  return TravellerHomeScreen(data: data);
}

/// Replaces the whole navigation stack with the user's landing screen.
/// Shows the error and stays put if the profile can't be loaded.
Future<void> goToLanding(BuildContext context, {String? preferRole}) async {
  final session = Session.of(context);
  final navigator = Navigator.of(context);
  final messenger = ScaffoldMessenger.of(context);
  try {
    final screen = await landingScreen(session, preferRole: preferRole);
    navigator.pushAndRemoveUntil(MaterialPageRoute(builder: (_) => screen), (_) => false);
  } on ApiException catch (e) {
    messenger.showSnackBar(SnackBar(content: Text(e.message)));
  }
}
