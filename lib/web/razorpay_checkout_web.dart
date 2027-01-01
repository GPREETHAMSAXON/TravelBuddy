import 'dart:async';
import 'dart:js_interop';
import 'dart:js_interop_unsafe';

import 'razorpay_checkout_stub.dart' show WebCheckoutError, WebCheckoutResult;

export 'razorpay_checkout_stub.dart' show WebCheckoutError, WebCheckoutResult;

/// Opens Razorpay's checkout.js with [options] (the same ones the app's
/// plugin gets). Returns the result, null when the traveller closes it, or
/// throws [WebCheckoutError] when the payment fails.
Future<WebCheckoutResult?> openWebCheckout(Map<String, Object?> options) {
  final ctor = globalContext['Razorpay'];
  if (ctor.isUndefinedOrNull) {
    throw const WebCheckoutError('The payment page could not load. Check your connection and try again.');
  }
  final done = Completer<WebCheckoutResult?>();
  String text(JSObject o, String key) => (o[key]?.dartify() as String?) ?? '';

  final opts = options.jsify()! as JSObject;
  opts['handler'] = ((JSObject r) {
    if (done.isCompleted) return;
    done.complete(WebCheckoutResult(
      orderId: text(r, 'razorpay_order_id'),
      paymentId: text(r, 'razorpay_payment_id'),
      signature: text(r, 'razorpay_signature'),
    ));
  }).toJS;
  final modal = JSObject();
  modal['ondismiss'] = (() {
    if (!done.isCompleted) done.complete(null);
  }).toJS;
  opts['modal'] = modal;

  final checkout = (ctor as JSFunction).callAsConstructor<JSObject>(opts);
  checkout.callMethod('on'.toJS, 'payment.failed'.toJS, ((JSObject r) {
    if (done.isCompleted) return;
    final err = r['error'] as JSObject?;
    final message = err == null ? '' : text(err, 'description');
    done.completeError(WebCheckoutError(message.isEmpty ? 'The payment did not go through.' : message));
  }).toJS);
  checkout.callMethod('open'.toJS);
  return done.future;
}
