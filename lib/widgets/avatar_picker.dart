import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import '../api/api_error.dart';
import '../api/profile_api.dart';
import '../session/session.dart';
import '../theme/app_theme.dart';

/// A round profile photo with a camera button. Picking a photo uploads it
/// straight away; the server crops it and strips location data.
class AvatarPicker extends StatefulWidget {
  const AvatarPicker({super.key, this.initialUrl, this.radius = 44, this.onChanged});

  final String? initialUrl;
  final double radius;
  final ValueChanged<String>? onChanged;

  @override
  State<AvatarPicker> createState() => _AvatarPickerState();
}

class _AvatarPickerState extends State<AvatarPicker> {
  late String? _url = widget.initialUrl;
  bool _busy = false;

  @override
  void didUpdateWidget(AvatarPicker old) {
    super.didUpdateWidget(old);
    if (old.initialUrl != widget.initialUrl && widget.initialUrl != null) _url = widget.initialUrl;
  }

  Future<void> _pick() async {
    final source = await showModalBottomSheet<ImageSource>(
      context: context,
      builder: (ctx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              leading: const Icon(Icons.photo_camera_outlined),
              title: const Text('Take a photo'),
              onTap: () => Navigator.pop(ctx, ImageSource.camera),
            ),
            ListTile(
              leading: const Icon(Icons.photo_library_outlined),
              title: const Text('Choose from gallery'),
              onTap: () => Navigator.pop(ctx, ImageSource.gallery),
            ),
          ],
        ),
      ),
    );
    if (source == null || !mounted) return;
    final session = Session.of(context);
    final messenger = ScaffoldMessenger.of(context);
    final file = await ImagePicker().pickImage(source: source, maxWidth: 1600, maxHeight: 1600, imageQuality: 85);
    if (file == null) return;
    setState(() => _busy = true);
    try {
      final avatar = await ProfileApi(session.api).setAvatar(await file.readAsBytes());
      final url = avatar['large'] as String?;
      if (mounted && url != null) {
        setState(() => _url = url);
        widget.onChanged?.call(url);
      }
    } on ApiException catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(e.message)));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final r = widget.radius;
    return GestureDetector(
      onTap: _busy ? null : _pick,
      child: Stack(
        children: [
          CircleAvatar(
            radius: r,
            backgroundColor: AppTheme.iconBoxBg,
            backgroundImage: _url == null ? null : NetworkImage(_url!),
            child: _busy
                ? const CircularProgressIndicator(color: AppTheme.primaryOrange)
                : (_url == null ? Icon(Icons.person_outline_rounded, size: r, color: AppTheme.primaryOrange) : null),
          ),
          Positioned(
            right: 0,
            bottom: 0,
            child: Container(
              width: r * 0.62,
              height: r * 0.62,
              decoration: const BoxDecoration(gradient: AppTheme.primaryGradient, shape: BoxShape.circle),
              child: Icon(Icons.photo_camera_rounded, color: Colors.white, size: r * 0.32),
            ),
          ),
        ],
      ),
    );
  }
}
