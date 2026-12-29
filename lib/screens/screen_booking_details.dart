import 'package:flutter/material.dart';

import 'bookings/booking_screen.dart';

/// Kept for older links; the trip screen is [BookingScreen].
class BookingDetailsScreen extends StatelessWidget {
  const BookingDetailsScreen({super.key, required this.bookingId});
  final String bookingId;

  @override
  Widget build(BuildContext context) => BookingScreen(bookingId: bookingId);
}
