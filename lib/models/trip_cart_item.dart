import 'package:flutter/foundation.dart';

import '../app_features.dart';
import 'buddy_package.dart';
import 'buddy_profile.dart';

class TripCartItem {
  final String id;
  final String title;
  final String subtitle;
  final String imagePath;
  final String dateLabel;
  final String timeslot;
  final int adults;
  final int children;
  final int infants;
  final int totalPrice;

  /// The trip's days, for sorting and reports; [dateLabel] is what is shown.
  final DateTime? startDate;
  final DateTime? endDate;

  /// The buddy the traveller chose, if any.
  final BuddyProfile? buddy;

  /// Set when [buddy] is booked by the hour or day, not just joining a trip.
  final BuddyPackage? package;

  const TripCartItem({
    required this.id,
    required this.title,
    required this.subtitle,
    required this.imagePath,
    required this.dateLabel,
    required this.timeslot,
    required this.adults,
    required this.children,
    required this.infants,
    required this.totalPrice,
    this.startDate,
    this.endDate,
    this.buddy,
    this.package,
  });

  /// Buddies set their own prices, which always show. Other prices can be
  /// hidden.
  bool get hasPrice => AppFeatures.tripPricing || package != null;

  int get totalGuests => adults + children + infants;

  String get guestSummary {
    final parts = <String>[];
    if (adults > 0) parts.add('$adults Adult${adults > 1 ? 's' : ''}');
    if (children > 0) parts.add('$children Child${children > 1 ? 'ren' : ''}');
    if (infants > 0) parts.add('$infants Infant${infants > 1 ? 's' : ''}');
    return parts.join(', ');
  }
}

class TripCartStore {
  TripCartStore._();
  static final TripCartStore instance = TripCartStore._();

  final ValueNotifier<List<TripCartItem>> itemsNotifier =
      ValueNotifier<List<TripCartItem>>([]);

  List<TripCartItem> get items => itemsNotifier.value;

  int get totalAmount =>
      items.fold<int>(0, (sum, item) => sum + item.totalPrice);

  void addItem(TripCartItem item) {
    itemsNotifier.value = [...itemsNotifier.value, item];
  }

  void removeItem(String id) {
    itemsNotifier.value =
        itemsNotifier.value.where((item) => item.id != id).toList();
  }

  void clear() {
    itemsNotifier.value = [];
  }
}
