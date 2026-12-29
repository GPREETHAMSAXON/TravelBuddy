import 'package:flutter/material.dart';

import '../models/traveller_registration_data.dart';
import '../models/trip_cart_item.dart';
import '../services/content_bridge.dart';
import '../theme/app_theme.dart';
import 'discover/cart_screen.dart';

/// Where the plan-a-trip and place screens (ported from the content app) send
/// the traveller to book.
///
/// Upstream this starts a four-step booking kept in Supabase. Here booking
/// goes through the TravelBuddy API: [ContentBridge] has already put the item
/// in the traveller's server cart, so this opens that cart, where checkout,
/// payment and confirmation happen.
class TravellerCompleteBookingScreen extends StatelessWidget {
  final TripCartItem item;
  final TravellerRegistrationData registrationData;

  const TravellerCompleteBookingScreen({
    super.key,
    required this.item,
    required this.registrationData,
  });

  @override
  Widget build(BuildContext context) {
    return FutureBuilder<void>(
      future: ContentBridge.idle(),
      builder: (context, snap) => snap.connectionState == ConnectionState.done
          ? const CartScreen()
          : const Scaffold(
              body: Center(child: CircularProgressIndicator(color: AppTheme.primaryOrange)),
            ),
    );
  }
}
