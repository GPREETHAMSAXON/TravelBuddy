import 'package:flutter/material.dart';
import '../app_features.dart';
import '../models/buddy_registration_data.dart';
import '../models/traveller_registration_data.dart';
import '../services/auth_scope.dart';
import '../services/auth_service.dart';
import '../services/supabase_service.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import '../widgets/google_logo.dart';
import '../widgets/gradient_button.dart';
import '../widgets/login_input_field.dart';
import 'buddy_home.dart';
import 'screen0_onboarding.dart';
import 'screen3_personal_details.dart';
import 'traveller_screen2_profile.dart';
import 'traveller_screen7_home.dart';

class Screen1Login extends StatefulWidget {
  final bool? isBuddyPortal;
  const Screen1Login({super.key, this.isBuddyPortal});

  @override
  State<Screen1Login> createState() => _Screen1LoginState();
}

class _Screen1LoginState extends State<Screen1Login> {
  late TextEditingController _emailController;
  late TextEditingController _passwordController;
  bool _obscurePassword = true;
  bool _rememberMe = true;
  bool _isBuddyPortal = false;
  bool _isSigningIn = false;
  bool _isGoogleSigningIn = false;
  bool _didSyncInitialFields = false;

  UserRole get _selectedRole =>
      _isBuddyPortal ? UserRole.buddy : UserRole.traveller;

  bool _isValidEmail(String value) {
    return RegExp(r'^[^@\s]+@[^@\s]+\.[^@\s]+$').hasMatch(value.trim());
  }

  @override
  void initState() {
    super.initState();
    _emailController = TextEditingController();
    _passwordController = TextEditingController();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_didSyncInitialFields) return;
    _didSyncInitialFields = true;
    final data = RegistrationScope.of(context);
    _emailController.text = data.loginEmail;
    _rememberMe = data.rememberMe;
    _isBuddyPortal = AppFeatures.buddyPortal &&
        (widget.isBuddyPortal ?? data.isBuddyPortalActive);
  }

  @override
  void dispose() {
    _emailController.dispose();
    _passwordController.dispose();
    super.dispose();
  }

  void _showAuthError(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(
        SnackBar(
          content: Row(
            children: [
              const Icon(
                Icons.error_outline_rounded,
                color: Colors.white,
                size: 18,
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  message,
                  style: AppTypography.notification(color: Colors.white),
                ),
              ),
            ],
          ),
          backgroundColor: AppTheme.darkNavy,
          duration: const Duration(seconds: 4),
        ),
      );
  }

  void _showAuthSuccess(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(
        SnackBar(
          content: Text(
            message,
            style: AppTypography.notification(color: Colors.white),
          ),
          backgroundColor: AppTheme.successGreen,
          duration: const Duration(seconds: 4),
        ),
      );
  }

  void _navigateToHome(UserRole role, AuthUser user) {
    final data = RegistrationScope.of(context);
    data.loginEmail = _emailController.text.trim();
    data.rememberMe = _rememberMe;
    data.isBuddyPortalActive = role == UserRole.buddy;

    if (role == UserRole.buddy) {
      final displayName = user.displayName?.trim();
      final email = user.email?.trim();
      if (displayName != null && displayName.isNotEmpty) {
        data.fullName = displayName;
      }
      if (email != null && email.isNotEmpty) {
        data.emailAddress = email;
      }
      Navigator.of(context).pushAndRemoveUntil(
        MaterialPageRoute(
          builder: (context) => const BuddyHome(),
        ),
        (route) => false,
      );
      return;
    }

    // Populate Traveller profile with real data from the Google account.
    // Google Sign-In does not provide a phone number, so phoneNumber is left
    // empty — the user can add it later from their profile.
    final googlePhotoUrl = user.photoUrl;
    Navigator.of(context).pushAndRemoveUntil(
      MaterialPageRoute(
        builder: (context) => TravellerHomeScreen(
          data: TravellerRegistrationData(
            fullName: user.displayName?.trim() ?? '',
            email: user.email?.trim() ?? _emailController.text.trim(),
            phoneNumber: '',
            countryCode: '+91',
            profileImagePath: googlePhotoUrl?.isNotEmpty == true
                ? googlePhotoUrl!
                : '',
          ),
        ),
      ),
      (route) => false,
    );
  }

  // Real Firebase email/password sign-in for the selected portal.
  Future<void> _onLoginPressed() => _signInWithEmailPassword();

  Future<void> _onTravellerLoginPressed() => _signInWithEmailPassword();

  Future<void> _signInWithEmailPassword() async {
    if (_isSigningIn) return;
    FocusScope.of(context).unfocus();

    final email = _emailController.text.trim();
    final password = _passwordController.text;
    if (!_isValidEmail(email)) {
      _showAuthError('Enter a valid email address.');
      return;
    }
    if (password.isEmpty) {
      _showAuthError('Enter your password, or continue with Google.');
      return;
    }

    final role = _selectedRole;
    final auth = AuthScope.of(context);
    setState(() => _isSigningIn = true);
    try {
      final user = await auth.signInWithEmailPassword(
        email: email,
        password: password,
        role: role,
        rememberMe: _rememberMe,
      );
      if (!mounted) return;

      // Sync Supabase Auth session & retrieve saved profile/preferences/plans.
      if (role == UserRole.traveller && SupabaseService.instance.isConfigured) {
        final hasSupabase = await SupabaseService.instance.ensureAuthSession(
          email: email,
          password: password,
          fullName: user.displayName,
        );
        if (hasSupabase) {
          final loadedData = TravellerRegistrationData(
            fullName: user.displayName?.trim() ?? '',
            email: user.email?.trim() ?? email,
          );
          await SupabaseService.instance.loadTravellerDataInto(
            loadedData,
            emailHint: email,
          );
          if (!mounted) return;
          Navigator.of(context).pushAndRemoveUntil(
            MaterialPageRoute(
              builder: (_) => TravellerHomeScreen(data: loadedData),
            ),
            (route) => false,
          );
          return;
        }
      }

      _navigateToHome(role, user);
    } on AuthException catch (error) {
      if (!error.isCancellation) _showAuthError(error.message);
    } catch (_) {
      _showAuthError('Sign-in failed. Please try again.');
    } finally {
      if (mounted) setState(() => _isSigningIn = false);
    }
  }

  // Clicking "New Traveller?" navigates to Registration / Verification Flow (Screen 2)
  void _onNewTravellerPressed() {
    Navigator.of(context).push(
      MaterialPageRoute(
        builder: (context) => TravellerProfileScreen(
          data: TravellerRegistrationData(
            email: _emailController.text,
          ),
        ),
      ),
    );
  }

  // The ID photos are asked for in the portal, once there is an account.
  void _onNewToTravelBuddyPressed() {
    Navigator.of(context).push(
      MaterialPageRoute(
        builder: (context) => const Screen3PersonalDetails(),
      ),
    );
  }

  // Sends a real Firebase password reset email.
  Future<void> _showForgotPasswordDialog() async {
    final resetController = TextEditingController(text: _emailController.text);
    final email = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(20)),
        title: Text(
          'Reset Password',
          style: AppTypography.sectionTitle(),
        ),
        content: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                'Enter your email address to receive a password reset link:',
                style: AppTypography.bodySmall(color: AppTheme.slateText),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: resetController,
                keyboardType: TextInputType.emailAddress,
                style: AppTypography.input(),
                decoration: InputDecoration(
                  prefixIcon: const Icon(
                    Icons.mail_outline_rounded,
                    color: AppTheme.primaryOrange,
                    size: 20,
                  ),
                  border: OutlineInputBorder(
                    borderRadius: BorderRadius.circular(12),
                  ),
                ),
              ),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: Text(
              'Cancel',
              style: AppTypography.button(color: AppTheme.slateText),
            ),
          ),
          ElevatedButton(
            style: ElevatedButton.styleFrom(
              backgroundColor: AppTheme.primaryOrange,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(12),
              ),
            ),
            onPressed: () {
              Navigator.pop(ctx, resetController.text.trim());
            },
            child: Text(
              'Send Link',
              style: AppTypography.button(color: Colors.white),
            ),
          ),
        ],
      ),
    );

    if (email == null || email.isEmpty || !mounted) return;
    if (!_isValidEmail(email)) {
      _showAuthError('Enter a valid email address.');
      return;
    }

    try {
      await AuthScope.of(context).sendPasswordResetEmail(email);
      if (!mounted) return;
      _showAuthSuccess(
        'Password reset link sent to $email. Check your inbox and spam folder.',
      );
    } on AuthException catch (error) {
      _showAuthError(error.message);
    } catch (_) {
      _showAuthError('Could not send the reset email. Please try again.');
    }
  }

  // Opens the real Google account picker, then signs the chosen Google email
  // into Firebase and enters the selected portal.
  Future<void> _onGoogleSignInPressed() async {
    if (_isSigningIn) return;
    FocusScope.of(context).unfocus();

    final role = _selectedRole;
    final auth = AuthScope.of(context);
    setState(() {
      _isSigningIn = true;
      _isGoogleSigningIn = true;
    });
    try {
      final user = await auth.signInWithGoogle(
        role: role,
        rememberMe: _rememberMe,
      );
      if (!mounted) return;
      if (role == UserRole.traveller && user.isNewUser) {
        final newUserData = TravellerRegistrationData(
          fullName: user.displayName?.trim() ?? '',
          email: user.email?.trim() ?? '',
          profileImagePath: user.photoUrl?.trim() ?? '',
        );
        Navigator.of(context).pushAndRemoveUntil(
          MaterialPageRoute(
            builder: (_) => TravellerProfileScreen(data: newUserData),
          ),
          (route) => false,
        );
        return;
      }
      _navigateToHome(role, user);
    } on AuthException catch (error) {
      if (!error.isCancellation) {
        _showAuthError('${error.code}: ${error.message}');
      }
    } catch (error) {
      _showAuthError('Google sign-in failed: $error');
    } finally {
      if (mounted) {
        setState(() {
          _isSigningIn = false;
          _isGoogleSigningIn = false;
        });
      }
    }
  }

  // Contact Support Modal
  void _showContactSupportModal() {
    showModalBottomSheet(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.white,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(24)),
      ),
      builder: (ctx) => Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                Text(
                  'Travel Buddy Support',
                  style: AppTypography.sectionTitle(),
                ),
                GestureDetector(
                  onTap: () => Navigator.pop(ctx),
                  child: Container(
                    width: 32,
                    height: 32,
                    decoration: BoxDecoration(
                      color: const Color(0xFFFAF7F3),
                      shape: BoxShape.circle,
                      border: Border.all(color: const Color(0xFFE8E0D6)),
                    ),
                    child: const Icon(Icons.close_rounded, size: 18, color: AppTheme.slateText),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 6),
            Text(
              'Our local partner support team is available 24/7.',
              style: AppTypography.bodySmall(color: AppTheme.slateText),
            ),
            const SizedBox(height: 18),
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: Container(
                width: 40,
                height: 40,
                decoration: BoxDecoration(
                  color: AppTheme.iconBoxBg,
                  borderRadius: BorderRadius.circular(10),
                ),
                child: const Icon(Icons.phone_in_talk_rounded, color: AppTheme.primaryOrange),
              ),
              title: Text('Partner Helpline', style: AppTypography.itemTitle()),
              subtitle: Text('+91 1800-BUDDY-HELP (Toll Free)', style: AppTypography.bodySmall(
                color: AppTheme.slateText,
              )),
              onTap: () {
                Navigator.pop(ctx);
                ScaffoldMessenger.of(context).showSnackBar(
                  SnackBar(
                    content: Text('Calling +91 1800-BUDDY-HELP...', style: AppTypography.notification(color: Colors.white)),
                    backgroundColor: AppTheme.darkNavy,
                  ),
                );
              },
            ),
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: Container(
                width: 40,
                height: 40,
                decoration: BoxDecoration(
                  color: AppTheme.iconBoxBg,
                  borderRadius: BorderRadius.circular(10),
                ),
                child: const Icon(Icons.mail_outline_rounded, color: AppTheme.primaryOrange),
              ),
              title: Text('Email Support', style: AppTypography.itemTitle()),
              subtitle: Text('support@travelbuddy.com', style: AppTypography.bodySmall(
                color: AppTheme.slateText,
              )),
              onTap: () {
                Navigator.pop(ctx);
                ScaffoldMessenger.of(context).showSnackBar(
                  SnackBar(
                    content: Text('Opening mail client to support@travelbuddy.com', style: AppTypography.notification(color: Colors.white)),
                    backgroundColor: AppTheme.darkNavy,
                  ),
                );
              },
            ),
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: Container(
                width: 40,
                height: 40,
                decoration: BoxDecoration(
                  color: AppTheme.iconBoxBg,
                  borderRadius: BorderRadius.circular(10),
                ),
                child: const Icon(Icons.chat_bubble_outline_rounded, color: AppTheme.primaryOrange),
              ),
              title: Text('Live Buddy Chat', style: AppTypography.itemTitle()),
              subtitle: Text('Instant replies within 2 mins', style: AppTypography.bodySmall(
                color: AppTheme.slateText,
              )),
              onTap: () {
                Navigator.pop(ctx);
                ScaffoldMessenger.of(context).showSnackBar(
                  SnackBar(
                    content: Text('Connecting to Travel Buddy Live Agent...', style: AppTypography.notification(color: Colors.white)),
                    backgroundColor: AppTheme.darkNavy,
                  ),
                );
              },
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      body: SingleChildScrollView(
        physics: const BouncingScrollPhysics(),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            // Beach Sunset Header with clean crisp photo on right (no blur, no smears, no ghost text)
            Stack(
              children: [
                // Clean Beach Photograph on Top Right
                Positioned(
                  top: 0,
                  right: 0,
                  bottom: 0,
                  width: MediaQuery.sizeOf(context).width * 0.62,
                  child: ShaderMask(
                    shaderCallback: (rect) {
                      return const LinearGradient(
                        begin: Alignment.centerRight,
                        end: Alignment.centerLeft,
                        colors: [Colors.black, Colors.transparent],
                        stops: [0.35, 0.95],
                      ).createShader(rect);
                    },
                    blendMode: BlendMode.dstIn,
                    child: ShaderMask(
                      shaderCallback: (rect) {
                        return const LinearGradient(
                          begin: Alignment.topCenter,
                          end: Alignment.bottomCenter,
                          colors: [Colors.black, Colors.transparent],
                          stops: [0.55, 1.0],
                        ).createShader(rect);
                      },
                      blendMode: BlendMode.dstIn,
                      child: Image.asset(
                        'assets/images/beach_login_clean.png',
                        fit: BoxFit.cover,
                        alignment: Alignment.topRight,
                      ),
                    ),
                  ),
                ),

                // Foreground Content inside SafeArea
                SafeArea(
                  bottom: false,
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(20, 10, 20, 28),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        // Back Button
                        GestureDetector(
                          onTap: () {
                            if (Navigator.of(context).canPop()) {
                              Navigator.of(context).pop();
                            } else {
                              Navigator.pushReplacement(
                                context,
                                MaterialPageRoute(
                                  builder: (ctx) => const OnboardingScreen(),
                                ),
                              );
                            }
                          },
                          child: Container(
                            width: 38,
                            height: 38,
                            decoration: BoxDecoration(
                              color: Colors.white,
                              shape: BoxShape.circle,
                              boxShadow: [
                                BoxShadow(
                                  color: Colors.black.withValues(alpha: 0.1),
                                  blurRadius: 8,
                                  offset: const Offset(0, 2),
                                ),
                              ],
                            ),
                            child: const Center(
                              child: Icon(
                                Icons.chevron_left_rounded,
                                color: AppTheme.darkNavy,
                                size: 24,
                              ),
                            ),
                          ),
                        ),
                        const SizedBox(height: 20),

                        // Heading (dynamic based on portal mode)
                        RichText(
                          text: TextSpan(
                            children: [
                              TextSpan(
                                text: _isBuddyPortal ? 'Buddy\n' : 'Explore\n',
                                style: AppTypography.headingLarge(
                                  color: AppTheme.darkNavy,
                                  height: 1.1,
                                ),
                              ),
                              TextSpan(
                                text: _isBuddyPortal ? 'Portal' : 'More Together',
                                style: AppTypography.headingLarge(
                                  color: AppTheme.primaryOrange,
                                  height: 1.1,
                                ),
                              ),
                            ],
                          ),
                        ),
                        const SizedBox(height: 10),

                        // Subtitle
                        ConstrainedBox(
                          // Four lines, so the form stays put when switching.
                          constraints: BoxConstraints(
                            maxWidth: 205,
                            minHeight:
                                MediaQuery.textScalerOf(context).scale(12) *
                                    1.5 *
                                    4,
                          ),
                          child: Text(
                            _isBuddyPortal
                                ? 'Manage trips, connect with travellers and create memorable experiences together.'
                                : 'Discover places, meet local buddies and create unforgettable journeys across amazing destinations.',
                            style: AppTypography.bodySmall(
                              color: AppTheme.darkBlue,
                              height: 1.5,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ],
            ),
            // Keeps the first field clear of the photo.
            const SizedBox(height: 20),

            // Form Content Container
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 20),
              child: Column(
                children: [
                  // Dual Pill Selector: Traveller Login / Buddy Portal
                  if (AppFeatures.buddyPortal) ...[
                    Container(
                      padding: const EdgeInsets.all(4),
                      decoration: BoxDecoration(
                        color: AppTheme.softBorder.withValues(alpha: 0.5),
                        borderRadius: BorderRadius.circular(30),
                      ),
                      child: Row(
                        children: [
                          // Traveller Login
                          Expanded(
                            child: GestureDetector(
                              onTap: _isSigningIn
                                  ? null
                                  : () {
                                      setState(() {
                                        _isBuddyPortal = false;
                                      });
                                    },
                              child: Container(
                                height: 44,
                                decoration: BoxDecoration(
                                  gradient: !_isBuddyPortal
                                      ? AppTheme.primaryGradient
                                      : null,
                                  color: !_isBuddyPortal ? null : Colors.transparent,
                                  borderRadius: BorderRadius.circular(26),
                                  boxShadow: !_isBuddyPortal
                                      ? [
                                          BoxShadow(
                                            color: AppTheme.primaryRed.withValues(alpha: 0.3),
                                            blurRadius: 10,
                                            offset: const Offset(0, 3),
                                          ),
                                        ]
                                      : null,
                                ),
                                padding: const EdgeInsets.symmetric(horizontal: 8),
                                child: FittedBox(
                                  fit: BoxFit.scaleDown,
                                  child: Row(
                                    mainAxisAlignment: MainAxisAlignment.center,
                                    children: [
                                      Icon(
                                        Icons.person_outline_rounded,
                                        size: 18,
                                        color: !_isBuddyPortal
                                            ? Colors.white
                                            : AppTheme.slateText,
                                      ),
                                      const SizedBox(width: 6),
                                      Text(
                                        'Traveller Login',
                                        style: AppTypography.button(
                                          color: !_isBuddyPortal
                                              ? Colors.white
                                              : AppTheme.slateText,
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                              ),
                            ),
                          ),

                          // Buddy Portal
                          Expanded(
                            child: GestureDetector(
                              onTap: _isSigningIn
                                  ? null
                                  : () {
                                      setState(() {
                                        _isBuddyPortal = true;
                                      });
                                    },
                              child: Container(
                                height: 44,
                                decoration: BoxDecoration(
                                  gradient: _isBuddyPortal
                                      ? AppTheme.primaryGradient
                                      : null,
                                  color: _isBuddyPortal ? null : Colors.transparent,
                                  borderRadius: BorderRadius.circular(26),
                                  boxShadow: _isBuddyPortal
                                      ? [
                                          BoxShadow(
                                            color: AppTheme.primaryRed.withValues(alpha: 0.3),
                                            blurRadius: 10,
                                            offset: const Offset(0, 3),
                                          ),
                                        ]
                                      : null,
                                ),
                                padding: const EdgeInsets.symmetric(horizontal: 8),
                                child: FittedBox(
                                  fit: BoxFit.scaleDown,
                                  child: Row(
                                    mainAxisAlignment: MainAxisAlignment.center,
                                    children: [
                                      Icon(
                                        Icons.groups_rounded,
                                        size: 19,
                                        color: _isBuddyPortal
                                            ? Colors.white
                                            : AppTheme.slateText,
                                      ),
                                      const SizedBox(width: 6),
                                      Text(
                                        'Buddy Portal',
                                        style: AppTypography.button(
                                          color: _isBuddyPortal
                                              ? Colors.white
                                              : AppTheme.slateText,
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(height: 16),
                  ],

                  // Input Fields
                  LoginInputField(
                    label: 'Email Address',
                    hint: 'you@example.com',
                    keyboardType: TextInputType.emailAddress,
                    autofillHints: const [AutofillHints.email],
                    controller: _emailController,
                    icon: Icons.mail_outline_rounded,
                  ),
                  const SizedBox(height: 14),

                  LoginInputField(
                    label: 'Password',
                    hint: 'Enter your password',
                    textInputAction: TextInputAction.done,
                    autofillHints: const [AutofillHints.password],
                    onSubmitted: (_) => _signInWithEmailPassword(),
                    controller: _passwordController,
                    icon: Icons.lock_outline_rounded,
                    isPassword: true,
                    obscureText: _obscurePassword,
                    onToggleVisibility: () {
                      setState(() {
                        _obscurePassword = !_obscurePassword;
                      });
                    },
                  ),
                  const SizedBox(height: 16),

                  // Remember Me & Forgot Password
                  Row(
                    mainAxisAlignment: MainAxisAlignment.spaceBetween,
                    children: [
                      Flexible(
                        child: FittedBox(
                        fit: BoxFit.scaleDown,
                        child: GestureDetector(
                          onTap: _isSigningIn
                              ? null
                              : () {
                                  setState(() {
                                    _rememberMe = !_rememberMe;
                                  });
                                },
                          child: Row(
                            children: [
                              Container(
                                width: 20,
                                height: 20,
                                decoration: BoxDecoration(
                                  color: _rememberMe
                                      ? AppTheme.primaryOrange
                                      : Colors.white,
                                  borderRadius: BorderRadius.circular(5),
                                  border: Border.all(
                                    color: _rememberMe
                                        ? AppTheme.primaryOrange
                                        : const Color(0xFFD1D5DB),
                                    width: 1.5,
                                  ),
                                ),
                                child: _rememberMe
                                    ? const Icon(
                                        Icons.check_rounded,
                                        color: Colors.white,
                                        size: 14,
                                      )
                                    : null,
                              ),
                              const SizedBox(width: 8),
                              Text(
                                'Remember Me',
                                style: AppTypography.input(color: AppTheme.darkNavy),
                              ),
                            ],
                          ),
                        ),
                      ),
                      ),
                      const SizedBox(width: 12),
                      Flexible(
                        child: FittedBox(
                        fit: BoxFit.scaleDown,
                        child: GestureDetector(
                          onTap: _showForgotPasswordDialog,
                          child: Row(
                            children: [
                              Text(
                                'Forgot Password?',
                                style: AppTypography.buttonSmall(
                                  color: AppTheme.primaryOrange,
                                ),
                              ),
                              const SizedBox(width: 3),
                              const Icon(
                                Icons.arrow_forward_rounded,
                                size: 13,
                                color: AppTheme.primaryOrange,
                              ),
                            ],
                          ),
                        ),
                      ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 24),

                  // Login CTA Button (Dynamic: Buddy Dashboard or Traveller Setup)
                  GradientButton(
                    text: _isBuddyPortal
                        ? 'Login as Buddy'
                        : 'Login as Traveller',
                    isLoading:
                        _isSigningIn && !_isGoogleSigningIn,
                    onPressed: _isSigningIn
                        ? null
                        : (_isBuddyPortal
                            ? _onLoginPressed
                            : _onTravellerLoginPressed),
                  ),
                  const SizedBox(height: 20),

                  // OR Divider
                  Row(
                    children: [
                      Expanded(
                        child: Container(
                          height: 1,
                          color: const Color(0xFFE5DDD5),
                        ),
                      ),
                      Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 14),
                        child: Text(
                          'OR',
                          style: AppTypography.label(color: AppTheme.lightSlate),
                        ),
                      ),
                      Expanded(
                        child: Container(
                          height: 1,
                          color: const Color(0xFFE5DDD5),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 18),

                  // Continue with Google Button
                  Container(
                    width: double.infinity,
                    height: 52,
                    decoration: BoxDecoration(
                      color: AppTheme.inputBg,
                      borderRadius: BorderRadius.circular(30),
                      border: Border.all(color: AppTheme.softBorder),
                      boxShadow: [
                        BoxShadow(
                          color: const Color(0xFFDC9566).withValues(alpha: 0.08),
                          blurRadius: 8,
                          offset: const Offset(0, 2),
                        ),
                      ],
                    ),
                    child: Material(
                      color: Colors.transparent,
                      child: InkWell(
                        borderRadius: BorderRadius.circular(30),
                        onTap: _isSigningIn ? null : _onGoogleSignInPressed,
                        child: Row(
                          mainAxisAlignment: MainAxisAlignment.center,
                          children: [
                            if (_isGoogleSigningIn)
                              const SizedBox(
                                width: 18,
                                height: 18,
                                child: CircularProgressIndicator(
                                  strokeWidth: 2.2,
                                  color: AppTheme.primaryOrange,
                                ),
                              )
                            else
                              const GoogleLogo(),
                            const SizedBox(width: 10),
                            Text(
                              _isGoogleSigningIn
                                  ? 'Signing in...'
                                  : 'Continue with Google',
                              style: AppTypography.buttonLarge(color: AppTheme.darkNavy),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(height: 24),

                  // Footer: If Traveller mode, show "New Traveller?" & "Contact Support" links + badges
                  // If Buddy mode, show Contact Support (and sign-up when it is enabled)
                  if (!_isBuddyPortal) ...[
                    Row(
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        GestureDetector(
                          onTap: _onNewTravellerPressed,
                          child: Text(
                            'New Traveller?',
                            style: AppTypography.buttonSmall(
                              color: AppTheme.primaryOrange,
                            ),
                          ),
                        ),
                        const SizedBox(width: 16),
                        GestureDetector(
                          onTap: _showContactSupportModal,
                          child: Row(
                            children: [
                              Text(
                                'Contact Support',
                                style: AppTypography.buttonSmall(
                                  color: AppTheme.primaryOrange,
                                ),
                              ),
                              const SizedBox(width: 3),
                              const Icon(
                                Icons.arrow_forward_rounded,
                                size: 13,
                                color: AppTheme.primaryOrange,
                              ),
                            ],
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 18),
                    Container(
                      padding: const EdgeInsets.symmetric(vertical: 12, horizontal: 8),
                      decoration: BoxDecoration(
                        color: AppTheme.offWhite,
                        borderRadius: BorderRadius.circular(18),
                        border: Border.all(color: AppTheme.softBorder),
                      ),
                      child: Row(
                        mainAxisAlignment: MainAxisAlignment.spaceEvenly,
                        children: [
                          _buildFeatureBadge(
                            icon: Icons.shield_outlined,
                            title: 'Safe\nTravel',
                          ),
                          Container(width: 1, height: 28, color: AppTheme.softBorder),
                          _buildFeatureBadge(
                            icon: Icons.people_outline_rounded,
                            title: 'Verified\nBuddies',
                          ),
                          Container(width: 1, height: 28, color: AppTheme.softBorder),
                          _buildFeatureBadge(
                            icon: Icons.explore_outlined,
                            title: 'Better\nJourneys',
                          ),
                        ],
                      ),
                    ),
                  ] else
                    FittedBox(
                      fit: BoxFit.scaleDown,
                      child: Row(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          if (AppFeatures.buddySignUp) ...[
                            GestureDetector(
                              onTap: _onNewToTravelBuddyPressed,
                              child: Text(
                                'New to Travel Buddy?',
                                style: AppTypography.buttonSmall(
                                  color: AppTheme.primaryOrange,
                                ),
                              ),
                            ),
                            const SizedBox(width: 16),
                          ],
                          GestureDetector(
                            onTap: _showContactSupportModal,
                            child: Row(
                              children: [
                                Text(
                                  'Contact Support',
                                  style: AppTypography.buttonSmall(
                                    color: AppTheme.primaryOrange,
                                  ),
                                ),
                                const SizedBox(width: 3),
                                const Icon(
                                  Icons.arrow_forward_rounded,
                                  size: 13,
                                  color: AppTheme.primaryOrange,
                                ),
                              ],
                            ),
                          ),
                        ],
                      ),
                    ),
                  const SizedBox(height: 32),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildFeatureBadge({required IconData icon, required String title}) {
    return Expanded(
      child: FittedBox(
        fit: BoxFit.scaleDown,
        child: Row(
          children: [
            Container(
              width: 32,
              height: 32,
              decoration: const BoxDecoration(
                color: AppTheme.iconBoxBg,
                shape: BoxShape.circle,
              ),
              child: Icon(icon, color: AppTheme.primaryOrange, size: 16),
            ),
            const SizedBox(width: 6),
            Text(
              title,
              style: AppTypography.label(color: AppTheme.darkNavy, height: 1.15),
            ),
          ],
        ),
      ),
    );
  }
}
