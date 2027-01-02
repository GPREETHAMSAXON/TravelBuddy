import 'package:cached_network_image/cached_network_image.dart';
import 'package:flutter/material.dart';

import '../models/buddy_profile.dart';
import '../screens/buddy_profile_screen.dart';
import '../services/remote_content.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';

const _card = Color(0xFFFFFBF7);

/// A row of the buddies available for a trip. Tapping one opens their
/// profile, where they can be chosen.
class BuddyPicker extends StatefulWidget {
  const BuddyPicker({
    super.key,
    required this.selected,
    required this.onChanged,
  });

  final BuddyProfile? selected;
  final ValueChanged<BuddyProfile?> onChanged;

  @override
  State<BuddyPicker> createState() => _BuddyPickerState();
}

class _BuddyPickerState extends State<BuddyPicker> {
  bool _loading = false;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load({bool force = false}) async {
    setState(() => _loading = true);
    await RemoteContent.buddies.refresh(force: force);
    if (mounted) setState(() => _loading = false);
  }

  Future<void> _open(BuddyProfile buddy) async {
    final choice = await showBuddyProfile(
      context,
      buddy,
      selected: widget.selected?.id == buddy.id,
    );
    // Closing the profile changes nothing.
    if (choice == null || !mounted) return;
    widget.onChanged(choice == BuddyChoice.chosen ? buddy : null);
  }

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<List<BuddyProfile>?>(
      valueListenable: RemoteContent.buddies.content,
      builder: (context, buddies, _) {
        if (buddies != null && buddies.isNotEmpty) return _row(buddies);
        if (_loading) {
          return _message(
            const SizedBox(
              width: 20,
              height: 20,
              child: CircularProgressIndicator(
                strokeWidth: 2.4,
                color: AppTheme.primaryOrange,
              ),
            ),
            'Finding buddies...',
          );
        }
        final failed = buddies == null;
        return _message(
          Icon(
            failed ? Icons.wifi_off_rounded : Icons.groups_rounded,
            color: AppTheme.primaryOrange,
            size: 24,
          ),
          failed
              ? 'Buddies could not be loaded. You can still add this trip.'
              : 'No buddies are available right now. You can still add this '
                  'trip.',
          action: failed
              ? TextButton(
                  onPressed: () => _load(force: true),
                  child: Text(
                    'Try again',
                    style: AppTypography.buttonSmall(
                      color: AppTheme.primaryOrange,
                    ),
                  ),
                )
              : null,
        );
      },
    );
  }

  Widget _row(List<BuddyProfile> buddies) => SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        physics: const BouncingScrollPhysics(),
        clipBehavior: Clip.none,
        child: IntrinsicHeight(
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              for (final (i, buddy) in buddies.indexed)
                Padding(
                  padding: EdgeInsets.only(left: i == 0 ? 0 : 12),
                  child: _BuddyCard(
                    buddy,
                    selected: widget.selected?.id == buddy.id,
                    onTap: () => _open(buddy),
                  ),
                ),
            ],
          ),
        ),
      );

  Widget _message(Widget icon, String text, {Widget? action}) => Container(
        width: double.infinity,
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 20),
        decoration: BoxDecoration(
          color: _card,
          borderRadius: BorderRadius.circular(18),
          border: Border.all(color: AppTheme.softBorder),
        ),
        child: Row(
          children: [
            icon,
            const SizedBox(width: 14),
            Expanded(
              child: Text(
                text,
                style: AppTypography.bodySmall(color: AppTheme.slateText),
              ),
            ),
            ?action,
          ],
        ),
      );
}

class _BuddyCard extends StatelessWidget {
  const _BuddyCard(this.buddy, {required this.selected, required this.onTap});

  final BuddyProfile buddy;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final detail = buddy.languages.isNotEmpty
        ? buddy.languages.join(', ')
        : buddy.place;
    return Semantics(
      button: true,
      selected: selected,
      child: GestureDetector(
        onTap: onTap,
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 180),
          width: 138,
          padding: const EdgeInsets.fromLTRB(10, 14, 10, 12),
          decoration: BoxDecoration(
            color: selected ? const Color(0xFFFFF1E6) : _card,
            borderRadius: BorderRadius.circular(18),
            border: Border.all(
              color: selected ? AppTheme.primaryOrange : AppTheme.softBorder,
              width: selected ? 1.6 : 1,
            ),
            boxShadow: [
              BoxShadow(
                color: const Color(0xFFDC9566)
                    .withValues(alpha: selected ? 0.2 : 0.08),
                blurRadius: 10,
                offset: const Offset(0, 3),
              ),
            ],
          ),
          child: Column(
            children: [
              BuddyAvatar(buddy, size: 64),
              const SizedBox(height: 9),
              Text(
                buddy.name,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: AppTypography.itemTitle(),
              ),
              if (detail.isNotEmpty) ...[
                const SizedBox(height: 2),
                Text(
                  detail,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: AppTypography.caption(color: AppTheme.slateText),
                ),
              ],
              const Spacer(),
              const SizedBox(height: 9),
              Container(
                width: double.infinity,
                padding: const EdgeInsets.symmetric(vertical: 6),
                alignment: Alignment.center,
                decoration: BoxDecoration(
                  gradient: selected ? AppTheme.primaryGradient : null,
                  color: selected ? null : AppTheme.iconBoxBg,
                  borderRadius: BorderRadius.circular(14),
                ),
                child: Text(
                  selected ? 'Selected' : 'View Profile',
                  maxLines: 1,
                  style: AppTypography.buttonSmall(
                    color: selected ? Colors.white : AppTheme.primaryOrange,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// The buddy's photo with a verified tick, or their initials without one.
class BuddyAvatar extends StatelessWidget {
  const BuddyAvatar(
    this.buddy, {
    super.key,
    required this.size,
    this.showTick = true,
  });

  final BuddyProfile buddy;
  final double size;
  final bool showTick;

  @override
  Widget build(BuildContext context) {
    final initials = Container(
      color: AppTheme.iconBoxBg,
      alignment: Alignment.center,
      child: Text(
        buddy.initials,
        textScaler: TextScaler.noScaling,
        style: AppTypography.headingMedium(color: AppTheme.primaryOrange)
            .copyWith(fontSize: size * 0.34),
      ),
    );
    return SizedBox.square(
      dimension: size,
      child: Stack(
        clipBehavior: Clip.none,
        children: [
          Positioned.fill(
            child: ClipOval(
              child: buddy.photo.startsWith('https://')
                  ? CachedNetworkImage(
                      imageUrl: buddy.photo,
                      fit: BoxFit.cover,
                      memCacheWidth: 400,
                      placeholder: (_, _) => initials,
                      errorWidget: (_, _, _) => initials,
                    )
                  : initials,
            ),
          ),
          if (showTick) Positioned(
            right: 0,
            bottom: 0,
            child: Container(
              decoration: const BoxDecoration(
                color: Colors.white,
                shape: BoxShape.circle,
              ),
              child: Icon(
                Icons.verified_rounded,
                color: AppTheme.successGreen,
                size: size * 0.3,
              ),
            ),
          ),
        ],
      ),
    );
  }
}
