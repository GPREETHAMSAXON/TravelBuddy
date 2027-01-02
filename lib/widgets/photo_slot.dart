import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import '../theme/app_theme.dart';
import '../web/responsive.dart';

/// A box that takes a photo (camera or gallery) and shows it. The bytes stay
/// on the phone until the form is submitted.
class PhotoSlot extends StatelessWidget {
  const PhotoSlot({
    super.key,
    required this.label,
    required this.bytes,
    required this.onPicked,
    this.selfie = false,
    this.icon = Icons.add_a_photo_outlined,
  });

  final String label;
  final Uint8List? bytes;
  final ValueChanged<Uint8List> onPicked;
  final bool selfie;
  final IconData icon;

  Future<void> _pick(BuildContext context) async {
    ImageSource? source = ImageSource.camera;
    if (!selfie) {
      source = await showAppSheet<ImageSource>(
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
    }
    if (source == null) return;
    final file = await ImagePicker().pickImage(
      source: source,
      preferredCameraDevice: selfie ? CameraDevice.front : CameraDevice.rear,
      maxWidth: 2000,
      maxHeight: 2000,
      imageQuality: 88,
    );
    if (file != null) onPicked(await file.readAsBytes());
  }

  @override
  Widget build(BuildContext context) {
    final b = bytes;
    return InkWell(
      onTap: () => _pick(context),
      borderRadius: BorderRadius.circular(16),
      child: Container(
        height: 120,
        decoration: BoxDecoration(
          color: AppTheme.inputBg,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: b == null ? AppTheme.softBorder : AppTheme.successGreen, width: b == null ? 1 : 2),
        ),
        clipBehavior: Clip.antiAlias,
        child: b == null
            ? Column(
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  Icon(icon, color: AppTheme.primaryOrange, size: 28),
                  const SizedBox(height: 6),
                  Text(label, textAlign: TextAlign.center, style: AppTheme.sans(fontSize: 12, fontWeight: FontWeight.w600)),
                ],
              )
            : Stack(
                fit: StackFit.expand,
                children: [
                  Image.memory(b, fit: BoxFit.cover),
                  Align(
                    alignment: Alignment.bottomCenter,
                    child: Container(
                      width: double.infinity,
                      color: Colors.black54,
                      padding: const EdgeInsets.symmetric(vertical: 4),
                      child: Text('$label · tap to retake',
                          textAlign: TextAlign.center, style: AppTheme.sans(fontSize: 11, color: Colors.white)),
                    ),
                  ),
                ],
              ),
      ),
    );
  }
}
