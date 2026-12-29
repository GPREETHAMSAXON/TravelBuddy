import 'api_client.dart';

/// One item of a reference list (a language, an interest, a country…).
class RefOption {
  RefOption(this.code, this.label);
  final String code;
  final String label;
}

/// The onboarding lists from GET /v1/reference/onboarding. The screens show
/// English labels; the API stores codes. This translates between them.
class Reference {
  Reference(this._lists);

  /// Keys: languages, interests, backgrounds, purposes, stayDurations,
  /// experience, genders, countries, tripDurations, cities.
  final Map<String, List<RefOption>> _lists;

  List<RefOption> list(String kind) => _lists[kind] ?? const [];

  /// The code for a label shown on a screen ("1 – 3 Years" → one_to_three_years).
  /// Labels are compared loosely (case, spaces, dash types).
  String? code(String kind, String label) {
    final want = _norm(label);
    for (final o in list(kind)) {
      if (_norm(o.label) == want || o.code == label) return o.code;
    }
    return null;
  }

  /// Codes for several labels; unknown labels are left out.
  List<String> codes(String kind, Iterable<String> labels) =>
      labels.map((l) => code(kind, l)).whereType<String>().toList();

  String? label(String kind, String? code) {
    if (code == null) return null;
    for (final o in list(kind)) {
      if (o.code == code) return o.label;
    }
    return null;
  }

  List<String> labels(String kind, Iterable<String> codes) =>
      codes.map((c) => label(kind, c)).whereType<String>().toList();

  static String _norm(String s) =>
      s.toLowerCase().replaceAll(RegExp(r'[‐-―-]'), '-').replaceAll(RegExp(r'\s+'), ' ').trim();

  static Reference? _cache;

  /// Loads the lists once per app run, always in English, because the
  /// screens' labels are English.
  static Future<Reference> load(ApiClient api) async {
    final cached = _cache;
    if (cached != null) return cached;
    final j = (await api.get('/v1/reference/onboarding', query: {'lang': 'en'}, auth: false) as Map)
        .cast<String, dynamic>();
    final lists = <String, List<RefOption>>{};
    j.forEach((kind, value) {
      if (value is! List) return;
      lists[kind] = [
        for (final o in value)
          if (o is Map)
            RefOption((o['code'] ?? o['slug']) as String, (o['label'] ?? o['name']) as String),
      ];
    });
    return _cache = Reference(lists);
  }
}
