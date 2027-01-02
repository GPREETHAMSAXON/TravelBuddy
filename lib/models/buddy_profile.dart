import '../supabase/supabase_config.dart';
import 'buddy_package.dart';

/// A verified local buddy a traveller can choose. Contact details are never
/// sent to the app.
class BuddyProfile {
  const BuddyProfile({
    required this.id,
    required this.name,
    this.photo = '',
    this.city = '',
    this.place = '',
    this.areas = const [],
    this.languages = const [],
    this.interests = const [],
    this.experience = '',
    this.about = '',
    this.days = const [],
    this.hourlyRate,
    this.halfDayRate,
    this.fullDayRate,
    this.photos = const [],
    this.headline = '',
    this.quote = '',
    this.education = '',
    this.travelsWith = '',
    this.highlights = const [],
    this.age,
    this.rating,
    this.reviewCount = 0,
    this.tripCount = 0,
  });

  /// The web address of a photo in the buddy-photos bucket.
  static String photoUrl(String path) =>
      '${SupabaseEnvConfig.url}/storage/v1/object/public/buddy-photos/$path';

  factory BuddyProfile.fromJson(Map<String, dynamic> json) {
    String text(String key) => (json[key] as String? ?? '').trim();
    List<String> list(String key) =>
        [...(json[key] as List? ?? const []).cast<String>()];
    return BuddyProfile(
      id: json['id'] as String,
      name: text('full_name'),
      photo: text('avatar_url'),
      city: text('city'),
      place: [text('city'), text('state')]
          .where((part) => part.isNotEmpty)
          .join(', '),
      areas: list('areas_covered'),
      languages: list('languages'),
      interests: list('interests'),
      experience: text('guide_experience'),
      about: text('about'),
      days: list('available_days'),
      hourlyRate: json['hourly_rate'] as int?,
      halfDayRate: json['half_day_rate'] as int?,
      fullDayRate: json['full_day_rate'] as int?,
      photos: [for (final path in list('photo_paths')) photoUrl(path)],
      headline: text('headline'),
      quote: text('quote'),
      education: text('education'),
      travelsWith: text('travels_with'),
      highlights: list('highlights'),
      age: json['age'] as int?,
      rating: (json['rating'] as num?)?.toDouble(),
      reviewCount: json['review_count'] as int? ?? 0,
      tripCount: json['trip_count'] as int? ?? 0,
    );
  }

  final String id;
  final String name;

  /// A web address, or empty.
  final String photo;
  final String city;

  /// The city and state.
  final String place;
  final List<String> areas;
  final List<String> languages;
  final List<String> interests;
  final String experience;
  final String about;

  /// 'Mon' to 'Sun'. Empty means any day.
  final List<String> days;

  /// Whole rupees for the whole group. Null if the buddy does not offer it.
  final int? hourlyRate;
  final int? halfDayRate;
  final int? fullDayRate;

  /// Web addresses, the main photo first. May be empty while [photo] is not.
  final List<String> photos;

  /// For example 'Local Guide & Trekker'.
  final String headline;
  final String quote;
  final String education;
  final String travelsWith;
  final List<String> highlights;
  final int? age;

  /// The average of [reviewCount] reviews, or null without any.
  final double? rating;
  final int reviewCount;
  final int tripCount;

  /// The price of a package, for one hour when it is hourly.
  int? rateOf(BuddyPackageType type) => switch (type) {
        BuddyPackageType.hourly => hourlyRate,
        BuddyPackageType.halfDay => halfDayRate,
        BuddyPackageType.fullDay => fullDayRate,
      };

  /// Can be booked by the hour or day, and not only added to a trip.
  bool get hasPackages =>
      BuddyPackageType.values.any((type) => rateOf(type) != null);

  bool worksOn(DateTime date) =>
      days.isEmpty || days.contains(weekdayLabel(date));

  static String weekdayLabel(DateTime date) => const [
        'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun', //
      ][date.weekday - 1];

  String get firstName => name.split(RegExp(r'\s+')).first;

  String get initials => name
      .split(RegExp(r'\s+'))
      .where((part) => part.isNotEmpty)
      .take(2)
      .map((part) => String.fromCharCode(part.runes.first).toUpperCase())
      .join();
}
