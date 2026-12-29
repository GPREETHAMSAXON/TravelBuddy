import '../api/config.dart';

/// What the user agrees to at sign-up.
class Consents {
  static Map<String, String> get current => {
        'termsVersion': AppConfig.termsVersion,
        'privacyVersion': AppConfig.privacyVersion,
      };
}
