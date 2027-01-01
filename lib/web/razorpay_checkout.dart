/// Razorpay Checkout for the website. The apps use the razorpay_flutter
/// plugin (lib/services/payments.dart); browsers use Razorpay's checkout.js,
/// which web/index.html loads.
library;

export 'razorpay_checkout_stub.dart' if (dart.library.js_interop) 'razorpay_checkout_web.dart';
