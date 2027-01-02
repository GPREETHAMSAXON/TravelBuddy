import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import '../api/api_error.dart';
import '../api/profile_api.dart';
import '../screens/profile_photo_screens.dart';
import '../session/session.dart';
import '../theme/app_theme.dart';
import '../web/responsive.dart';

/// A round profile photo with a camera button. A picked photo opens the
/// square crop screen (drag and pinch), then uploads straight away; the server
/// strips location data. The current photo can be viewed full screen.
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
    final source = await showAppSheet<ImageSource>(
      context: context,
      builder: (ctx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (_url != null)
              ListTile(
                leading: const Icon(Icons.zoom_out_map_rounded),
                title: const Text('View photo'),
                onTap: () {
                  Navigator.pop(ctx);
                  Navigator.of(context).push(MaterialPageRoute(
                    builder: (_) => ProfilePhotoViewScreen(image: NetworkImage(_url!)),
                  ));
                },
              ),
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
    final navigator = Navigator.of(context);
    // Leaves enough detail to zoom in while cropping.
    final file = await ImagePicker().pickImage(source: source, maxWidth: 2048, maxHeight: 2048, imageQuality: 90);
    if (file == null) return;
    final image = await decodeImageFromList(await file.readAsBytes());
    if (!mounted) {
      image.dispose();
      return;
    }
    final cropped = await navigator.push<Uint8List>(
      MaterialPageRoute(builder: (_) => ProfilePhotoCropScreen(image: image)),
    );
    if (cropped == null || !mounted) return; // Cancelled: keep the current photo.
    setState(() => _busy = true);
    try {
      final avatar = await ProfileApi(session.api).setAvatar(cropped);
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
