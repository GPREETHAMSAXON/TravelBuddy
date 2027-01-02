import 'package:flutter/material.dart';

import '../models/buddy_package.dart';
import '../models/buddy_profile.dart';
import '../models/home_content.dart' show rupees;
import '../models/trip_cart_item.dart';
import '../services/booking_service.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import '../widgets/buddy_picker.dart' show BuddyAvatar;
import '../widgets/gradient_button.dart';
import 'buddy_profile_screen.dart';

const _card = Color(0xFFFFFBF7);
const _selectedCard = Color(0xFFFFF1E6);
const _heading = Color(0xFF8E1B16);
const _maxGuests = 20;

/// Books one of a buddy's own packages for a day and time. Gives true once it
/// is in the cart.
class BookBuddyScreen extends StatefulWidget {
  const BookBuddyScreen(this.buddy, {super.key, this.now = DateTime.now});

  final BuddyProfile buddy;
  final DateTime Function() now;

  static const _months = [
    'Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', //
    'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec',
  ];

  static String _dayAndMonth(DateTime date) =>
      '${date.day} ${_months[date.month - 1]}';

  /// For example '5 Jan 2027'.
  static String dateLabel(DateTime date) =>
      '${_dayAndMonth(date)} ${date.year}';

  @override
  State<BookBuddyScreen> createState() => _BookBuddyScreenState();
}

class _BookBuddyScreenState extends State<BookBuddyScreen> {
  BuddyProfile get _buddy => widget.buddy;

  late BuddyPackageType _type = BuddyPackageType.values
      .firstWhere((type) => _buddy.rateOf(type) != null);
  DateTime? _date;
  BuddySlot? _slot;
  int _hours = 1;
  int _adults = 1;
  int _children = 0;

  /// Includes what is already in the cart.
  BuddyBusyTimes _busy = BuddyBusyTimes();

  @override
  void initState() {
    super.initState();
    _addCart(_busy);
    _settle();
    _loadBusy();
  }

  Future<void> _loadBusy() async {
    try {
      final busy = await BookingService.instance.busyTimes(_buddy.id);
      if (!mounted) return;
      _addCart(busy);
      setState(() {
        _busy = busy;
        _settle();
      });
    } catch (error) {
      // The server checks again when the trip is booked.
      debugPrint('Busy times could not be loaded: $error');
    }
  }

  void _addCart(BuddyBusyTimes busy) {
    for (final item in TripCartStore.instance.items) {
      if (item.package case final package? when item.buddy?.id == _buddy.id) {
        busy.add(item.startDate!, package.slots.map((slot) => slot.id));
      }
    }
  }

  DateTime get _today => DateUtils.dateOnly(widget.now());
  DateTime _after(int days) =>
      DateTime(_today.year, _today.month, _today.day + days);

  bool _slotIsFree(DateTime date, BuddySlot slot) =>
      !_busy.isTaken(date, slot) &&
      widget.now().isBefore(
            DateTime(date.year, date.month, date.day, slot.start),
          );

  List<BuddySlot> _freeSlots(DateTime date) => [
        for (final slot in BuddySlot.values)
          if (_slotIsFree(date, slot)) slot,
      ];

  /// The package chosen now can still be booked on [date].
  bool _dateIsFree(DateTime date) =>
      _buddy.worksOn(date) &&
      (_type == BuddyPackageType.fullDay
          ? const BuddyPackage.fullDay()
              .slots
              .every((slot) => _slotIsFree(date, slot))
          : _freeSlots(date).isNotEmpty);

  static const _daysAhead = 90;

  /// Moves the choices to the nearest ones that can be booked.
  void _settle() {
    final date = _date;
    if (date == null || !_dateIsFree(date)) {
      _date = [for (var i = 0; i <= _daysAhead; i++) _after(i)]
          .where(_dateIsFree)
          .firstOrNull;
    }
    final free = _date == null ? const <BuddySlot>[] : _freeSlots(_date!);
    if (!free.contains(_slot)) _slot = free.firstOrNull;
    if (_slot case final slot?) _hours = _hours.clamp(1, slot.hours);
  }

  void _change(VoidCallback change) => setState(() {
        change();
        _settle();
      });

  Future<void> _pickDate() async {
    final picked = await showDatePicker(
      context: context,
      initialDate: _date,
      firstDate: _today,
      lastDate: _after(_daysAhead),
      selectableDayPredicate: _dateIsFree,
    );
    if (picked != null && mounted) _change(() => _date = picked);
  }

  BuddyPackage? get _package => switch ((_type, _slot)) {
        (BuddyPackageType.fullDay, _) => const BuddyPackage.fullDay(),
        (_, null) => null,
        (BuddyPackageType.hourly, final slot?) =>
          BuddyPackage.hourly(slot, _hours),
        (BuddyPackageType.halfDay, final slot?) => BuddyPackage.halfDay(slot),
      };

  int get _price =>
      _buddy.rateOf(_type)! * (_type == BuddyPackageType.hourly ? _hours : 1);

  TripCartItem? get _item {
    final date = _date, package = _package;
    if (date == null || package == null) return null;
    return TripCartItem(
      id: '${_buddy.id}_${widget.now().microsecondsSinceEpoch}',
      title: '${_type.label} with ${_buddy.firstName}',
      subtitle: _buddy.place,
      imagePath: _buddy.photos.firstOrNull ?? _buddy.photo,
      dateLabel: BookBuddyScreen.dateLabel(date),
      timeslot: package.timeslot,
      adults: _adults,
      children: _children,
      infants: 0,
      totalPrice: _price,
      startDate: date,
      endDate: date,
      buddy: _buddy,
      package: package,
    );
  }

  void _add() {
    final item = _item;
    if (item == null) return;
    TripCartStore.instance.addItem(item);
    Navigator.pop(context, true);
  }

  @override
  Widget build(BuildContext context) {
    final item = _item;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      body: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(14, 8, 14, 6),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  BuddyRoundButton(
                    icon: Icons.arrow_back_rounded,
                    label: 'Back',
                    onTap: () => Navigator.pop(context),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Column(
                      children: [
                        Text(
                          'Book with ${_buddy.firstName}',
                          textAlign: TextAlign.center,
                          style: AppTypography.headingMedium(),
                        ),
                        Text(
                          'Choose your experience and plan your trip',
                          textAlign: TextAlign.center,
                          style: AppTypography.bodySmall(
                            color: AppTheme.slateText,
                          ),
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(width: 8),
                  BuddyHeartButton(_buddy),
                ],
              ),
            ),
            Expanded(
              child: SingleChildScrollView(
                padding: const EdgeInsets.fromLTRB(16, 4, 16, 16),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    _title(
                      Icons.local_offer_outlined,
                      'Packages & Charges',
                      trailing: Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 10,
                          vertical: 5,
                        ),
                        decoration: _box(radius: 12),
                        child: Text(
                          'INR (₹)',
                          style: AppTypography.labelSmall(
                            color: AppTheme.darkNavy,
                          ),
                        ),
                      ),
                    ),
                    _packages(),
                    _title(Icons.calendar_month_outlined, 'Select Date'),
                    _dates(),
                    _title(Icons.schedule_rounded, 'Select Time Slot'),
                    ..._slots(),
                    if (_type == BuddyPackageType.hourly && _slot != null)
                      _stepper(
                        Icons.hourglass_bottom_rounded,
                        'Hours',
                        _hours,
                        min: 1,
                        max: _slot!.hours,
                        onChanged: (hours) => setState(() => _hours = hours),
                      ),
                    _title(Icons.person_outline_rounded, 'Number of Guests'),
                    _stepper(
                      Icons.person_outline_rounded,
                      'Adults',
                      _adults,
                      min: 1,
                      max: _maxGuests,
                      onChanged: (count) => setState(() => _adults = count),
                    ),
                    _stepper(
                      Icons.people_outline_rounded,
                      'Children (Below 12)',
                      _children,
                      min: 0,
                      max: _maxGuests,
                      onChanged: (count) => setState(() => _children = count),
                    ),
                    Text(
                      'The price is for your whole group.',
                      style: AppTypography.caption(color: AppTheme.slateText),
                    ),
                  ],
                ),
              ),
            ),
            Container(
              padding: const EdgeInsets.fromLTRB(16, 10, 16, 14),
              decoration: const BoxDecoration(
                color: _card,
                border: Border(top: BorderSide(color: AppTheme.softBorder)),
              ),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  if (item != null) ...[
                    _summary(item),
                    const SizedBox(height: 10),
                  ],
                  GradientButton(
                    text: 'Add to Cart',
                    onPressed: item == null ? null : _add,
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  static BoxDecoration _box({bool selected = false, double radius = 16}) =>
      BoxDecoration(
        color: selected ? _selectedCard : _card,
        borderRadius: BorderRadius.circular(radius),
        border: Border.all(
          color: selected ? AppTheme.primaryOrange : AppTheme.softBorder,
          width: selected ? 1.5 : 1,
        ),
      );

  Widget _title(IconData icon, String text, {Widget? trailing}) => Padding(
        padding: const EdgeInsets.only(top: 16, bottom: 10),
        child: Row(
          children: [
            Icon(icon, color: AppTheme.primaryOrange, size: 21),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                text,
                style: AppTypography.sectionTitle(color: _heading),
              ),
            ),
            ?trailing,
          ],
        ),
      );

  Widget _packages() {
    final offered = [
      for (final type in BuddyPackageType.values)
        if (_buddy.rateOf(type) != null) type,
    ];
    return IntrinsicHeight(
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (final (i, type) in offered.indexed) ...[
            if (i > 0) const SizedBox(width: 8),
            Expanded(child: _packageCard(type)),
          ],
        ],
      ),
    );
  }

  Widget _packageCard(BuddyPackageType type) {
    final (icon, length, note) = switch (type) {
      BuddyPackageType.hourly => (
          Icons.beach_access_outlined,
          'Pay per hour spent',
          'Best for short tours & local exploration',
        ),
      BuddyPackageType.halfDay => (
          Icons.groups_outlined,
          '4 hours',
          'Explore top attractions with a plan',
        ),
      BuddyPackageType.fullDay => (
          Icons.map_outlined,
          '8 hours',
          'See more of the city in one day',
        ),
    };
    final selected = type == _type;
    final price = rupees(_buddy.rateOf(type)!);
    return Semantics(
      button: true,
      selected: selected,
      child: GestureDetector(
        onTap: () => _change(() => _type = type),
        child: Container(
          padding: const EdgeInsets.fromLTRB(7, 10, 7, 8),
          decoration: _box(selected: selected),
          child: Column(
            children: [
              SizedBox(
                height: 28,
                child: Stack(
                  alignment: Alignment.center,
                  children: [
                    Center(
                      child: Icon(icon, color: AppTheme.primaryOrange, size: 26),
                    ),
                    if (selected)
                      const Align(
                        alignment: Alignment.topRight,
                        child: Icon(
                          Icons.check_circle_rounded,
                          color: AppTheme.primaryOrange,
                          size: 18,
                        ),
                      ),
                  ],
                ),
              ),
              const SizedBox(height: 6),
              FittedBox(
                fit: BoxFit.scaleDown,
                child: Text(type.label, style: AppTypography.itemTitleSmall()),
              ),
              const SizedBox(height: 2),
              FittedBox(
                fit: BoxFit.scaleDown,
                child: Text(
                  type == BuddyPackageType.hourly ? '$price/hr' : price,
                  style: AppTypography.priceLarge(color: AppTheme.darkNavy),
                ),
              ),
              const SizedBox(height: 2),
              Text(
                length,
                textAlign: TextAlign.center,
                style: AppTypography.caption(color: AppTheme.slateText),
              ),
              const Spacer(),
              const SizedBox(height: 8),
              Container(
                width: double.infinity,
                padding: const EdgeInsets.all(6),
                decoration: BoxDecoration(
                  color: AppTheme.creamBg,
                  borderRadius: BorderRadius.circular(9),
                ),
                child: Text(
                  note,
                  textAlign: TextAlign.center,
                  style: AppTypography.caption(color: AppTheme.darkBlue),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _dates() {
    final date = _date;
    final next = [for (var i = 0; i < 5; i++) _after(i)];
    final later = date != null && !next.contains(date);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        IntrinsicHeight(
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              for (final day in next)
                Expanded(
                  child: Padding(
                    padding: const EdgeInsets.only(right: 6),
                    child: _dateCard(day),
                  ),
                ),
              Expanded(
                child: Semantics(
                  button: true,
                  label: 'Choose another date',
                  child: GestureDetector(
                    onTap: date == null ? null : _pickDate,
                    child: Container(
                      padding: const EdgeInsets.all(4),
                      decoration: _box(selected: later, radius: 12),
                      alignment: Alignment.center,
                      child: later
                          ? _dateText(date, AppTheme.primaryOrange)
                          : const Icon(
                              Icons.edit_calendar_outlined,
                              color: AppTheme.primaryOrange,
                              size: 22,
                            ),
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
        if (date == null)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(
              '${_buddy.firstName} has no free dates for this package.',
              style: AppTypography.bodySmall(color: AppTheme.primaryRed),
            ),
          ),
      ],
    );
  }

  Widget _dateCard(DateTime day) {
    final free = _dateIsFree(day);
    final selected = day == _date;
    return Semantics(
      button: true,
      enabled: free,
      selected: selected,
      child: GestureDetector(
        onTap: free ? () => _change(() => _date = day) : null,
        child: Opacity(
          opacity: free ? 1 : 0.4,
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 10),
            decoration: selected
                ? BoxDecoration(
                    gradient: AppTheme.primaryGradient,
                    borderRadius: BorderRadius.circular(12),
                  )
                : _box(radius: 12),
            child: _dateText(day, selected ? Colors.white : AppTheme.darkNavy),
          ),
        ),
      ),
    );
  }

  Widget _dateText(DateTime day, Color color) => FittedBox(
        fit: BoxFit.scaleDown,
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            Text(
              day == _today ? 'Today' : BuddyProfile.weekdayLabel(day),
              style: AppTypography.caption(color: color),
            ),
            const SizedBox(height: 3),
            Text(
              BookBuddyScreen._dayAndMonth(day),
              style: AppTypography.label(color: color),
            ),
          ],
        ),
      );

  List<Widget> _slots() {
    final date = _date;
    if (date == null) {
      return [
        Text(
          'Choose another package to see its times.',
          style: AppTypography.bodySmall(color: AppTheme.slateText),
        ),
      ];
    }
    if (_type == BuddyPackageType.fullDay) {
      return [
        _slotRow(
          Icons.wb_sunny_rounded,
          'Full Day',
          BuddyPackage.fullDayTimes,
          selected: true,
        ),
      ];
    }
    return [
      for (final slot in BuddySlot.values)
        _slotRow(
          switch (slot) {
            BuddySlot.morning => Icons.wb_twilight_rounded,
            BuddySlot.afternoon => Icons.wb_sunny_rounded,
            BuddySlot.evening => Icons.nightlight_round,
          },
          slot.label,
          _slotIsFree(date, slot)
              ? _type == BuddyPackageType.halfDay
                  ? BuddyPackage.halfDay(slot).timeslot
                  : slot.times
              : _busy.isTaken(date, slot)
                  ? 'Already booked'
                  : 'No longer available today',
          selected: slot == _slot,
          onTap: _slotIsFree(date, slot)
              ? () => _change(() => _slot = slot)
              : null,
        ),
    ];
  }

  Widget _slotRow(
    IconData icon,
    String title,
    String detail, {
    required bool selected,
    VoidCallback? onTap,
  }) =>
      Semantics(
        button: true,
        selected: selected,
        enabled: selected || onTap != null,
        child: GestureDetector(
          onTap: onTap,
          child: Opacity(
            opacity: selected || onTap != null ? 1 : 0.5,
            child: Container(
              margin: const EdgeInsets.only(bottom: 8),
              padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 9),
              decoration: _box(selected: selected, radius: 14),
              child: Row(
                children: [
                  Icon(icon, color: const Color(0xFFF5A623), size: 26),
                  const SizedBox(width: 14),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(title, style: AppTypography.itemTitle()),
                        Text(
                          detail,
                          style: AppTypography.caption(
                            color: AppTheme.slateText,
                          ),
                        ),
                      ],
                    ),
                  ),
                  Icon(
                    selected
                        ? Icons.check_circle_rounded
                        : Icons.radio_button_unchecked_rounded,
                    color: selected
                        ? AppTheme.primaryOrange
                        : AppTheme.lightSlate,
                    size: 24,
                  ),
                ],
              ),
            ),
          ),
        ),
      );

  Widget _stepper(
    IconData icon,
    String label,
    int value, {
    required int min,
    required int max,
    required ValueChanged<int> onChanged,
  }) {
    Widget button(IconData icon, String action, int to) => IconButton(
          tooltip: '$action ${label.toLowerCase()}',
          visualDensity: VisualDensity.compact,
          onPressed: to < min || to > max ? null : () => onChanged(to),
          style: IconButton.styleFrom(
            side: const BorderSide(color: AppTheme.softBorder),
            foregroundColor: AppTheme.primaryOrange,
          ),
          icon: Icon(icon, size: 18),
        );
    return Container(
      margin: const EdgeInsets.only(bottom: 8),
      padding: const EdgeInsets.fromLTRB(14, 2, 8, 2),
      decoration: _box(radius: 14),
      child: Row(
        children: [
          Icon(icon, color: AppTheme.primaryOrange, size: 22),
          const SizedBox(width: 12),
          Expanded(child: Text(label, style: AppTypography.bodySmall())),
          button(Icons.remove_rounded, 'Fewer', value - 1),
          SizedBox(
            width: 32,
            child: Text(
              '$value',
              textAlign: TextAlign.center,
              style: AppTypography.itemTitle(),
            ),
          ),
          button(Icons.add_rounded, 'More', value + 1),
        ],
      ),
    );
  }

  Widget _summary(TripCartItem item) => Row(
        children: [
          BuddyAvatar(_buddy, size: 48, showTick: false),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(item.title, style: AppTypography.itemTitleSmall()),
                Text(
                  '${_date == _today ? 'Today, ' : ''}${item.dateLabel} • '
                  '${item.timeslot}',
                  style: AppTypography.caption(color: AppTheme.slateText),
                ),
                Text(
                  item.guestSummary,
                  style: AppTypography.caption(color: AppTheme.slateText),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          Column(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: [
              Text(
                rupees(item.totalPrice),
                style: AppTypography.priceLarge(color: AppTheme.darkNavy),
              ),
              Text(
                'for ${item.package!.hoursLabel}',
                style: AppTypography.caption(color: AppTheme.slateText),
              ),
            ],
          ),
        ],
      );
}
