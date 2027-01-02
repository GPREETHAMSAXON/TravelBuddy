import 'package:flutter/material.dart';

import '../models/buddy_profile.dart';
import '../services/buddy_service.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import 'app_image.dart';
import 'photo_source.dart';

/// The photos on a buddy's public profile. Each change is saved right away.
class BuddyPhotosEditor extends StatefulWidget {
  const BuddyPhotosEditor({super.key, required this.onProblem});

  final ValueChanged<String> onProblem;

  @override
  State<BuddyPhotosEditor> createState() => _BuddyPhotosEditorState();
}

class _BuddyPhotosEditorState extends State<BuddyPhotosEditor> {
  /// The server accepts up to this many.
  static const _max = 8;
  bool _busy = false;

  Future<void> _run(Future<void> Function() change) async {
    setState(() => _busy = true);
    try {
      await change();
    } catch (error) {
      debugPrint('Profile photos could not be changed: $error');
      if (mounted) {
        widget.onProblem(BuddyService.messageFor(error) ??
            'Your photos were not changed. Check your internet connection and '
                'try again.');
      }
    }
    if (mounted) setState(() => _busy = false);
  }

  Future<void> _add() async {
    final photo = await pickPhoto(
      context,
      title: 'Add a photo',
      hint: 'Everyone using the app can see it once you are approved.',
      onProblem: (problem) {
        if (mounted) widget.onProblem(problem);
      },
    );
    if (photo == null || !mounted) return;
    await _run(() => BuddyService.instance.addPhoto(photo));
  }

  Future<void> _edit(String path, {required bool isMain}) async {
    final change = await showModalBottomSheet<Future<void> Function()>(
      context: context,
      backgroundColor: Colors.white,
      showDragHandle: true,
      builder: (context) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (!isMain)
              ListTile(
                leading: const Icon(
                  Icons.star_rounded,
                  color: AppTheme.primaryOrange,
                ),
                title: Text('Make Main Photo', style: AppTypography.itemTitle()),
                onTap: () => Navigator.pop(
                  context,
                  () => BuddyService.instance.makeMainPhoto(path),
                ),
              ),
            ListTile(
              leading: const Icon(
                Icons.delete_outline_rounded,
                color: AppTheme.primaryRed,
              ),
              title: Text('Remove Photo', style: AppTypography.itemTitle()),
              onTap: () => Navigator.pop(
                context,
                () => BuddyService.instance.removePhoto(path),
              ),
            ),
          ],
        ),
      ),
    );
    if (change != null && mounted) await _run(change);
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: BuddyService.instance,
        builder: (context, _) {
          final photos = BuddyService.instance.account?.photos ?? const [];
          return Wrap(
            spacing: 10,
            runSpacing: 10,
            children: [
              for (final (i, path) in photos.indexed)
                Semantics(
                  button: true,
                  label: i == 0 ? 'Main photo' : 'Photo ${i + 1}',
                  child: GestureDetector(
                    onTap: _busy ? null : () => _edit(path, isMain: i == 0),
                    child: ClipRRect(
                      borderRadius: BorderRadius.circular(16),
                      child: Stack(
                        children: [
                          AppImage(
                            BuddyProfile.photoUrl(path),
                            width: 92,
                            height: 92,
                          ),
                          if (i == 0)
                            Positioned(
                              left: 0,
                              right: 0,
                              bottom: 0,
                              child: Container(
                                color: AppTheme.primaryOrange,
                                padding:
                                    const EdgeInsets.symmetric(vertical: 2),
                                child: Text(
                                  'Main',
                                  textAlign: TextAlign.center,
                                  style: AppTypography.labelSmall(
                                    color: Colors.white,
                                  ),
                                ),
                              ),
                            ),
                        ],
                      ),
                    ),
                  ),
                ),
              if (_busy || photos.length < _max)
                Semantics(
                  button: true,
                  label: 'Add a photo',
                  child: GestureDetector(
                    onTap: _busy ? null : _add,
                    child: Container(
                      width: 92,
                      height: 92,
                      alignment: Alignment.center,
                      decoration: BoxDecoration(
                        color: AppTheme.inputBg,
                        borderRadius: BorderRadius.circular(16),
                        border: Border.all(color: AppTheme.softBorder),
                      ),
                      child: _busy
                          ? const SizedBox(
                              width: 22,
                              height: 22,
                              child: CircularProgressIndicator(
                                strokeWidth: 2.4,
                                color: AppTheme.primaryOrange,
                              ),
                            )
                          : const Icon(
                              Icons.add_a_photo_outlined,
                              color: AppTheme.primaryOrange,
                            ),
                    ),
                  ),
                ),
            ],
          );
        },
      );
}
