import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:image_picker/image_picker.dart';

import '../theme/app_theme.dart';
import '../theme/app_typography.dart';

/// The largest photo the server accepts.
const _maxPhotoBytes = 5 * 1024 * 1024;

/// Lets a buddy take a photo or choose one from the gallery. Gives null if
/// they did not, after telling [onProblem] about anything that went wrong.
Future<Uint8List?> pickPhoto(
  BuildContext context, {
  required String title,
  required String hint,
  required ValueChanged<String> onProblem,
}) async {
  final source = await showModalBottomSheet<ImageSource>(
    context: context,
    backgroundColor: Colors.white,
    showDragHandle: true,
    shape: const RoundedRectangleBorder(
      borderRadius: BorderRadius.vertical(top: Radius.circular(24)),
    ),
    builder: (_) => _SourceSheet(title, hint),
  );
  if (source == null) return null;
  try {
    // Small enough to send on a slow connection, and still easy to read.
    final picked = await ImagePicker().pickImage(
      source: source,
      maxWidth: 1800,
      maxHeight: 1800,
      imageQuality: 85,
    );
    final photo = await picked?.readAsBytes();
    if (photo != null && photo.length > _maxPhotoBytes) {
      onProblem('This photo is larger than 5 MB. Please choose another one.');
      return null;
    }
    return photo;
  } catch (error) {
    final code = error is PlatformException ? error.code : '';
    debugPrint('Photo error: ${code.isEmpty ? error : code}');
    onProblem(switch (code) {
      'camera_access_denied' =>
        'Allow camera access in your phone settings to take a photo.',
      'photo_access_denied' =>
        'Allow photo access in your phone settings to choose a photo.',
      _ => 'The photo could not be opened. Please try another one.',
    });
    return null;
  }
}

class _SourceSheet extends StatelessWidget {
  const _SourceSheet(this.title, this.hint);

  final String title;
  final String hint;

  @override
  Widget build(BuildContext context) => SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(24, 0, 24, 16),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(title, style: AppTypography.sectionTitle()),
              const SizedBox(height: 4),
              Text(
                hint,
                style: AppTypography.bodySmall(color: AppTheme.slateText),
              ),
              const SizedBox(height: 8),
              _option(context, 'Take Photo', Icons.camera_alt_rounded,
                  ImageSource.camera),
              _option(context, 'Choose from Gallery',
                  Icons.photo_library_rounded, ImageSource.gallery),
            ],
          ),
        ),
      );

  Widget _option(
    BuildContext context,
    String text,
    IconData icon,
    ImageSource source,
  ) =>
      ListTile(
        contentPadding: EdgeInsets.zero,
        leading: Icon(icon, color: AppTheme.primaryOrange),
        title: Text(text, style: AppTypography.itemTitle()),
        onTap: () => Navigator.pop(context, source),
      );
}
