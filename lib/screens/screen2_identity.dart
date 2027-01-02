import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../api/api_error.dart';
import '../api/kyc_api.dart';
import '../session/session.dart';
import '../theme/app_theme.dart';
import '../widgets/app_header.dart';
import '../widgets/form_widgets.dart';
import '../widgets/photo_slot.dart';
import '../widgets/progress_indicator_widget.dart';
import 'screen5_dashboard.dart';
import '../web/responsive.dart';

/// Buddy onboarding, step 3: verify your identity. Aadhaar goes through
/// DigiLocker (no Aadhaar number or image is stored); a passport, voter ID
/// or driving licence is photographed. Both need a selfie, compared with
/// the document photo.
class Screen2IdentityVerification extends StatefulWidget {
  const Screen2IdentityVerification({super.key});

  @override
  State<Screen2IdentityVerification> createState() => _Screen2IdentityVerificationState();
}

class _IdType {
  const _IdType(this.code, this.label, this.needsBack, this.icon);
  final String code;
  final String label;
  final bool needsBack;
  final IconData icon;
}

const _types = [
  _IdType('aadhaar', 'Aadhaar (DigiLocker)', false, Icons.verified_user_outlined),
  _IdType('passport', 'Passport', false, Icons.menu_book_outlined),
  _IdType('voter_id', 'Voter ID', true, Icons.how_to_vote_outlined),
  _IdType('driving_licence', 'Driving Licence', true, Icons.directions_car_outlined),
];

class _Screen2IdentityVerificationState extends State<Screen2IdentityVerification> with WidgetsBindingObserver {
  _IdType _type = _types.first;
  // Aadhaar (DigiLocker) only when the server offers it.
  List<_IdType> _offered = _types;
  final _number = TextEditingController();
  Uint8List? _front, _back, _selfie;
  KycCase? _case;
  bool _loading = true;
  bool _busy = false;
  bool _waitingForDigiLocker = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    WidgetsBinding.instance.addPostFrameCallback((_) => _refresh());
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _number.dispose();
    super.dispose();
  }

  // Back from the DigiLocker browser: look at the result.
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed && _waitingForDigiLocker) _refresh();
  }

  Future<void> _refresh() async {
    try {
      final s = await KycApi(Session.of(context).api).status();
      if (!mounted) return;
      setState(() {
        _case = s.buddyIdentity;
        if (_case != null && !_case!.pending) _waitingForDigiLocker = false;
        _offered = s.digiLocker ? _types : [for (final t in _types) if (t.code != 'aadhaar') t];
        if (!_offered.contains(_type)) _type = _offered.first;
      });
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _submit() async {
    String? problem;
    if (_selfie == null) {
      problem = 'Take a selfie first.';
    } else if (_type.code != 'aadhaar') {
      if (_number.text.trim().length < 5) {
        problem = 'Enter your ${_type.label} number.';
      } else if (_front == null) {
        problem = _type.code == 'passport' ? 'Add a photo of the passport photo page.' : 'Add a photo of the front.';
      } else if (_type.needsBack && _back == null) {
        problem = 'Add a photo of the back.';
      }
    }
    if (problem != null) {
      setState(() => _error = problem);
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    final kyc = KycApi(Session.of(context).api);
    try {
      if (_type.code == 'aadhaar') {
        final url = await kyc.startDigiLocker(_selfie!);
        setState(() => _waitingForDigiLocker = true);
        final ok = await launchUrl(Uri.parse(url), mode: LaunchMode.externalApplication);
        if (!ok) setState(() => _error = 'Could not open DigiLocker. Please try again.');
      } else {
        final c = await kyc.submitDocument(
          idType: _type.code,
          idNumber: _number.text.trim(),
          front: _front!,
          back: _type.needsBack ? _back : null,
          selfie: _selfie!,
        );
        setState(() => _case = c);
      }
    } on ApiException catch (e) {
      setState(() => _error = e.fieldErrors.isEmpty ? e.message : e.fieldErrors.values.first);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  void _toDashboard() {
    Navigator.of(context).pushAndRemoveUntil(
      MaterialPageRoute(builder: (_) => const Screen5BuddyDashboard()),
      (_) => false,
    );
  }

  Widget _card({required List<Widget> children}) => Container(
        margin: const EdgeInsets.symmetric(horizontal: 16),
        padding: const EdgeInsets.all(18),
        decoration: BoxDecoration(
          color: Colors.white,
          borderRadius: BorderRadius.circular(24),
          border: Border.all(color: const Color(0xFFEDE5DC)),
        ),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: children),
      );

  Widget _statusCard(KycCase c) {
    final color = c.approved
        ? AppTheme.successGreen
        : (c.needsNewSubmission ? AppTheme.primaryRed : AppTheme.primaryOrange);
    return _card(children: [
      Row(
        children: [
          Icon(
            c.approved ? Icons.verified_rounded : (c.needsNewSubmission ? Icons.error_outline_rounded : Icons.hourglass_top_rounded),
            color: color,
            size: 30,
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Text(c.statusLabel, style: AppTheme.serif(fontSize: 20, color: color)),
          ),
        ],
      ),
      const SizedBox(height: 10),
      if (c.nextStep.isNotEmpty) Text(c.nextStep, style: AppTheme.sans(fontSize: 13, height: 1.4)),
      if (c.decisionReason.isNotEmpty) ...[
        const SizedBox(height: 8),
        Text('Reviewer: ${c.decisionReason}', style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText)),
      ],
      const SizedBox(height: 16),
      if (c.needsNewSubmission || c.status == 'awaiting_user')
        BusyButton(text: 'Start again', busy: false, onPressed: () => setState(() => _case = null))
      else
        BusyButton(text: 'Go to my dashboard', busy: false, onPressed: _toDashboard),
      if (c.pending)
        Center(child: TextButton(onPressed: _refresh, child: const Text('Check again'))),
    ]);
  }

  @override
  Widget build(BuildContext context) {
    WebFrame.use(context, WebPageLayout.card); // sign-in and sign-up: a card on big screens
    final c = _case;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      body: SafeArea(
        child: SingleChildScrollView(
          physics: const BouncingScrollPhysics(),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              PartnerRegistrationHeader(onBack: () => Navigator.of(context).maybePop()),
              const Padding(
                padding: EdgeInsets.symmetric(horizontal: 16),
                child: RegistrationProgressIndicator(currentStep: 3),
              ),
              const SizedBox(height: 16),
              if (_loading)
                const Center(child: Padding(padding: EdgeInsets.all(32), child: CircularProgressIndicator()))
              else if (c != null && !(_waitingForDigiLocker && c.status == 'awaiting_user'))
                _statusCard(c)
              else if (_waitingForDigiLocker)
                _card(children: [
                  Text('Finish in DigiLocker', style: AppTheme.serif(fontSize: 20)),
                  const SizedBox(height: 8),
                  Text(
                    'Sign in to DigiLocker in the browser and allow TravelBuddy to read your Aadhaar. '
                    'Then come back here.',
                    style: AppTheme.sans(fontSize: 13, height: 1.4),
                  ),
                  const SizedBox(height: 16),
                  BusyButton(text: 'I\'m done, check my status', busy: _busy, onPressed: _refresh),
                  Center(
                    child: TextButton(
                      onPressed: () => setState(() => _waitingForDigiLocker = false),
                      child: const Text('Use another document'),
                    ),
                  ),
                ])
              else
                _card(children: [
                  Text('Verify your identity',
                      style: AppTheme.serif(fontSize: 18, fontWeight: FontWeight.bold, color: AppTheme.darkNavy)),
                  const SizedBox(height: 4),
                  Text(
                    'Travellers only book verified buddies. Your documents are kept privately, '
                    'seen only by our verification team, and deleted 30 days after the decision.',
                    style: AppTheme.sans(fontSize: 11.5, color: AppTheme.slateText, height: 1.35),
                  ),
                  const SizedBox(height: 16),
                  ErrorBanner(_error),
                  Wrap(
                    spacing: 8,
                    runSpacing: 6,
                    children: [
                      for (final t in _offered)
                        ChoiceChip(
                          avatar: Icon(t.icon, size: 16),
                          label: Text(t.label),
                          selected: _type == t,
                          onSelected: (_) => setState(() {
                            _type = t;
                            _front = null;
                            _back = null;
                          }),
                        ),
                    ],
                  ),
                  const SizedBox(height: 16),
                  if (_type.code == 'aadhaar')
                    Text(
                      'You\'ll sign in to DigiLocker, the government\'s document app. We receive your name, '
                      'date of birth and photo from it; your Aadhaar number is never stored.',
                      style: AppTheme.sans(fontSize: 12.5, height: 1.4),
                    )
                  else ...[
                    AppField(
                      label: '${_type.label} number',
                      controller: _number,
                      icon: Icons.badge_outlined,
                    ),
                    const SizedBox(height: 12),
                    Row(
                      children: [
                        Expanded(
                          child: PhotoSlot(
                            label: _type.code == 'passport' ? 'Photo page' : 'Front',
                            bytes: _front,
                            onPicked: (b) => setState(() => _front = b),
                          ),
                        ),
                        if (_type.needsBack) ...[
                          const SizedBox(width: 10),
                          Expanded(
                            child: PhotoSlot(label: 'Back', bytes: _back, onPicked: (b) => setState(() => _back = b)),
                          ),
                        ],
                      ],
                    ),
                  ],
                  const SizedBox(height: 12),
                  PhotoSlot(
                    label: 'Selfie (face the camera, good light)',
                    bytes: _selfie,
                    selfie: true,
                    icon: Icons.face_retouching_natural_outlined,
                    onPicked: (b) => setState(() => _selfie = b),
                  ),
                  const SizedBox(height: 20),
                  BusyButton(
                    text: _type.code == 'aadhaar' ? 'Continue to DigiLocker' : 'Submit for verification',
                    busy: _busy,
                    onPressed: _submit,
                  ),
                  Center(
                    child: TextButton(
                      onPressed: _toDashboard,
                      child: Text('Do this later', style: AppTheme.sans(color: AppTheme.slateText)),
                    ),
                  ),
                ]),
              const SizedBox(height: 32),
            ],
          ),
        ),
      ),
    );
  }
}
