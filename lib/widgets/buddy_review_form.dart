import 'package:flutter/material.dart';

import '../models/trip_booking.dart';
import '../services/app_functions.dart';
import '../services/booking_service.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import 'gradient_button.dart';

/// Lets a traveller rate the buddy of a past trip, or shows what they gave.
class BuddyReviewForm extends StatefulWidget {
  const BuddyReviewForm(this.trip, {super.key});

  final TripBooking trip;

  @override
  State<BuddyReviewForm> createState() => _BuddyReviewFormState();
}

class _BuddyReviewFormState extends State<BuddyReviewForm> {
  final _comment = TextEditingController();
  late int _rating = widget.trip.reviewRating ?? 0;
  late bool _done = widget.trip.reviewRating != null;
  bool _sending = false;
  String? _problem;

  @override
  void dispose() {
    _comment.dispose();
    super.dispose();
  }

  Future<void> _send() async {
    if (_rating == 0) {
      setState(() => _problem = 'Choose how many stars to give.');
      return;
    }
    setState(() {
      _sending = true;
      _problem = null;
    });
    String? problem;
    try {
      await BookingService.instance
          .review(widget.trip, _rating, _comment.text.trim());
    } catch (error) {
      debugPrint('Review could not be saved: $error');
      problem = (error is AppFunctionConflict ? error.message : null) ??
          'Your review was not saved. Check your connection and try again.';
    }
    if (!mounted) return;
    setState(() {
      _sending = false;
      _problem = problem;
      _done = problem == null;
    });
  }

  @override
  Widget build(BuildContext context) => Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            _done ? 'Your Review' : 'Rate ${widget.trip.buddyName}',
            style: AppTypography.sectionTitle(),
          ),
          const SizedBox(height: 4),
          Row(
            children: [
              for (var star = 1; star <= 5; star++)
                IconButton(
                  tooltip: '$star star${star == 1 ? '' : 's'}',
                  onPressed: _done || _sending
                      ? null
                      : () => setState(() => _rating = star),
                  icon: Icon(
                    star <= _rating
                        ? Icons.star_rounded
                        : Icons.star_border_rounded,
                    color: const Color(0xFFF5A623),
                    size: 32,
                  ),
                ),
            ],
          ),
          if (_done)
            Text(
              'Thank you. Other travellers can see it on their profile.',
              style: AppTypography.bodySmall(color: AppTheme.slateText),
            )
          else ...[
            const SizedBox(height: 4),
            TextField(
              controller: _comment,
              minLines: 2,
              maxLines: 5,
              maxLength: 1000,
              textCapitalization: TextCapitalization.sentences,
              style: AppTypography.input(color: AppTheme.darkNavy),
              decoration: InputDecoration(
                filled: true,
                fillColor: AppTheme.inputBg,
                counterText: '',
                hintText: 'How was your trip? (optional)',
                hintStyle: AppTypography.input(color: AppTheme.lightSlate),
                enabledBorder: _border(AppTheme.softBorder),
                focusedBorder: _border(AppTheme.primaryOrange),
              ),
            ),
            const SizedBox(height: 8),
            Text(
              'Everyone can see your review and your first name.',
              style: AppTypography.caption(color: AppTheme.slateText),
            ),
            if (_problem case final problem?)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  problem,
                  style: AppTypography.bodySmall(color: AppTheme.primaryRed),
                ),
              ),
            const SizedBox(height: 12),
            GradientButton(
              text: _sending ? 'Sending...' : 'Send Review',
              isLoading: _sending,
              onPressed: _send,
            ),
          ],
        ],
      );

  static OutlineInputBorder _border(Color color) => OutlineInputBorder(
        borderRadius: BorderRadius.circular(16),
        borderSide: BorderSide(color: color),
      );
}
