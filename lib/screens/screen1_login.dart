import 'package:flutter/material.dart';
import '../api/api_error.dart';
import '../models/buddy_registration_data.dart';
import '../session/landing.dart';
import '../session/session.dart';
import '../theme/app_theme.dart';
import '../widgets/form_widgets.dart';
import 'auth/forgot_password_screen.dart';
import 'auth/phone_login_screen.dart';
import 'auth/sign_up_screen.dart';
import 'screen0_onboarding.dart';
import '../web/responsive.dart';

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
  bool _isBuddyPortal = false;
  bool _busy = false;
  String? _error;
  Map<String, String> _fieldErrors = {};

  @override
  void initState() {
    super.initState();
    _isBuddyPortal = widget.isBuddyPortal ?? false;
    _emailController = TextEditingController();
    _passwordController = TextEditingController();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final data = RegistrationScope.of(context);
    if (_emailController.text.isEmpty) _emailController.text = data.loginEmail;
    _error ??= Session.of(context).signedOutReason;
    if (widget.isBuddyPortal != null) {
      _isBuddyPortal = widget.isBuddyPortal!;
    } else {
      _isBuddyPortal = data.isBuddyPortalActive;
    }
  }

  @override
  void dispose() {
    _emailController.dispose();
    _passwordController.dispose();
    super.dispose();
  }

  String get _portalRole => _isBuddyPortal ? 'buddy' : 'traveller';

  /// Signs in with email and password, then opens the right screen for the
  /// account (onboarding if the profile isn't set up yet).
  Future<void> _login() async {
    final email = _emailController.text.trim();
    final errors = <String, String>{
      if (!looksLikeEmail(email)) 'email': 'Enter the email address you signed up with.',
      if (_passwordController.text.isEmpty) 'password': 'Enter your password.',
    };
    setState(() {
      _fieldErrors = errors;
      _error = null;
    });
    if (errors.isNotEmpty) return;
    setState(() => _busy = true);
    final session = Session.of(context);
    RegistrationScope.of(context)
      ..loginEmail = email
      ..isBuddyPortalActive = _isBuddyPortal;
    try {
      final auth = await session.auth.login(email, _passwordController.text);
      await session.signIn(auth);
      if (!mounted) return;
      if (!auth.user.roles.contains(_portalRole) && !await _offerRole()) return;
      if (!mounted) return;
      await goToLanding(context, preferRole: _portalRole);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  /// The account doesn't have the role of the portal chosen: offer to add
  /// it (a traveller can also become a buddy, and the other way round).
  /// Returns false when the user stays on the login screen.
  Future<bool> _offerRole() async {
    final session = Session.of(context);
    final role = _portalRole;
    final add = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(role == 'buddy' ? 'Become a local buddy?' : 'Travel with TravelBuddy?'),
        content: Text(role == 'buddy'
            ? 'This account is a traveller account. You can also guide travellers with it after verifying your identity.'
            : 'This account is a buddy account. You can also use it to book buddies on your own trips.'),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Not now')),
          TextButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('Add')),
        ],
      ),
    );
    if (add != true) {
      // Continue with the role the account already has.
      setState(() => _isBuddyPortal = !_isBuddyPortal);
      return true;
    }
    final user = await session.auth.addRole(role);
    session.setUser(user);
    await session.api.refresh(); // the new access token carries the role
    return true;
  }

  void _onNewTravellerPressed() {
    Navigator.of(context).push(MaterialPageRoute(builder: (_) => const SignUpScreen(role: 'traveller')));
  }

  void _onNewToTravelBuddyPressed() {
    Navigator.of(context).push(MaterialPageRoute(builder: (_) => const SignUpScreen(role: 'buddy')));
  }

  void _showForgotPasswordDialog() {
    Navigator.of(context).push(
      MaterialPageRoute(builder: (_) => ForgotPasswordScreen(initial: _emailController.text.trim())),
    );
  }

  void _openPhoneLogin() {
    Navigator.of(context).push(MaterialPageRoute(builder: (_) => PhoneLoginScreen(preferRole: _portalRole)));
  }

  // Google sign-in needs OAuth client IDs from Google Cloud (Android,
  // iOS, web) and the google_sign_in plugin; until they are set up the
  // button explains that.
  void _showGoogleSignInModal() {
    showDialog(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Google sign-in'),
        content: const Text('Google sign-in isn\'t switched on yet. Please sign in with your email or phone for now.'),
        actions: [TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('OK'))],
      ),
    );
  }

  // Contact Support Modal
  void _showContactSupportModal() {
    showAppSheet(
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
                  style: AppTheme.serif(fontSize: 18, fontWeight: FontWeight.bold),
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
              style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText),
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
              title: Text('Partner Helpline', style: AppTheme.sans(fontSize: 14, fontWeight: FontWeight.bold)),
              subtitle: Text('+91 1800-BUDDY-HELP (Toll Free)', style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
              onTap: () {
                Navigator.pop(ctx);
                ScaffoldMessenger.of(context).showSnackBar(
                  SnackBar(
                    content: Text('Calling +91 1800-BUDDY-HELP...', style: AppTheme.sans(color: Colors.white)),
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
              title: Text('Email Support', style: AppTheme.sans(fontSize: 14, fontWeight: FontWeight.bold)),
              subtitle: Text('support@travelbuddy.com', style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
              onTap: () {
                Navigator.pop(ctx);
                ScaffoldMessenger.of(context).showSnackBar(
                  SnackBar(
                    content: Text('Opening mail client to support@travelbuddy.com', style: AppTheme.sans(color: Colors.white)),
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
              title: Text('Live Buddy Chat', style: AppTheme.sans(fontSize: 14, fontWeight: FontWeight.bold)),
              subtitle: Text('Instant replies within 2 mins', style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
              onTap: () {
                Navigator.pop(ctx);
                ScaffoldMessenger.of(context).showSnackBar(
                  SnackBar(
                    content: Text('Connecting to Travel Buddy Live Agent...', style: AppTheme.sans(color: Colors.white)),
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
    WebFrame.use(context, WebPageLayout.card); // sign-in and sign-up: a card on big screens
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
                  width: 235,
                  height: 290,
                  child: ShaderMask(
                    shaderCallback: (rect) {
                      return const LinearGradient(
                        begin: Alignment.centerRight,
                        end: Alignment.centerLeft,
                        colors: [Colors.black, Colors.transparent],
                        stops: [0.55, 1.0],
                      ).createShader(rect);
                    },
                    blendMode: BlendMode.dstIn,
                    child: ShaderMask(
                      shaderCallback: (rect) {
                        return const LinearGradient(
                          begin: Alignment.topCenter,
                          end: Alignment.bottomCenter,
                          colors: [Colors.black, Colors.transparent],
                          stops: [0.70, 1.0],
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
                    padding: const EdgeInsets.fromLTRB(20, 10, 20, 16),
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
                                style: AppTheme.serif(
                                  fontSize: 34,
                                  fontWeight: FontWeight.bold,
                                  color: AppTheme.darkNavy,
                                  height: 1.1,
                                ),
                              ),
                              TextSpan(
                                text: _isBuddyPortal ? 'Portal' : 'More Together',
                                style: AppTheme.serif(
                                  fontSize: 34,
                                  fontWeight: FontWeight.bold,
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
                          constraints: BoxConstraints(maxWidth: _isBuddyPortal ? 200 : 260),
                          child: Text(
                            _isBuddyPortal
                                ? 'Manage trips, connect with travellers and create memorable experiences together.'
                                : 'Discover places, meet local buddies and create unforgettable journeys across amazing destinations.',
                            style: AppTheme.sans(
                              fontSize: 12.5,
                              color: AppTheme.slateText,
                              height: 1.35,
                            ),
                          ),
                        ),
                        const SizedBox(height: 20),
                      ],
                    ),
                  ),
                ),
              ],
            ),

            // Form Content Container
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 20),
              child: Column(
                children: [
                  // Dual Pill Selector: Traveller Login / Buddy Portal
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
                            onTap: () {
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
                                    style: AppTheme.sans(
                                      fontSize: 13,
                                      fontWeight: FontWeight.w600,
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

                        // Buddy Portal
                        Expanded(
                          child: GestureDetector(
                            onTap: () {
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
                                    style: AppTheme.sans(
                                      fontSize: 13,
                                      fontWeight: FontWeight.w600,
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
                      ],
                    ),
                  ),
                  const SizedBox(height: 16),

                  // Input Fields
                  ErrorBanner(_error),
                  AppField(
                    label: 'Email Address',
                    controller: _emailController,
                    icon: Icons.mail_outline_rounded,
                    error: _fieldErrors['email'],
                    keyboardType: TextInputType.emailAddress,
                    autofillHints: const [AutofillHints.email],
                    textInputAction: TextInputAction.next,
                  ),
                  const SizedBox(height: 12),

                  AppField(
                    label: 'Password',
                    controller: _passwordController,
                    icon: Icons.lock_outline_rounded,
                    error: _fieldErrors['password'],
                    obscure: _obscurePassword,
                    onToggleObscure: () {
                      setState(() {
                        _obscurePassword = !_obscurePassword;
                      });
                    },
                    autofillHints: const [AutofillHints.password],
                    textInputAction: TextInputAction.done,
                    onSubmitted: (_) => _login(),
                  ),
                  const SizedBox(height: 14),

                  // Remember Me & Forgot Password
                  Row(
                    mainAxisAlignment: MainAxisAlignment.spaceBetween,
                    children: [
                      GestureDetector(
                        onTap: _openPhoneLogin,
                        child: Row(
                          children: [
                            const Icon(Icons.sms_outlined, size: 15, color: AppTheme.primaryOrange),
                            const SizedBox(width: 6),
                            Text(
                              'Sign in with a code',
                              style: AppTheme.sans(
                                fontSize: 12.5,
                                fontWeight: FontWeight.w600,
                                color: AppTheme.primaryOrange,
                              ),
                            ),
                          ],
                        ),
                      ),
                      GestureDetector(
                        onTap: _showForgotPasswordDialog,
                        child: Row(
                          children: [
                            Text(
                              'Forgot Password?',
                              style: AppTheme.sans(
                                fontSize: 12.5,
                                fontWeight: FontWeight.w600,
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
                  const SizedBox(height: 20),

                  // Login CTA Button (Dynamic: Buddy Dashboard or Traveller Setup)
                  BusyButton(
                    text: _isBuddyPortal ? 'Login as Buddy' : 'Login as Traveller',
                    busy: _busy,
                    onPressed: _login,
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
                          style: AppTheme.sans(
                            fontSize: 12,
                            fontWeight: FontWeight.w600,
                            color: AppTheme.lightSlate,
                          ),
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
                        onTap: _showGoogleSignInModal,
                        child: Row(
                          mainAxisAlignment: MainAxisAlignment.center,
                          children: [
                            Image.asset(
                              'assets/images/google_icon.png',
                              width: 20,
                              height: 20,
                            ),
                            const SizedBox(width: 10),
                            Text(
                              'Continue with Google',
                              style: AppTheme.sans(
                                fontSize: 14,
                                fontWeight: FontWeight.w600,
                                color: AppTheme.darkNavy,
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(height: 24),

                  // Footer: If Traveller mode, show "New Traveller?" & "Contact Support" links + badges
                  // If Buddy mode, show New to Travel Buddy? / Contact Support
                  if (!_isBuddyPortal) ...[
                    Row(
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        GestureDetector(
                          onTap: _onNewTravellerPressed,
                          child: Text(
                            'New Traveller?',
                            style: AppTheme.sans(
                              fontSize: 12.5,
                              fontWeight: FontWeight.w600,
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
                                style: AppTheme.sans(
                                  fontSize: 12.5,
                                  fontWeight: FontWeight.w600,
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
                    Row(
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        GestureDetector(
                          onTap: _onNewToTravelBuddyPressed,
                          child: Text(
                            'New to Travel Buddy?',
                            style: AppTheme.sans(
                              fontSize: 12.5,
                              fontWeight: FontWeight.w600,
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
                                style: AppTheme.sans(
                                  fontSize: 12.5,
                                  fontWeight: FontWeight.w600,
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
    return Row(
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
          style: AppTheme.sans(
            fontSize: 10.5,
            fontWeight: FontWeight.w700,
            color: AppTheme.darkNavy,
            height: 1.15,
          ),
        ),
      ],
    );
  }
}
