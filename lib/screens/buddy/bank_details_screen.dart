import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/buddy_api.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/form_widgets.dart';

/// Where earnings are paid. Verified buddies add it once; changing it later
/// goes through support, so the form asks for the number twice.
class BankDetailsScreen extends StatefulWidget {
  const BankDetailsScreen({super.key});
  @override
  State<BankDetailsScreen> createState() => _BankDetailsScreenState();
}

class _BankDetailsScreenState extends State<BankDetailsScreen> {
  final _name = TextEditingController();
  final _account = TextEditingController();
  final _confirm = TextEditingController();
  final _ifsc = TextEditingController();
  bool _agree = false;
  bool _busy = false;
  bool _loading = true;
  String? _error;
  Map<String, String> _fieldErrors = const {};
  PayoutAccount? _existing;

  static final _ifscRe = RegExp(r'^[A-Z]{4}0[A-Z0-9]{6}$');

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      try {
        final a = await BuddyApi(Session.of(context).api).payoutAccount();
        if (mounted) setState(() => _existing = a);
      } on ApiException catch (e) {
        if (mounted) setState(() => _error = e.message);
      } finally {
        if (mounted) setState(() => _loading = false);
      }
    });
  }

  @override
  void dispose() {
    for (final c in [_name, _account, _confirm, _ifsc]) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> _save() async {
    final errors = <String, String>{};
    if (_name.text.trim().length < 3) errors['beneficiaryName'] = 'Enter the name on the account';
    final acct = _account.text.trim();
    if (!RegExp(r'^\d{9,18}$').hasMatch(acct)) errors['accountNumber'] = 'Account numbers are 9 to 18 digits';
    if (_confirm.text.trim() != acct) errors['confirm'] = 'The numbers don\'t match';
    if (!_ifscRe.hasMatch(_ifsc.text.trim().toUpperCase())) errors['ifsc'] = 'Looks like HDFC0001234';
    setState(() {
      _fieldErrors = errors;
      _error = errors.isEmpty && !_agree ? 'Please confirm the account is yours.' : null;
    });
    if (errors.isNotEmpty || !_agree) return;

    setState(() => _busy = true);
    try {
      final a = await BuddyApi(Session.of(context).api).addPayoutAccount(name: _name.text.trim(), accountNumber: acct, ifsc: _ifsc.text.trim());
      setState(() => _existing = a);
      if (mounted) ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('Bank account added')));
    } on ApiException catch (e) {
      setState(() {
        _error = e.message;
        _fieldErrors = e.fieldErrors;
      });
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final a = _existing;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(backgroundColor: AppTheme.creamBg, foregroundColor: AppTheme.darkNavy, title: const Text('Bank details')),
      body: _loading
          ? const Center(child: CircularProgressIndicator())
          : a != null
              ? ListView(padding: const EdgeInsets.all(20), children: [
                  const Icon(Icons.account_balance_rounded, size: 48, color: AppTheme.primaryOrange),
                  const SizedBox(height: 12),
                  Text(a.beneficiaryName, textAlign: TextAlign.center, style: AppTheme.serif(fontSize: 20, fontWeight: FontWeight.bold)),
                  Text('Account ••••${a.accountLast4} · ${a.ifsc}', textAlign: TextAlign.center, style: AppTheme.sans()),
                  Text('Status: ${a.status}', textAlign: TextAlign.center, style: AppTheme.sans(color: AppTheme.slateText)),
                  const SizedBox(height: 20),
                  Text(
                    'To change this account, contact support from the Account screen. We check changes by hand to keep your money safe.',
                    textAlign: TextAlign.center,
                    style: AppTheme.sans(fontSize: 12.5, color: AppTheme.slateText),
                  ),
                ])
              : ListView(
                  padding: const EdgeInsets.all(20),
                  children: [
                    Text(
                      'Your earnings are paid to this account after each trip. Only verified buddies can add one.',
                      style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText),
                    ),
                    const SizedBox(height: 16),
                    ErrorBanner(_error),
                    AppField(label: 'Name on the account', controller: _name, icon: Icons.person_outline, error: _fieldErrors['beneficiaryName']),
                    const SizedBox(height: 12),
                    AppField(
                      label: 'Account number',
                      controller: _account,
                      icon: Icons.numbers_rounded,
                      keyboardType: TextInputType.number,
                      error: _fieldErrors['accountNumber'],
                      maxLength: 18,
                    ),
                    const SizedBox(height: 12),
                    AppField(
                      label: 'Account number again',
                      controller: _confirm,
                      icon: Icons.numbers_rounded,
                      keyboardType: TextInputType.number,
                      error: _fieldErrors['confirm'],
                      maxLength: 18,
                    ),
                    const SizedBox(height: 12),
                    AppField(label: 'IFSC', controller: _ifsc, icon: Icons.account_balance_outlined, error: _fieldErrors['ifsc'], maxLength: 11),
                    CheckboxListTile(
                      contentPadding: EdgeInsets.zero,
                      value: _agree,
                      onChanged: (v) => setState(() => _agree = v ?? false),
                      title: const Text('This account is in my name, and I agree to the payout terms.'),
                    ),
                    const SizedBox(height: 8),
                    BusyButton(text: 'Save bank account', busy: _busy, onPressed: _save),
                  ],
                ),
    );
  }
}

