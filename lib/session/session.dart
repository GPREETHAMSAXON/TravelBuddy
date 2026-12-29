import 'package:flutter/widgets.dart';

import '../api/api_client.dart';
import '../api/api_error.dart';
import '../api/auth_api.dart';
import '../api/config.dart';
import '../api/models.dart';
import '../api/token_store.dart';

enum SessionStatus { starting, offline, signedOut, signedIn }

/// Who is signed in. One instance for the whole app, reached with
/// `Session.of(context)`.
class Session extends ChangeNotifier {
  Session(this.api) : auth = AuthApi(api) {
    api.onSignedOut = _onServerSignedOut;
    api.onUserChanged = (u) {
      user = u;
      notifyListeners();
    };
  }

  /// The real app: secure storage and the configured server.
  factory Session.production() => Session(ApiClient(
        baseUrl: AppConfig.apiBaseUrl,
        tokens: SecureTokenStore(),
        logHttp: AppConfig.logHttp,
      ));

  final ApiClient api;
  final AuthApi auth;

  SessionStatus status = SessionStatus.starting;
  User? user;

  /// Set when the server ended the session (expired, signed out elsewhere,
  /// account suspended); the login screen explains it once.
  String? signedOutReason;

  bool get isSignedIn => status == SessionStatus.signedIn && user != null;

  /// At app start: resume the saved session if there is one.
  Future<void> start() async {
    status = SessionStatus.starting;
    notifyListeners();
    try {
      if (await api.refresh()) {
        user = await auth.me();
        status = SessionStatus.signedIn;
      } else {
        status = SessionStatus.signedOut;
      }
    } on ApiException catch (e) {
      // Keep the saved session: we may simply be offline.
      status = e.isNetwork || e.status >= 500 ? SessionStatus.offline : SessionStatus.signedOut;
    }
    notifyListeners();
  }

  Future<void> signIn(AuthResponse a) async {
    await api.setSession(a);
    user = a.user;
    signedOutReason = null;
    status = SessionStatus.signedIn;
    notifyListeners();
  }

  void setUser(User u) {
    user = u;
    notifyListeners();
  }

  Future<void> reloadUser() async => setUser(await auth.me());

  /// Runs before signing out, while the session still works (for example
  /// to unregister this device from push notifications).
  Future<void> Function()? beforeSignOut;

  /// Signs out on this device (or on every device).
  Future<void> signOut({bool everywhere = false}) async {
    try {
      await beforeSignOut?.call();
    } catch (_) {}
    try {
      if (everywhere) {
        await auth.logoutEverywhere();
      } else {
        final rt = await api.tokens.readRefreshToken();
        if (rt != null) await auth.logout(rt);
      }
    } on ApiException {
      // Sign out locally even if the server can't be reached.
    }
    await _clear(null);
  }

  /// After the account was deleted.
  Future<void> forget() => _clear(null);

  void _onServerSignedOut() {
    if (status == SessionStatus.signedIn) {
      _clear('You were signed out. Please sign in again.');
    }
  }

  Future<void> _clear(String? reason) async {
    await api.clearSession();
    user = null;
    signedOutReason = reason;
    status = SessionStatus.signedOut;
    notifyListeners();
  }

  static Session of(BuildContext context, {bool listen = false}) {
    final scope = listen
        ? context.dependOnInheritedWidgetOfExactType<SessionScope>()
        : context.getInheritedWidgetOfExactType<SessionScope>();
    assert(scope != null, 'No SessionScope above this widget');
    return scope!.notifier!;
  }
}

class SessionScope extends InheritedNotifier<Session> {
  const SessionScope({super.key, required Session session, required super.child}) : super(notifier: session);
}
