import 'package:flutter/material.dart';

import '../../session/landing.dart';
import '../../widgets/form_widgets.dart';
import 'verify_code_screen.dart';
import '../../web/responsive.dart';

/// Sign-in with a code sent to a verified mobile number.
class PhoneLoginScreen extends StatefulWidget {
  const PhoneLoginScreen({super.key, this.preferRole});
  final String? preferRole;

  @override
  State<PhoneLoginScreen> createState() => _PhoneLoginScreenState();
}

class _PhoneLoginScreenState extends State<PhoneLoginScreen> {
  final _phone = TextEditingController();
  String? _error;

  @override
  void dispose() {
    _phone.dispose();
    super.dispose();
  }

  void _next() {
    final phone = toE164(_phone.text);
    if (!RegExp(r'^\+[1-9][0-9]{7,14}$').hasMatch(phone)) {
      setState(() => _error = 'Enter a valid mobile number.');
      return;
    }
    Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => VerifyCodeScreen(
        purpose: 'login_phone',
        destination: phone,
        onDone: (c) => goToLanding(c, preferRole: widget.preferRole),
      ),
    ));
  }

  @override
  Widget build(BuildContext context) {
    WebFrame.use(context, WebPageLayout.card); // sign-in and sign-up: a card on big screens
    return SimplePage(
      title: 'Sign in with your phone',
      subtitle: 'Works for numbers you have confirmed in your account.',
      children: [
        AppField(
          label: 'Mobile number',
          controller: _phone,
          icon: Icons.phone_outlined,
          hint: '98765 43210',
          error: _error,
          keyboardType: TextInputType.phone,
          autofillHints: const [AutofillHints.telephoneNumber],
          onSubmitted: (_) => _next(),
        ),
        const SizedBox(height: 20),
        BusyButton(text: 'Send code', busy: false, onPressed: _next),
      ],
    );
  }
}
