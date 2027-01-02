import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../models/buddy_account.dart';
import '../services/buddy_service.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import '../widgets/gradient_button.dart';
import '../widgets/photo_source.dart';
import 'buddy_home.dart';
import 'selfie_camera_screen.dart';

const _idTypes = ['Aadhaar Card', 'Passport', 'Voter ID', 'Driving License'];

/// Where a buddy sends photos of a government ID and a selfie, for the team to
/// check. The photos are never kept on the phone.
class Screen2IdentityVerification extends StatefulWidget {
  const Screen2IdentityVerification({
    super.key,
    required this.account,
    this.firstTime = false,
  });

  final BuddyAccount account;

  /// The portal stays closed until the photos are sent.
  final bool firstTime;

  @override
  State<Screen2IdentityVerification> createState() =>
      _Screen2IdentityVerificationState();
}

class _Screen2IdentityVerificationState
    extends State<Screen2IdentityVerification> {
  late String _idType = _idTypes.contains(widget.account.idType)
      ? widget.account.idType
      : _idTypes.first;
  Uint8List? _front;
  Uint8List? _back;
  Uint8List? _selfie;
  bool _picking = false;
  bool _sending = false;

  /// Not every passport has an address on its last page.
  bool get _needsBack => _idType != 'Passport';

  Future<Uint8List?> _pickDocument(String title) async {
    if (_picking) return null;
    _picking = true;
    try {
      return await pickPhoto(
        context,
        title: title,
        hint: 'Make sure all the text can be read.',
        onProblem: _say,
      );
    } finally {
      _picking = false;
    }
  }

  Future<void> _addFront() async {
    final photo = await _pickDocument('Front of your ID');
    if (photo != null && mounted) setState(() => _front = photo);
  }

  Future<void> _addBack() async {
    final photo = await _pickDocument('Back of your ID');
    if (photo != null && mounted) setState(() => _back = photo);
  }

  Future<void> _takeSelfie() async {
    final photo = await Navigator.of(context).push<Uint8List>(
      MaterialPageRoute(builder: (_) => const SelfieCameraScreen()),
    );
    if (photo != null && mounted) setState(() => _selfie = photo);
  }

  void _changeType(String type) {
    if (type == _idType) return;
    setState(() {
      _idType = type;
      // These showed another document.
      _front = null;
      _back = null;
    });
  }

  Future<void> _send() async {
    final front = _front, selfie = _selfie;
    if (front == null) return _say('Add a photo of the front of your ID.');
    if (_needsBack && _back == null) {
      return _say('Add a photo of the back of your ID.');
    }
    if (selfie == null) return _say('Take a selfie.');
    setState(() => _sending = true);
    try {
      await BuddyService.instance.sendIdentity(
        idType: _idType,
        front: front,
        back: _back,
        selfie: selfie,
      );
      // The first time, the dashboard replaces this screen on its own.
      if (!mounted || widget.firstTime) return;
      _say('Your photos have been sent.');
      Navigator.of(context).pop();
    } catch (error) {
      debugPrint('Identity photos were not sent: $error');
      if (!mounted) return;
      setState(() => _sending = false);
      _say(BuddyService.messageFor(error) ??
          'Your photos were not sent. Check your internet connection and '
              'try again.');
    }
  }

  void _say(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(
        SnackBar(
          content: Text(
            message,
            style: AppTypography.notification(color: Colors.white),
          ),
          backgroundColor: AppTheme.darkNavy,
          behavior: SnackBarBehavior.floating,
          // Above the send button.
          margin: const EdgeInsets.fromLTRB(16, 0, 16, 84),
        ),
      );
  }

  @override
  Widget build(BuildContext context) {
    return PopScope(
      canPop: !_sending,
      child: Scaffold(
        backgroundColor: AppTheme.creamBg,
        appBar: AppBar(
          backgroundColor: AppTheme.creamBg,
          surfaceTintColor: Colors.transparent,
          foregroundColor: AppTheme.darkNavy,
          automaticallyImplyLeading: !widget.firstTime,
          title: Text(
            'Identity Verification',
            style: AppTypography.sectionTitle(),
          ),
          actions: [
            if (widget.firstTime)
              TextButton(
                onPressed: _sending ? null : () => signOutBuddy(context),
                child: Text(
                  'Sign Out',
                  style: AppTypography.buttonSmall(color: AppTheme.slateText),
                ),
              ),
          ],
        ),
        body: SafeArea(
          child: Column(
            children: [
              Expanded(
                child: AbsorbPointer(
                  absorbing: _sending,
                  child: SingleChildScrollView(
                    padding: const EdgeInsets.fromLTRB(20, 4, 20, 24),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Text(
                          'Help us check that you are a genuine local buddy. '
                          'Only our team sees these photos, never travellers.',
                          style: AppTypography.bodySmall(
                            color: AppTheme.slateText,
                          ),
                        ),
                        _heading('Government ID Proof'),
                        for (final type in _idTypes) _typeOption(type),
                        if (_idType == 'Aadhaar Card')
                          Padding(
                            padding: const EdgeInsets.only(top: 4),
                            child: Text(
                              'You can use a masked Aadhaar, which hides the '
                              'first 8 digits.',
                              style: AppTypography.caption(
                                color: AppTheme.slateText,
                              ),
                            ),
                          ),
                        _heading('ID Photos'),
                        Row(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Expanded(
                              child: _PhotoBox(
                                label: 'Front Side',
                                icon: Icons.badge_outlined,
                                photo: _front,
                                onTap: _addFront,
                                onRemove: () => setState(() => _front = null),
                              ),
                            ),
                            const SizedBox(width: 12),
                            Expanded(
                              child: _PhotoBox(
                                label: _needsBack
                                    ? 'Back Side'
                                    : 'Back Side (optional)',
                                icon: Icons.credit_card_rounded,
                                photo: _back,
                                onTap: _addBack,
                                onRemove: () => setState(() => _back = null),
                              ),
                            ),
                          ],
                        ),
                        _heading('Selfie'),
                        _PhotoBox(
                          label: 'Take a Selfie',
                          icon: Icons.photo_camera_front_outlined,
                          height: 180,
                          contain: true,
                          photo: _selfie,
                          onTap: _takeSelfie,
                          onRemove: () => setState(() => _selfie = null),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
              Padding(
                padding: const EdgeInsets.fromLTRB(20, 8, 20, 16),
                child: GradientButton(
                  text: _sending ? 'Sending...' : 'Send for Review',
                  isLoading: _sending,
                  onPressed: _send,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _heading(String text) => Padding(
        padding: const EdgeInsets.only(top: 24, bottom: 10),
        child: Text(text, style: AppTypography.sectionTitle()),
      );

  Widget _typeOption(String type) {
    final selected = type == _idType;
    return Semantics(
      button: true,
      selected: selected,
      child: InkWell(
        borderRadius: BorderRadius.circular(12),
        onTap: () => _changeType(type),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 9),
          child: Row(
            children: [
              Icon(
                selected
                    ? Icons.check_circle_rounded
                    : Icons.radio_button_off_rounded,
                color: selected ? AppTheme.primaryOrange : AppTheme.lightSlate,
                size: 22,
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Text(
                  type,
                  style: AppTypography.input(color: AppTheme.darkNavy),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Shows the photo that was added, or invites the buddy to add one.
class _PhotoBox extends StatelessWidget {
  const _PhotoBox({
    required this.label,
    required this.icon,
    required this.photo,
    required this.onTap,
    required this.onRemove,
    this.height = 118,
    this.contain = false,
  });

  final String label;
  final IconData icon;
  final Uint8List? photo;
  final VoidCallback onTap;
  final VoidCallback onRemove;
  final double height;

  /// Shows the whole photo instead of filling the box.
  final bool contain;

  @override
  Widget build(BuildContext context) {
    final photo = this.photo;
    return Stack(
      children: [
        Semantics(
          button: true,
          label: photo == null ? null : 'Change photo: $label',
          child: GestureDetector(
            onTap: onTap,
            child: Container(
              width: double.infinity,
              constraints: BoxConstraints(
                minHeight: height,
                maxHeight: photo == null ? double.infinity : height,
              ),
              clipBehavior: Clip.antiAlias,
              padding: photo == null ? const EdgeInsets.all(12) : null,
              decoration: BoxDecoration(
                color: AppTheme.inputBg,
                borderRadius: BorderRadius.circular(18),
                border: Border.all(
                  color:
                      photo == null ? AppTheme.softBorder : AppTheme.primaryOrange,
                  width: 1.2,
                ),
              ),
              child: photo != null
                  ? Image.memory(
                      photo,
                      height: height,
                      fit: contain ? BoxFit.contain : BoxFit.cover,
                      cacheHeight: (height * 3).round(),
                      gaplessPlayback: true,
                    )
                  : Column(
                      mainAxisSize: MainAxisSize.min,
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        Container(
                          width: 42,
                          height: 42,
                          decoration: BoxDecoration(
                            color: AppTheme.iconBoxBg,
                            borderRadius: BorderRadius.circular(13),
                          ),
                          child: Icon(icon, color: AppTheme.iconOrange, size: 22),
                        ),
                        const SizedBox(height: 8),
                        Text(
                          label,
                          textAlign: TextAlign.center,
                          style: AppTypography.label(color: AppTheme.darkNavy),
                        ),
                      ],
                    ),
            ),
          ),
        ),
        if (photo != null)
          Positioned(
            top: 0,
            right: 0,
            child: IconButton(
              tooltip: 'Remove photo: $label',
              onPressed: onRemove,
              icon: Container(
                padding: const EdgeInsets.all(4),
                decoration: const BoxDecoration(
                  color: Colors.white,
                  shape: BoxShape.circle,
                ),
                child: const Icon(
                  Icons.close_rounded,
                  size: 16,
                  color: AppTheme.darkNavy,
                ),
              ),
            ),
          ),
      ],
    );
  }
}
