/// What Checkout hands back after a successful payment.
class WebCheckoutResult {
  const WebCheckoutResult({required this.orderId, required this.paymentId, required this.signature});
  final String orderId;
  final String paymentId;
  final String signature;
}

/// A failed payment (not a closed Checkout).
class WebCheckoutError implements Exception {
  const WebCheckoutError(this.message);
  final String message;
}

/// Only the website opens checkout.js; the apps never call this.
Future<WebCheckoutResult?> openWebCheckout(Map<String, Object?> options) =>
    throw UnsupportedError('Razorpay web checkout runs only on the website.');
