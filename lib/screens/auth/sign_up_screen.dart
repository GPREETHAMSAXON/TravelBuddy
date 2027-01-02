import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/config.dart';
import '../../session/landing.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/form_widgets.dart';
import 'verify_code_screen.dart';
import '../../web/responsive.dart';

/// Creates an account, then confirms the email (and the phone, if given)
/// and continues to onboarding.
class SignUpScreen extends StatefulWidget {
  const SignUpScreen({super.key, this.role = 'traveller'});

  /// traveller | buddy
  final String role;

  @override
  State<SignUpScreen> createState() => _SignUpScreenState();
}

class _SignUpScreenState extends State<SignUpScreen> {
  final _name = TextEditingController();
  final _email = TextEditingController();
  final _phone = TextEditingController();
  final _password = TextEditingController();
  late String _role = widget.role;
  bool _obscure = true;
  bool _terms = false;
  bool _adult = false;
  bool _busy = false;
  String? _error;
  Map<String, String> _fieldErrors = {};

  @override
  void dispose() {
    for (final c in [_name, _email, _phone, _password]) {
      c.dispose();
    }
    super.dispose();
  }

  Map<String, String> _validate() {
    final e = <String, String>{};
    if (_name.text.trim().isEmpty) e['displayName'] = 'Enter your name.';
    if (!looksLikeEmail(_email.text)) e['email'] = 'Enter a valid email address.';
    final phone = toE164(_phone.text);
    if (_phone.text.trim().isNotEmpty && !RegExp(r'^\+[1-9][0-9]{7,14}$').hasMatch(phone)) {
      e['phone'] = 'Enter a valid mobile number.';
    }
    if (_password.text.length < 8) e['password'] = 'Use at least 8 characters.';
    return e;
  }

  Future<void> _submit() async {
    final errors = _validate();
    setState(() {
      _fieldErrors = errors;
      _error = null;
    });
    if (errors.isNotEmpty) return;
    if (!_terms || !_adult) {
      setState(() => _error = 'Please confirm you are 18 or older and accept the Terms and the Privacy policy.');
      return;
    }
    setState(() => _busy = true);
    final session = Session.of(context);
    final phone = toE164(_phone.text);
    try {
      final auth = await session.auth.register(
        displayName: _name.text.trim(),
        email: _email.text.trim(),
        password: _password.text,
        role: _role,
        phone: phone.isEmpty ? null : phone,
      );
      await session.signIn(auth);
      if (!mounted) return;
      _confirmEmail(phone);
    } on ApiException catch (e) {
      setState(() {
        _error = e.fieldErrors.isEmpty ? e.message : null;
        _fieldErrors = e.fieldErrors;
      });
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  void _confirmEmail(String phone) {
    void next(BuildContext ctx) {
      if (phone.isEmpty) {
        goToLanding(ctx, preferRole: _role);
      } else {
        Navigator.of(ctx).pushReplacement(MaterialPageRoute(
          builder: (_) => VerifyCodeScreen(
            purpose: 'verify_phone',
            destination: phone,
            onDone: (c) => goToLanding(c, preferRole: _role),
            onSkip: (c) => goToLanding(c, preferRole: _role),
          ),
        ));
      }
    }

    Navigator.of(context).pushAndRemoveUntil(
      MaterialPageRoute(
        builder: (_) => VerifyCodeScreen(purpose: 'verify_email', onDone: next, onSkip: next),
      ),
      (_) => false,
    );
  }

  Widget _checkbox(bool value, ValueChanged<bool> onChanged, Widget label) {
    return InkWell(
      onTap: () => onChanged(!value),
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 6),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Checkbox(
              value: value,
              onChanged: (v) => onChanged(v ?? false),
              activeColor: AppTheme.primaryOrange,
              visualDensity: VisualDensity.compact,
            ),
            const SizedBox(width: 4),
            Expanded(child: Padding(padding: const EdgeInsets.only(top: 10), child: label)),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    WebFrame.use(context, WebPageLayout.card); // sign-in and sign-up: a card on big screens
    return SimplePage(
      title: 'Create your account',
      subtitle: 'You can add your profile details next.',
      children: [
        SegmentedButton<String>(
          segments: const [
            ButtonSegment(value: 'traveller', label: Text('Traveller'), icon: Icon(Icons.person_outline_rounded)),
            ButtonSegment(value: 'buddy', label: Text('Local buddy'), icon: Icon(Icons.groups_rounded)),
          ],
          selected: {_role},
          onSelectionChanged: (s) => setState(() => _role = s.first),
        ),
        const SizedBox(height: 16),
        ErrorBanner(_error),
        AppField(
          label: 'Full name',
          controller: _name,
          icon: Icons.badge_outlined,
          error: _fieldErrors['displayName'],
          autofillHints: const [AutofillHints.name],
          textInputAction: TextInputAction.next,
        ),
        const SizedBox(height: 12),
        AppField(
          label: 'Email address',
          controller: _email,
          icon: Icons.mail_outline_rounded,
          error: _fieldErrors['email'],
          keyboardType: TextInputType.emailAddress,
          autofillHints: const [AutofillHints.email],
          textInputAction: TextInputAction.next,
        ),
        const SizedBox(height: 12),
        AppField(
          label: 'Mobile number (optional)',
          controller: _phone,
          icon: Icons.phone_outlined,
          hint: '98765 43210',
          error: _fieldErrors['phone'],
          keyboardType: TextInputType.phone,
          autofillHints: const [AutofillHints.telephoneNumber],
          textInputAction: TextInputAction.next,
        ),
        const SizedBox(height: 12),
        AppField(
          label: 'Password (8 or more characters)',
          controller: _password,
          icon: Icons.lock_outline_rounded,
          error: _fieldErrors['password'],
          obscure: _obscure,
          onToggleObscure: () => setState(() => _obscure = !_obscure),
          autofillHints: const [AutofillHints.newPassword],
          textInputAction: TextInputAction.done,
        ),
        const SizedBox(height: 8),
        _checkbox(_adult, (v) => setState(() => _adult = v),
            Text('I am 18 or older.', style: AppTheme.sans(fontSize: 13))),
        _checkbox(
          _terms,
          (v) => setState(() => _terms = v),
          Text(
            'I accept the Terms of Service (version ${AppConfig.termsVersion}) and the Privacy policy '
            '(version ${AppConfig.privacyVersion}).',
            style: AppTheme.sans(fontSize: 13, height: 1.35),
          ),
        ),
        const SizedBox(height: 16),
        BusyButton(text: 'Create account', busy: _busy, onPressed: _submit),
        const SizedBox(height: 12),
        Center(
          child: TextButton(
            onPressed: () => Navigator.of(context).pop(),
            child: const Text('I already have an account'),
          ),
        ),
      ],
    );
  }
}
