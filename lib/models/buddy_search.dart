import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'buddy_profile.dart';

/// Something a traveller can look for in a buddy, matched to the interests
/// buddies choose for themselves.
enum BuddyPreference {
  beaches('Nature & Beaches', ['beach', 'nature']),
  photography('Photography', ['photo']),
  food('Food Exploration', ['food']),
  adventure('Adventure Activities', ['adventur', 'trek']),
  heritage('Heritage & Culture', ['heritage', 'cultur']),
  nightLife('Night Life', ['night']);

  const BuddyPreference(this.label, this._words);

  final String label;
  final List<String> _words;

  bool matches(String interest) =>
      _words.any(interest.toLowerCase().contains);
}

enum BuddySort {
  match('Best match'),
  experience('Most experienced'),
  saved('Saved first'),
  name('Name A to Z');

  const BuddySort(this.label);

  final String label;
}

/// What the traveller is looking for on the Buddies tab, and who they picked.
/// Kept while they move between tabs. Only saved buddies outlive the app.
class BuddySearch extends ChangeNotifier {
  BuddySearch._();

  static final BuddySearch instance = BuddySearch._();

  static const _savedKey = 'buddies.saved';

  final preferences = <BuddyPreference>{};
  final languages = <String>{};
  final _saved = <String>{};
  String? _city;
  BuddySort _sort = BuddySort.match;
  BuddyProfile? _chosen;
  bool _read = false;

  /// Null shows buddies from every city.
  String? get city => _city;
  set city(String? value) => _set(() => _city = value);

  BuddySort get sort => _sort;
  set sort(BuddySort value) => _set(() => _sort = value);

  /// The buddy to suggest when the traveller sets up a trip.
  BuddyProfile? get chosen => _chosen;
  set chosen(BuddyProfile? value) => _set(() => _chosen = value);

  void _set(VoidCallback change) {
    change();
    notifyListeners();
  }

  void togglePreference(BuddyPreference preference) => _set(() {
        if (!preferences.remove(preference)) preferences.add(preference);
      });

  void toggleLanguage(String language) => _set(() {
        if (!languages.remove(language)) languages.add(language);
      });

  void clearPreferences() => _set(() {
        preferences.clear();
        languages.clear();
      });

  bool isSaved(BuddyProfile buddy) => _saved.contains(buddy.id);

  Future<void> loadSaved() async {
    if (_read) return;
    _read = true;
    try {
      final saved =
          (await SharedPreferences.getInstance()).getStringList(_savedKey);
      if (saved != null && saved.isNotEmpty) _set(() => _saved.addAll(saved));
    } catch (error) {
      debugPrint('Saved buddies could not be read: $error');
    }
  }

  Future<void> toggleSaved(BuddyProfile buddy) {
    _set(() {
      if (!_saved.remove(buddy.id)) _saved.add(buddy.id);
    });
    return _store();
  }

  Future<void> _store() async {
    try {
      await (await SharedPreferences.getInstance())
          .setStringList(_savedKey, _saved.toList());
    } catch (error) {
      debugPrint('Saved buddies could not be kept: $error');
    }
  }

  /// Forgets everything, so the next account starts fresh.
  Future<void> clear() {
    _set(() {
      preferences.clear();
      languages.clear();
      _saved.clear();
      _city = null;
      _sort = BuddySort.match;
      _chosen = null;
    });
    return _store();
  }

  bool matches(String interest) =>
      preferences.any((preference) => preference.matches(interest));

  int _score(BuddyProfile buddy) => preferences
      .where((preference) => buddy.interests.any(preference.matches))
      .length;

  /// '1 – 3 Years' counts as 1, and 'Less than 1 Year' as 0.
  static int _years(BuddyProfile buddy) {
    if (buddy.experience.toLowerCase().startsWith('less')) return 0;
    final number = RegExp(r'\d+').firstMatch(buddy.experience);
    return number == null ? -1 : int.tryParse(number[0]!) ?? -1;
  }

  /// The buddies to show, in order. Preferences rank buddies and never hide
  /// them; city and languages do.
  List<BuddyProfile> apply(List<BuddyProfile> buddies) {
    final shown = [
      for (final buddy in buddies)
        if ((_city == null || buddy.city == _city) &&
            (languages.isEmpty || buddy.languages.any(languages.contains)))
          buddy,
    ];
    int compare(BuddyProfile a, BuddyProfile b) => switch (_sort) {
          BuddySort.match => _score(b).compareTo(_score(a)),
          BuddySort.experience => _years(b).compareTo(_years(a)),
          BuddySort.saved => (isSaved(b) ? 1 : 0) - (isSaved(a) ? 1 : 0),
          BuddySort.name =>
            a.name.toLowerCase().compareTo(b.name.toLowerCase()),
        };
    // Ties keep the order the server gave.
    final indexed = shown.indexed.toList()
      ..sort((a, b) {
        final order = compare(a.$2, b.$2);
        return order != 0 ? order : a.$1.compareTo(b.$1);
      });
    return [for (final (_, buddy) in indexed) buddy];
  }
}
