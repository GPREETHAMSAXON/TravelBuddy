/// The signed-in buddy's own record, including details travellers never see.
class BuddyAccount {
  const BuddyAccount({
    this.name = '',
    this.email = '',
    this.phone = '',
    this.photo = '',
    this.city = '',
    this.state = '',
    this.areas = const [],
    this.languages = const [],
    this.interests = const [],
    this.experience = '',
    this.about = '',
    this.days = const [],
    this.verification = 'pending',
    this.verificationNote = '',
    this.idType = '',
    this.identitySent = false,
    this.hourlyRate,
    this.halfDayRate,
    this.fullDayRate,
    this.photos = const [],
    this.headline = '',
    this.quote = '',
    this.education = '',
    this.travelsWith = '',
    this.birthday,
    this.highlights = const [],
  });

  factory BuddyAccount.fromJson(Map<String, dynamic> json) {
    String text(String key) => (json[key] as String? ?? '').trim();
    List<String> list(String key) =>
        [...(json[key] as List? ?? const []).cast<String>()];
    return BuddyAccount(
      name: text('full_name'),
      email: text('email'),
      phone: text('phone_number'),
      photo: text('avatar_url'),
      city: text('city'),
      state: text('state'),
      areas: list('areas_covered'),
      languages: list('languages'),
      interests: list('interests'),
      experience: text('guide_experience'),
      about: text('about'),
      days: list('available_days'),
      verification: text('verification_status'),
      verificationNote: text('verification_note'),
      idType: text('id_type'),
      identitySent: json['id_submitted_at'] != null,
      hourlyRate: json['hourly_rate'] as int?,
      halfDayRate: json['half_day_rate'] as int?,
      fullDayRate: json['full_day_rate'] as int?,
      photos: list('photo_paths'),
      headline: text('headline'),
      quote: text('quote'),
      education: text('education'),
      travelsWith: text('travels_with'),
      birthday: DateTime.tryParse(text('date_of_birth')),
      highlights: list('highlights'),
    );
  }

  final String name;
  final String email;
  final String phone;
  final String photo;
  final String city;
  final String state;
  final List<String> areas;
  final List<String> languages;
  final List<String> interests;
  final String experience;
  final String about;

  /// 'Mon' to 'Sun'. Empty means any day.
  final List<String> days;

  /// 'pending', 'verified' or 'rejected', decided in the admin panel.
  final String verification;
  final String verificationNote;

  /// The government ID that was sent, such as 'Passport'.
  final String idType;

  /// The photos of the ID and the selfie have been sent.
  final bool identitySent;

  /// Whole rupees, or null if the buddy does not offer it.
  final int? hourlyRate;
  final int? halfDayRate;
  final int? fullDayRate;

  /// Paths in the buddy-photos bucket, the main photo first.
  final List<String> photos;
  final String headline;
  final String quote;
  final String education;
  final String travelsWith;

  /// Travellers only see the age.
  final DateTime? birthday;
  final List<String> highlights;

  bool get isVerified => verification == 'verified';

  /// Has everything the team needs to review the buddy.
  bool get isComplete =>
      name.isNotEmpty &&
      phone.isNotEmpty &&
      city.isNotEmpty &&
      languages.isNotEmpty;

  String get firstName => name.split(RegExp(r'\s+')).first;

  String get statusTitle => switch (verification) {
        'verified' => 'You are live',
        'rejected' => 'Not approved yet',
        _ => 'Under review',
      };

  String get statusText => switch (verification) {
        'verified' =>
          'Travellers can see your profile and choose you for their trips.',
        'rejected' => verificationNote.isNotEmpty
            ? verificationNote
            : 'Please check your details and ID photos, then send them again.',
        _ => 'Our team is checking your profile. Travellers will see you '
            'once it is approved.',
      };
}
