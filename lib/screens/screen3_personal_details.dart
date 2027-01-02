import 'package:flutter/material.dart';

import '../api/api_error.dart';
import '../api/profile_api.dart';
import '../api/reference.dart';
import '../models/buddy_registration_data.dart';
import '../session/session.dart';
import '../theme/app_theme.dart';
import '../widgets/app_header.dart';
import '../widgets/avatar_picker.dart';
import '../widgets/form_widgets.dart';
import '../widgets/progress_indicator_widget.dart';
import 'auth/verify_code_screen.dart';
import 'screen4_professional_details.dart';
import '../web/responsive.dart';

/// Buddy onboarding, step 2: photo, name, phone, date of birth, gender,
/// languages and hourly rate. Email and password were set at sign-up.
class Screen3PersonalDetails extends StatefulWidget {
  const Screen3PersonalDetails({super.key});

  @override
  State<Screen3PersonalDetails> createState() => _Screen3PersonalDetailsState();
}

class _Screen3PersonalDetailsState extends State<Screen3PersonalDetails> {
  final _name = TextEditingController();
  final _phone = TextEditingController();
  final _rate = TextEditingController();
  DateTime? _dob;
  String _gender = '';
  final Set<String> _languages = {};
  Reference? _ref;
  String? _avatarUrl;
  bool _busy = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  @override
  void dispose() {
    _name.dispose();
    _phone.dispose();
    _rate.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    final session = Session.of(context);
    final data = RegistrationScope.of(context);
    try {
      final ref = await Reference.load(session.api);
      final p = await ProfileApi(session.api).buddy();
      if (!mounted) return;
      final phone = session.user?.phone ?? '';
      setState(() {
        _ref = ref;
        _name.text = session.user?.displayName ?? data.fullName;
        if (phone.startsWith('+91')) _phone.text = phone.substring(3);
        _dob = DateTime.tryParse(p['dateOfBirth'] as String? ?? '') ?? data.dob;
        _gender = (p['gender'] as String?) ?? data.genderCode;
        _languages.addAll(((p['languages'] as List?) ?? const []).cast<String>());
        final rate = (p['hourlyRate'] as Map?)?['amountMinor'] as int?;
        if (rate != null) _rate.text = (rate ~/ 100).toString();
        _avatarUrl = (p['avatar'] as Map?)?['large'] as String?;
      });
    } on ApiException catch (e) {
      setState(() => _error = e.message);
    }
  }

  Future<void> _pickDob() async {
    final now = DateTime.now();
    final picked = await showDatePicker(
      context: context,
      initialDate: _dob ?? DateTime(now.year - 25, now.month, now.day),
      firstDate: DateTime(1940),
      lastDate: DateTime(now.year - 18, now.month, now.day),
      helpText: 'Date of birth (18 or older)',
    );
    if (picked != null) setState(() => _dob = picked);
  }

  Future<void> _continue() async {
    final name = _name.text.trim();
    final phone = toE164(_phone.text);
    final rate = int.tryParse(_rate.text.replaceAll(RegExp(r'[^0-9]'), ''));
    String? problem;
    if (name.isEmpty) {
      problem = 'Please enter your name.';
    } else if (!RegExp(r'^\+[1-9][0-9]{7,14}$').hasMatch(phone)) {
      problem = 'Please enter your mobile number. Travellers and our safety team reach you on it.';
    } else if (_dob == null) {
      problem = 'Please choose your date of birth.';
    } else if (_languages.isEmpty) {
      problem = 'Choose at least one language you can guide in.';
    } else if (rate == null || rate < 50 || rate > 5000) {
      problem = 'Set an hourly rate between ₹50 and ₹5,000.';
    }
    if (problem != null) {
      setState(() => _error = problem);
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    final session = Session.of(context);
    final data = RegistrationScope.of(context);
    final navigator = Navigator.of(context);
    try {
      final api = ProfileApi(session.api);
      if (name != session.user?.displayName) session.setUser(await session.auth.updateMe(displayName: name));
      await api.putBuddyLanguages(_languages.toList());
      await api.putBuddyRate(rate!);
      data
        ..fullName = name
        ..mobileNumber = phone
        ..dob = _dob
        ..genderCode = _gender
        ..dateOfBirth = ProfileApi.isoDate(_dob!);
      void next(BuildContext c) =>
          Navigator.of(c).pushReplacement(MaterialPageRoute(builder: (_) => const Screen4ProfessionalDetails()));
      final user = session.user;
      if (user?.phone != phone || !(user?.phoneVerified ?? false)) {
        navigator.push(MaterialPageRoute(
          builder: (_) => VerifyCodeScreen(purpose: 'verify_phone', destination: phone, onDone: next),
        ));
      } else {
        navigator.push(MaterialPageRoute(builder: (_) => const Screen4ProfessionalDetails()));
      }
    } on ApiException catch (e) {
      setState(() => _error = e.fieldErrors.values.firstOrNull ?? e.message);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Widget _label(String text) => Padding(
        padding: const EdgeInsets.only(top: 16, bottom: 8),
        child: Text(text, style: AppTheme.sans(fontSize: 13, fontWeight: FontWeight.w600)),
      );

  @override
  Widget build(BuildContext context) {
    WebFrame.use(context, WebPageLayout.card); // sign-in and sign-up: a card on big screens
    final ref = _ref;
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
                child: RegistrationProgressIndicator(currentStep: 1),
              ),
              const SizedBox(height: 16),
              Container(
                margin: const EdgeInsets.symmetric(horizontal: 16),
                padding: const EdgeInsets.all(18),
                decoration: BoxDecoration(
                  color: Colors.white,
                  borderRadius: BorderRadius.circular(24),
                  border: Border.all(color: const Color(0xFFEDE5DC)),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('Personal Details',
                        style: AppTheme.serif(fontSize: 18, fontWeight: FontWeight.bold, color: AppTheme.darkNavy)),
                    const SizedBox(height: 2),
                    Text('Travellers see your photo, name, languages and rate.',
                        style: AppTheme.sans(fontSize: 11.5, color: AppTheme.slateText)),
                    const SizedBox(height: 16),
                    Center(child: AvatarPicker(initialUrl: _avatarUrl, onChanged: (u) => _avatarUrl = u)),
                    const SizedBox(height: 16),
                    ErrorBanner(_error),
                    AppField(label: 'Full name', controller: _name, icon: Icons.person_outline_rounded),
                    const SizedBox(height: 12),
                    AppField(
                      label: 'Mobile number',
                      controller: _phone,
                      icon: Icons.phone_outlined,
                      hint: '98765 43210',
                      keyboardType: TextInputType.phone,
                    ),
                    const SizedBox(height: 12),
                    InkWell(
                      onTap: _pickDob,
                      borderRadius: BorderRadius.circular(20),
                      child: InputDecorator(
                        decoration: InputDecoration(
                          labelText: 'Date of birth',
                          prefixIcon: const Icon(Icons.calendar_month_outlined, color: AppTheme.primaryOrange),
                          border: OutlineInputBorder(borderRadius: BorderRadius.circular(20)),
                        ),
                        child: Text(_dob == null ? 'Choose a date' : '${_dob!.day}/${_dob!.month}/${_dob!.year}'),
                      ),
                    ),
                    _label('Gender'),
                    Wrap(
                      spacing: 8,
                      children: [
                        for (final g in const [('male', 'Male'), ('female', 'Female'), ('other', 'Other')])
                          ChoiceChip(
                            label: Text(g.$2),
                            selected: _gender == g.$1,
                            onSelected: (_) => setState(() => _gender = g.$1),
                          ),
                      ],
                    ),
                    _label('Languages you can guide in'),
                    if (ref == null)
                      const LinearProgressIndicator(color: AppTheme.primaryOrange)
                    else
                      Wrap(
                        spacing: 8,
                        runSpacing: 4,
                        children: [
                          for (final l in ref.list('languages'))
                            FilterChip(
                              label: Text(l.label),
                              selected: _languages.contains(l.code),
                              onSelected: (on) => setState(() => on ? _languages.add(l.code) : _languages.remove(l.code)),
                            ),
                        ],
                      ),
                    _label('Hourly rate'),
                    AppField(
                      label: 'Rupees per hour (₹50 to ₹5,000)',
                      controller: _rate,
                      icon: Icons.currency_rupee_rounded,
                      keyboardType: TextInputType.number,
                      hint: '250',
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 24),
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 16),
                child: BusyButton(text: 'Continue', busy: _busy, onPressed: _continue),
              ),
              const SizedBox(height: 32),
            ],
          ),
        ),
      ),
    );
  }
}
