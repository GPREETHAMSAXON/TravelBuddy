import 'package:flutter/material.dart';

import '../models/buddy_account.dart';
import '../services/buddy_service.dart';
import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import '../widgets/buddy_photos_editor.dart';
import '../widgets/gradient_button.dart';
import '../widgets/login_input_field.dart';
import 'book_buddy_screen.dart';
import 'buddy_home.dart';

const _cities = [
  'Visakhapatnam',
  'Hyderabad',
  'Vijayawada',
  'Tirupati',
  'Bengaluru',
  'Chennai',
  'Kochi',
  'Goa',
  'Mumbai',
];
const _languages = [
  'Telugu',
  'English',
  'Hindi',
  'Tamil',
  'Kannada',
  'Malayalam',
];
const _areas = [
  'Rushikonda Beach',
  'Kailasagiri',
  'Bheemili Beach',
  "Dolphin's Nose",
  'Submarine Museum',
  'Tenneti Park',
];
const _interests = [
  'Beaches',
  'Food',
  'Heritage',
  'Adventure',
  'Nature',
  'Photography',
  'Culture',
  'Night Life',
];
const _experience = [
  'Less than 1 Year',
  '1 – 3 Years',
  '3 – 5 Years',
  '5+ Years',
];
const _travelsWith = ['Solo', 'Group', 'Solo / Group'];
// The server and the traveller's view of a profile use the same list.
const _highlights = [
  'Local Insights',
  'Safe & Friendly',
  'Flexible Itineraries',
  'Great Photos',
  'Food Lover',
  'Family Friendly',
];
const _days = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];

/// Where a buddy fills in or changes the profile travellers will see.
class BuddyProfileFormScreen extends StatefulWidget {
  const BuddyProfileFormScreen({
    super.key,
    required this.account,
    this.firstTime = false,
  });

  final BuddyAccount account;

  /// The portal stays closed until the profile is saved.
  final bool firstTime;

  @override
  State<BuddyProfileFormScreen> createState() => _BuddyProfileFormScreenState();
}

class _BuddyProfileFormScreenState extends State<BuddyProfileFormScreen> {
  late final _name = TextEditingController(text: widget.account.name);
  late final _phone = TextEditingController(text: widget.account.phone);
  late final _city = TextEditingController(text: widget.account.city);
  late final _state = TextEditingController(text: widget.account.state);
  late final _about = TextEditingController(text: widget.account.about);
  late List<String> _chosenLanguages = widget.account.languages;
  late List<String> _chosenAreas = widget.account.areas;
  late List<String> _chosenInterests = widget.account.interests;
  late List<String> _chosenDays = widget.account.days;
  late String _chosenExperience = widget.account.experience;
  late final _headline = TextEditingController(text: widget.account.headline);
  late final _education =
      TextEditingController(text: widget.account.education);
  late final _quote = TextEditingController(text: widget.account.quote);
  late final _hourly = _rateField(widget.account.hourlyRate);
  late final _halfDay = _rateField(widget.account.halfDayRate);
  late final _fullDay = _rateField(widget.account.fullDayRate);
  late String _chosenTravelsWith = widget.account.travelsWith;
  late List<String> _chosenHighlights = widget.account.highlights;
  late DateTime? _birthday = widget.account.birthday;
  bool _saving = false;

  static TextEditingController _rateField(int? rate) =>
      TextEditingController(text: rate?.toString() ?? '');

  static int? _rate(TextEditingController field) =>
      int.tryParse(field.text.replaceAll(RegExp(r'[,\s₹]'), ''));

  @override
  void dispose() {
    for (final field in [
      _name, _phone, _city, _state, _about, _headline, _education, _quote, //
      _hourly, _halfDay, _fullDay,
    ]) {
      field.dispose();
    }
    super.dispose();
  }

  String? get _problem {
    if (_name.text.trim().isEmpty) return 'Enter your full name.';
    if (!RegExp(r'^\+?[0-9][0-9 ()-]{6,19}$').hasMatch(_phone.text.trim())) {
      return 'Enter a valid mobile number.';
    }
    if (_city.text.trim().isEmpty) return 'Choose or enter your city.';
    if (_chosenLanguages.isEmpty) return 'Choose at least one language.';
    for (final (name, field, most) in [
      ('headline', _headline, 60),
      ('education', _education, 60),
      ('message to travellers', _quote, 120),
    ]) {
      if (field.text.trim().length > most) {
        return 'Keep your $name under $most letters.';
      }
    }
    for (final field in [_hourly, _halfDay, _fullDay]) {
      if (field.text.trim().isEmpty) continue;
      final rate = _rate(field);
      if (rate == null || rate < 50 || rate > 100000) {
        return 'Enter prices between ₹50 and ₹1,00,000, or leave them empty.';
      }
    }
    return null;
  }

  Future<void> _pickBirthday() async {
    final now = DateTime.now();
    final adult = DateTime(now.year - 18, now.month, now.day - 1);
    final picked = await showDatePicker(
      context: context,
      initialDate: _birthday ?? DateTime(adult.year - 7),
      firstDate: DateTime(1930),
      lastDate: adult,
      initialDatePickerMode: DatePickerMode.year,
      helpText: 'Date of birth',
    );
    if (picked != null && mounted) setState(() => _birthday = picked);
  }

  Future<void> _save() async {
    FocusScope.of(context).unfocus();
    final problem = _problem;
    if (problem != null) return _say(problem);
    setState(() => _saving = true);
    try {
      await BuddyService.instance.save({
        'full_name': _name.text.trim(),
        'phone_number': _phone.text.trim(),
        'city': _city.text.trim(),
        'state': _state.text.trim(),
        'languages': _chosenLanguages,
        'areas_covered': _chosenAreas,
        'interests': _chosenInterests,
        'guide_experience': _chosenExperience,
        'about': _about.text.trim(),
        'available_days': _chosenDays,
        'hourly_rate': _rate(_hourly),
        'half_day_rate': _rate(_halfDay),
        'full_day_rate': _rate(_fullDay),
        'headline': _headline.text.trim(),
        'quote': _quote.text.trim(),
        'education': _education.text.trim(),
        'travels_with': _chosenTravelsWith.isEmpty ? null : _chosenTravelsWith,
        'date_of_birth': _birthday == null
            ? null
            : '${_birthday!.year}-${'${_birthday!.month}'.padLeft(2, '0')}-'
                '${'${_birthday!.day}'.padLeft(2, '0')}',
        'highlights': _chosenHighlights,
      });
      // The first time, the next step replaces this screen on its own.
      if (!mounted || widget.firstTime) return;
      _say('Profile saved.');
      Navigator.of(context).pop();
    } catch (error) {
      if (!mounted) return;
      setState(() => _saving = false);
      _say(BuddyService.messageFor(error) ??
          'Your profile was not saved. Check your internet connection and '
              'try again.');
    }
  }

  void _say(String message) => ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(
      SnackBar(
        content: Text(
          message,
          style: AppTypography.notification(color: Colors.white),
        ),
        backgroundColor: AppTheme.darkNavy,
        behavior: SnackBarBehavior.floating,
        // Above the save button.
        margin: const EdgeInsets.fromLTRB(16, 0, 16, 84),
      ),
    );

  @override
  Widget build(BuildContext context) {
    final verified = widget.account.isVerified;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(
        backgroundColor: AppTheme.creamBg,
        surfaceTintColor: Colors.transparent,
        foregroundColor: AppTheme.darkNavy,
        automaticallyImplyLeading: !widget.firstTime,
        title: Text(
          widget.firstTime ? 'Set Up Your Profile' : 'Edit Profile',
          style: AppTypography.sectionTitle(),
        ),
        actions: [
          if (widget.firstTime)
            TextButton(
              onPressed: _saving ? null : () => signOutBuddy(context),
              child: Text(
                'Sign Out',
                style: AppTypography.buttonSmall(color: AppTheme.slateText),
              ),
            ),
        ],
      ),
      body: SafeArea(
        child: Column(
          children: [
            Expanded(
              child: SingleChildScrollView(
                padding: const EdgeInsets.fromLTRB(20, 4, 20, 24),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Text(
                      'Travellers see your name, photo and the details below '
                      'once our team approves you. Your mobile number and '
                      'email stay private.',
                      style: AppTypography.bodySmall(color: AppTheme.slateText),
                    ),
                    _heading('Profile Photos'),
                    BuddyPhotosEditor(onProblem: _say),
                    const SizedBox(height: 6),
                    Text(
                      'Photos are saved right away. Tap one to change it.',
                      style: AppTypography.caption(color: AppTheme.slateText),
                    ),
                    _heading('Your Details', required: true),
                    if (verified)
                      _LockedName(widget.account.name)
                    else
                      LoginInputField(
                        label: 'Full Name',
                        hint: 'Enter your full name',
                        icon: Icons.person_outline_rounded,
                        controller: _name,
                        keyboardType: TextInputType.name,
                      ),
                    const SizedBox(height: 12),
                    LoginInputField(
                      label: 'Mobile Number',
                      hint: '+91 98765 43210',
                      icon: Icons.phone_outlined,
                      controller: _phone,
                      keyboardType: TextInputType.phone,
                    ),
                    _heading('City', required: true),
                    LoginInputField(
                      label: 'City',
                      hint: 'Choose below or type it',
                      icon: Icons.location_city_outlined,
                      controller: _city,
                    ),
                    const SizedBox(height: 12),
                    ListenableBuilder(
                      listenable: _city,
                      builder: (_, _) => _Choices(
                        options: _cities,
                        chosen: [_city.text.trim()],
                        showOthers: false,
                        onTap: (city) => _city.text = city,
                      ),
                    ),
                    const SizedBox(height: 12),
                    LoginInputField(
                      label: 'State',
                      hint: 'For example Andhra Pradesh',
                      icon: Icons.map_outlined,
                      controller: _state,
                      textInputAction: TextInputAction.done,
                    ),
                    _heading('Languages', required: true),
                    _Choices(
                      options: _languages,
                      chosen: _chosenLanguages,
                      addLabel: 'Add a language',
                      onTap: (item) => setState(() =>
                          _chosenLanguages = _toggle(_chosenLanguages, item)),
                    ),
                    _heading('Areas You Cover'),
                    _Choices(
                      options: _areas,
                      chosen: _chosenAreas,
                      addLabel: 'Add an area',
                      onTap: (item) => setState(
                          () => _chosenAreas = _toggle(_chosenAreas, item)),
                    ),
                    _heading('Interests'),
                    _Choices(
                      options: _interests,
                      chosen: _chosenInterests,
                      onTap: (item) => setState(() =>
                          _chosenInterests = _toggle(_chosenInterests, item)),
                    ),
                    _heading('Guide Experience'),
                    _Choices(
                      options: _experience,
                      chosen: [_chosenExperience],
                      onTap: (item) => setState(() => _chosenExperience =
                          _chosenExperience == item ? '' : item),
                    ),
                    _heading('Available Days'),
                    _Choices(
                      options: _days,
                      chosen: _chosenDays,
                      onTap: (item) => setState(() {
                        final days = _toggle(_chosenDays, item);
                        _chosenDays = _days.where(days.contains).toList();
                      }),
                    ),
                    const SizedBox(height: 6),
                    Text(
                      'Leave all days off if you are free any day.',
                      style: AppTypography.caption(color: AppTheme.slateText),
                    ),
                    _heading('Your Prices'),
                    Text(
                      'For the whole group. Travellers can book you by the '
                      'hour or day once you add a price. Leave out what you do '
                      'not offer.',
                      style: AppTypography.bodySmall(color: AppTheme.slateText),
                    ),
                    for (final (label, hint, field) in [
                      ('One Hour (₹)', 'For example 350', _hourly),
                      ('Half Day, 4 Hours (₹)', 'For example 1200', _halfDay),
                      ('Full Day, 8 Hours (₹)', 'For example 2200', _fullDay),
                    ]) ...[
                      const SizedBox(height: 12),
                      LoginInputField(
                        label: label,
                        hint: hint,
                        icon: Icons.currency_rupee_rounded,
                        controller: field,
                        keyboardType: TextInputType.number,
                      ),
                    ],
                    _heading('More About You'),
                    LoginInputField(
                      label: 'Headline',
                      hint: 'For example Local Guide & Trekker',
                      icon: Icons.badge_outlined,
                      controller: _headline,
                    ),
                    const SizedBox(height: 12),
                    LoginInputField(
                      label: 'Education',
                      hint: 'For example Graduate',
                      icon: Icons.school_outlined,
                      controller: _education,
                    ),
                    const SizedBox(height: 12),
                    LoginInputField(
                      label: 'Your Message to Travellers',
                      hint: 'One short line',
                      icon: Icons.format_quote_rounded,
                      controller: _quote,
                      textInputAction: TextInputAction.done,
                    ),
                    const SizedBox(height: 12),
                    ListTile(
                      onTap: _pickBirthday,
                      contentPadding:
                          const EdgeInsets.symmetric(horizontal: 16),
                      tileColor: AppTheme.inputBg,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(20),
                        side: const BorderSide(color: AppTheme.softBorder),
                      ),
                      leading: const Icon(
                        Icons.cake_outlined,
                        color: AppTheme.primaryOrange,
                      ),
                      title: Text(
                        _birthday == null
                            ? 'Date of Birth'
                            : BookBuddyScreen.dateLabel(_birthday!),
                        style: AppTypography.input(color: AppTheme.darkNavy),
                      ),
                      subtitle: Text(
                        'Travellers only see your age.',
                        style: AppTypography.caption(color: AppTheme.slateText),
                      ),
                      trailing: _birthday == null
                          ? null
                          : IconButton(
                              tooltip: 'Remove date of birth',
                              onPressed: () => setState(() => _birthday = null),
                              icon: const Icon(Icons.close_rounded),
                            ),
                    ),
                    _heading('Traveling With'),
                    _Choices(
                      options: _travelsWith,
                      chosen: [_chosenTravelsWith],
                      onTap: (item) => setState(() => _chosenTravelsWith =
                          _chosenTravelsWith == item ? '' : item),
                    ),
                    _heading('Why Travel with You?'),
                    _Choices(
                      options: _highlights,
                      chosen: _chosenHighlights,
                      onTap: (item) => setState(() =>
                          _chosenHighlights = _toggle(_chosenHighlights, item)),
                    ),
                    _heading('About You'),
                    TextField(
                      controller: _about,
                      minLines: 4,
                      maxLines: 8,
                      maxLength: 2000,
                      textCapitalization: TextCapitalization.sentences,
                      cursorColor: AppTheme.primaryOrange,
                      style: AppTypography.input(color: AppTheme.darkNavy),
                      decoration: InputDecoration(
                        filled: true,
                        fillColor: AppTheme.inputBg,
                        counterText: '',
                        hintText: 'What do you enjoy showing travellers?',
                        hintStyle:
                            AppTypography.input(color: AppTheme.lightSlate),
                        enabledBorder: _border(AppTheme.softBorder),
                        focusedBorder: _border(AppTheme.primaryOrange),
                      ),
                    ),
                  ],
                ),
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(20, 8, 20, 16),
              child: GradientButton(
                text: _saving
                    ? 'Saving...'
                    : widget.firstTime
                        ? 'Save and Continue'
                        : 'Save Profile',
                isLoading: _saving,
                onPressed: _save,
              ),
            ),
          ],
        ),
      ),
    );
  }

  static List<String> _toggle(List<String> list, String item) =>
      list.contains(item)
          ? [...list.where((other) => other != item)]
          : [...list, item];

  static OutlineInputBorder _border(Color color) => OutlineInputBorder(
        borderRadius: BorderRadius.circular(20),
        borderSide: BorderSide(color: color, width: 1.2),
      );

  Widget _heading(String text, {bool required = false}) => Padding(
        padding: const EdgeInsets.only(top: 24, bottom: 10),
        child: Text.rich(
          TextSpan(
            text: text,
            children: [
              if (required)
                const TextSpan(
                  text: ' *',
                  style: TextStyle(color: AppTheme.primaryRed),
                ),
            ],
          ),
          style: AppTypography.sectionTitle(),
        ),
      );
}

/// The name was checked by the team, so only they can change it.
class _LockedName extends StatelessWidget {
  const _LockedName(this.name);

  final String name;

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.all(16),
        decoration: BoxDecoration(
          color: AppTheme.offWhite,
          borderRadius: BorderRadius.circular(20),
          border: Border.all(color: AppTheme.softBorder),
        ),
        child: Row(
          children: [
            const Icon(
              Icons.lock_outline_rounded,
              color: AppTheme.slateText,
              size: 20,
            ),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    name,
                    style: AppTypography.input(color: AppTheme.darkNavy),
                  ),
                  Text(
                    'Your approved name. Contact support to change it.',
                    style: AppTypography.caption(color: AppTheme.slateText),
                  ),
                ],
              ),
            ),
          ],
        ),
      );
}

/// Chips to choose from. Chosen items that are not in [options] are shown too.
class _Choices extends StatelessWidget {
  const _Choices({
    required this.options,
    required this.chosen,
    required this.onTap,
    this.addLabel,
    this.showOthers = true,
  });

  final List<String> options;
  final List<String> chosen;
  final ValueChanged<String> onTap;

  /// Lets the buddy type an item of their own.
  final String? addLabel;
  final bool showOthers;

  Future<void> _add(BuildContext context) async {
    final typed = await showDialog<String>(
      context: context,
      builder: (_) => _AddDialog(addLabel!),
    );
    final item = typed?.trim() ?? '';
    if (item.isEmpty) return;
    bool same(String other) => other.toLowerCase() == item.toLowerCase();
    if (chosen.any(same)) return;
    onTap(options.firstWhere(same, orElse: () => item));
  }

  @override
  Widget build(BuildContext context) {
    final items = [
      ...options,
      if (showOthers)
        ...chosen.where((item) => item.isNotEmpty && !options.contains(item)),
    ];
    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: [
        for (final item in items) _chip(item, chosen.contains(item), () => onTap(item)),
        // The server accepts up to 30.
        if (addLabel != null && chosen.length < 30)
          _chip('+ $addLabel', false, () => _add(context), color: AppTheme.primaryOrange),
      ],
    );
  }

  Widget _chip(String text, bool on, VoidCallback onTap, {Color? color}) =>
      Semantics(
        button: true,
        selected: on,
        child: GestureDetector(
          onTap: onTap,
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
            decoration: BoxDecoration(
              gradient: on ? AppTheme.primaryGradient : null,
              color: on ? null : AppTheme.inputBg,
              borderRadius: BorderRadius.circular(20),
              border: Border.all(
                color: on ? Colors.transparent : AppTheme.softBorder,
              ),
            ),
            child: Text(
              text,
              style: AppTypography.label(
                color: on ? Colors.white : color ?? AppTheme.darkNavy,
              ),
            ),
          ),
        ),
      );
}

class _AddDialog extends StatefulWidget {
  const _AddDialog(this.title);

  final String title;

  @override
  State<_AddDialog> createState() => _AddDialogState();
}

class _AddDialogState extends State<_AddDialog> {
  final _text = TextEditingController();

  @override
  void dispose() {
    _text.dispose();
    super.dispose();
  }

  void _done() => Navigator.pop(context, _text.text);

  @override
  Widget build(BuildContext context) => AlertDialog(
        backgroundColor: AppTheme.offWhite,
        title: Text(widget.title, style: AppTypography.sectionTitle()),
        content: TextField(
          controller: _text,
          autofocus: true,
          maxLength: 60,
          textCapitalization: TextCapitalization.words,
          style: AppTypography.input(),
          decoration: const InputDecoration(counterText: ''),
          onSubmitted: (_) => _done(),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: Text(
              'Cancel',
              style: AppTypography.button(color: AppTheme.slateText),
            ),
          ),
          TextButton(
            onPressed: _done,
            child: Text(
              'Add',
              style: AppTypography.button(color: AppTheme.primaryOrange),
            ),
          ),
        ],
      );
}
