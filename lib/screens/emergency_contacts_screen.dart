import 'package:flutter/material.dart';

import '../api/api_error.dart';
import '../api/profile_api.dart';
import '../session/session.dart';
import '../theme/app_theme.dart';
import '../widgets/form_widgets.dart';

/// Up to five people who get an SMS with your live location when you press SOS.
class EmergencyContactsScreen extends StatefulWidget {
  const EmergencyContactsScreen({super.key});

  @override
  State<EmergencyContactsScreen> createState() => _EmergencyContactsScreenState();
}

class _Contact {
  _Contact(String name, String phone, String relationship)
      : name = TextEditingController(text: name),
        phone = TextEditingController(text: phone),
        relationship = TextEditingController(text: relationship);
  final TextEditingController name;
  final TextEditingController phone;
  final TextEditingController relationship;

  void dispose() {
    name.dispose();
    phone.dispose();
    relationship.dispose();
  }
}

class _EmergencyContactsScreenState extends State<EmergencyContactsScreen> {
  final List<_Contact> _contacts = [];
  bool _loading = true;
  bool _busy = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  @override
  void dispose() {
    for (final c in _contacts) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final items = await ProfileApi(Session.of(context).api).emergencyContacts();
      setState(() {
        for (final i in items) {
          _contacts.add(_Contact(i['name'] as String, i['phone'] as String, i['relationship'] as String? ?? ''));
        }
        if (_contacts.isEmpty) _contacts.add(_Contact('', '', ''));
      });
    } on ApiException catch (e) {
      setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _save() async {
    final items = <Map<String, String>>[];
    for (final c in _contacts) {
      final name = c.name.text.trim();
      final phone = toE164(c.phone.text);
      if (name.isEmpty && c.phone.text.trim().isEmpty) continue;
      if (name.isEmpty || !RegExp(r'^\+[1-9][0-9]{7,14}$').hasMatch(phone)) {
        setState(() => _error = 'Each contact needs a name and a valid mobile number.');
        return;
      }
      items.add({'name': name, 'phone': phone, 'relationship': c.relationship.text.trim()});
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    final navigator = Navigator.of(context);
    final messenger = ScaffoldMessenger.of(context);
    try {
      await ProfileApi(Session.of(context).api).putEmergencyContacts(items);
      navigator.pop();
      messenger.showSnackBar(const SnackBar(content: Text('Emergency contacts saved.')));
    } on ApiException catch (e) {
      setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return SimplePage(
      title: 'Emergency contacts',
      subtitle: 'When you press SOS, these people get an SMS with your live location. Up to five.',
      children: [
        if (_loading) const Center(child: CircularProgressIndicator(color: AppTheme.primaryOrange)),
        ErrorBanner(_error),
        for (var i = 0; i < _contacts.length; i++) ...[
          Row(
            children: [
              Text('Contact ${i + 1}', style: AppTheme.sans(fontWeight: FontWeight.w700)),
              const Spacer(),
              IconButton(
                tooltip: 'Remove',
                icon: const Icon(Icons.close_rounded, size: 20),
                onPressed: () => setState(() => _contacts.removeAt(i).dispose()),
              ),
            ],
          ),
          AppField(label: 'Name', controller: _contacts[i].name, icon: Icons.person_outline_rounded),
          const SizedBox(height: 8),
          AppField(
            label: 'Mobile number',
            controller: _contacts[i].phone,
            icon: Icons.phone_outlined,
            keyboardType: TextInputType.phone,
            hint: '98765 43210',
          ),
          const SizedBox(height: 8),
          AppField(
            label: 'Relationship (optional)',
            controller: _contacts[i].relationship,
            icon: Icons.favorite_outline_rounded,
            hint: 'Mother, friend…',
          ),
          const SizedBox(height: 16),
        ],
        if (!_loading && _contacts.length < 5)
          OutlinedButton.icon(
            onPressed: () => setState(() => _contacts.add(_Contact('', '', ''))),
            icon: const Icon(Icons.add_rounded),
            label: const Text('Add a contact'),
          ),
        const SizedBox(height: 20),
        BusyButton(text: 'Save', busy: _busy, onPressed: _save),
      ],
    );
  }
}
