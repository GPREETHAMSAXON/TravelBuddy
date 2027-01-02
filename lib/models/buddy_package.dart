import 'package:flutter/material.dart' show DateUtils;

/// A part of the day a buddy can be booked for. The server keeps the same
/// list, so change both together.
enum BuddySlot {
  morning('morning', 'Morning', 9, 13),
  afternoon('afternoon', 'Afternoon', 13, 18),
  evening('evening', 'Evening', 18, 22);

  const BuddySlot(this.id, this.label, this.start, this.end);

  final String id;
  final String label;

  /// Hours of the day, from 0 to 24.
  final int start;
  final int end;

  int get hours => end - start;
  String get times => timeRange(start, end);

  /// For example '09:00 AM – 01:00 PM'.
  static String timeRange(int start, int end) {
    String time(int hour) =>
        '${'${(hour + 11) % 12 + 1}'.padLeft(2, '0')}:00 '
        '${hour < 12 ? 'AM' : 'PM'}';
    return '${time(start)} – ${time(end)}';
  }
}

enum BuddyPackageType {
  hourly('hourly', 'Hourly Guide'),
  halfDay('half_day', 'Half-Day Tour'),
  fullDay('full_day', 'Full-Day Tour');

  const BuddyPackageType(this.id, this.label);

  final String id;
  final String label;
}

/// What the traveller books a buddy for.
class BuddyPackage {
  const BuddyPackage.hourly(BuddySlot this.slot, this.hours)
      : type = BuddyPackageType.hourly;
  const BuddyPackage.halfDay(BuddySlot this.slot)
      : type = BuddyPackageType.halfDay,
        hours = 4;
  const BuddyPackage.fullDay()
      : type = BuddyPackageType.fullDay,
        slot = null,
        hours = 8;

  /// A full day runs from the start of the morning.
  static final fullDayTimes =
      BuddySlot.timeRange(BuddySlot.morning.start, BuddySlot.morning.start + 8);

  final BuddyPackageType type;

  /// Null for a full day.
  final BuddySlot? slot;
  final int hours;

  /// The parts of the day the buddy is taken.
  List<BuddySlot> get slots => switch (slot) {
        final slot? => [slot],
        null => const [BuddySlot.morning, BuddySlot.afternoon],
      };

  String get hoursLabel => '$hours hour${hours == 1 ? '' : 's'}';

  String get timeslot => switch (type) {
        BuddyPackageType.hourly => '${slot!.times} ($hoursLabel)',
        // A half day is four hours, also in the longer afternoon.
        BuddyPackageType.halfDay =>
          BuddySlot.timeRange(slot!.start, slot!.start + hours),
        BuddyPackageType.fullDay => fullDayTimes,
      };

  Map<String, Object?> toJson() =>
      {'type': type.id, 'slot': slot?.id, 'hours': hours};
}

/// When a buddy is already taken.
class BuddyBusyTimes {
  final _taken = <(DateTime, String)>{};

  void add(DateTime date, Iterable<String> slotIds) {
    for (final slot in slotIds) {
      _taken.add((DateUtils.dateOnly(date), slot));
    }
  }

  bool isTaken(DateTime date, BuddySlot slot) =>
      _taken.contains((DateUtils.dateOnly(date), slot.id));
}

/// A review left by a traveller after their trip.
class BuddyReview {
  BuddyReview.fromJson(Map<String, dynamic> json)
      : name = json['reviewer_name'] as String,
        rating = json['rating'] as int,
        comment = json['comment'] as String? ?? '',
        date = DateTime.parse(json['created_at'] as String).toLocal();

  final String name;
  final int rating;
  final String comment;
  final DateTime date;
}
