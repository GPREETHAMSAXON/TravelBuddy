import 'dart:convert';

import 'package:flutter/foundation.dart';

import '../models/buddy_account.dart';
import 'app_functions.dart';

typedef BuddySender = Future<Map<String, dynamic>> Function(
    Map<String, Object?> body);

/// The signed-in buddy's own profile, kept in Supabase.
class BuddyService extends ChangeNotifier {
  BuddyService({required BuddySender send}) : _send = send;

  static BuddyService instance = BuddyService(
    send: (body) => AppFunctions.post(
      'app-buddy',
      body,
      // Photos take a while on a slow connection.
      limit: const {'identity', 'add_photo'}.contains(body['action'])
          ? const Duration(minutes: 2)
          : null,
    ),
  );

  final BuddySender _send;

  BuddyAccount? _account;
  String? _error;

  /// Changes on sign-out, so a late reply cannot show someone else's profile.
  int _session = 0;

  /// Null until the profile has been loaded.
  BuddyAccount? get account => _account;

  /// Why the latest attempt to load the profile failed.
  String? get error => _error;

  /// Loads the profile. The first time, this creates the buddy's record.
  Future<void> load() async {
    final session = _session;
    if (_error != null) {
      _error = null;
      notifyListeners();
    }
    try {
      final reply = await _send({'action': 'get'});
      if (session != _session) return;
      _account = BuddyAccount.fromJson(reply['buddy'] as Map<String, dynamic>);
    } catch (error) {
      debugPrint('Buddy profile could not be loaded: $error');
      if (session != _session) return;
      _error = messageFor(error) ??
          'Your buddy profile could not be loaded. Check your internet '
              'connection and try again.';
    }
    notifyListeners();
  }

  /// Saves the profile. Throws if it was not saved.
  Future<void> save(Map<String, Object?> profile) =>
      _update({'action': 'save', 'profile': profile});

  /// Sends the photos for the team to check. Throws if they were not saved.
  Future<void> sendIdentity({
    required String idType,
    required Uint8List front,
    required Uint8List? back,
    required Uint8List selfie,
  }) =>
      _update({
        'action': 'identity',
        'id_type': idType,
        'front': base64Encode(front),
        'back': back == null ? null : base64Encode(back),
        'selfie': base64Encode(selfie),
      });

  /// Changes the photos travellers see. Each throws if it was not saved.
  Future<void> addPhoto(Uint8List photo) =>
      _update({'action': 'add_photo', 'photo': base64Encode(photo)});
  Future<void> removePhoto(String path) =>
      _update({'action': 'remove_photo', 'path': path});
  Future<void> makeMainPhoto(String path) =>
      _update({'action': 'main_photo', 'path': path});

  Future<void> _update(Map<String, Object?> body) async {
    final session = _session;
    final reply = await _send(body);
    if (session != _session) return;
    _account = BuddyAccount.fromJson(reply['buddy'] as Map<String, dynamic>);
    notifyListeners();
  }

  /// The server's own explanation, when it gave one.
  static String? messageFor(Object error) =>
      error is AppFunctionConflict ? error.message : null;

  void clear() {
    _session++;
    _account = null;
    _error = null;
    notifyListeners();
  }
}
