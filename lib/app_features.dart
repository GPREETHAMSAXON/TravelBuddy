/// Switches for parts of the app that can be shown or hidden.
class AppFeatures {
  AppFeatures._();

  /// Shows the Buddy Portal choice on the login screen and restores remembered
  /// Buddy sessions. Set to false for a traveller-only app.
  static const bool buddyPortal = true;

  /// Shows "New to Travel Buddy?" on the Buddy login, which opens the Buddy
  /// registration screens.
  static const bool buddySignUp = false;

  /// Shows trip prices, promo codes and the payment choice. While false, a
  /// trip is reviewed and confirmed without a price or a payment method.
  static const bool tripPricing = false;
}
