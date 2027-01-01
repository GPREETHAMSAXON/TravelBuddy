import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:razorpay_flutter/razorpay_flutter.dart';

import '../api/api_client.dart';
import '../api/api_error.dart';
import '../api/bookings_api.dart';
import '../web/razorpay_checkout.dart';

/// Pays for an accepted trip with Razorpay Checkout.
///
/// 1. The server opens a Razorpay order (POST /v1/bookings/{id}/payment-order);
///    the key ID comes from there, never from the app.
/// 2. Checkout takes the payment.
/// 3. The app hands Checkout's result to the server (POST /v1/payments/verify),
///    which checks the signature and confirms the trip. The Razorpay webhook
///    confirms it too, so a dropped connection here does not lose the payment.
class PaymentFlow {
  static bool get supported =>
      kIsWeb || defaultTargetPlatform == TargetPlatform.android || defaultTargetPlatform == TargetPlatform.iOS;

  /// Returns the confirmed booking, or null when the user closed Checkout.
  /// Throws [ApiException] with a message to show on failure.
  static Future<Booking?> pay(ApiClient api, Booking booking) async {
    final bookings = BookingsApi(api);
    final order = await bookings.paymentOrder(booking.id);

    // Local backend (PAYMENT_PROVIDER=fake): there is no Razorpay to open.
    // The API's dev checkout pays the order the way Checkout would, on any
    // platform, web included. Debug builds only.
    if (kDebugMode && order.keyId == 'rzp_test_fake') {
      final r = (await api.post('/v1/dev/checkout/${order.orderId}/pay', body: const {}) as Map).cast<String, dynamic>();
      return bookings.verifyPayment(
        orderId: r['razorpay_order_id'] as String,
        paymentId: r['razorpay_payment_id'] as String,
        signature: r['razorpay_signature'] as String,
      );
    }
    if (!supported) {
      throw ApiException(status: 0, code: 'local', message: 'Payments work in the TravelBuddy app on Android and iOS.');
    }
    final left = order.payBy?.difference(DateTime.now()).inSeconds;
    final options = <String, Object?>{
      'key': order.keyId,
      'order_id': order.orderId,
      'amount': order.amount,
      'currency': order.currency,
      'name': order.name,
      'description': order.description,
      'prefill': order.prefill,
      'notes': order.notes,
      'timeout': ?left?.clamp(60, 900),
      'theme': {'color': '#FF5E36'},
    };
    if (kIsWeb) return _payOnWeb(bookings, order.orderId, options);

    final razorpay = Razorpay();
    final done = Completer<Booking?>();
    razorpay.on(Razorpay.EVENT_PAYMENT_SUCCESS, (PaymentSuccessResponse r) async {
      try {
        final confirmed = await bookings.verifyPayment(
          orderId: r.orderId ?? order.orderId,
          paymentId: r.paymentId ?? '',
          signature: r.signature ?? '',
        );
        if (!done.isCompleted) done.complete(confirmed);
      } on ApiException catch (e) {
        // The payment went through; the webhook will still confirm the trip.
        if (!done.isCompleted) {
          done.completeError(ApiException(
            status: e.status,
            code: e.code,
            message: 'Payment received. Confirming your trip can take a minute; pull to refresh.',
          ));
        }
      }
    });
    razorpay.on(Razorpay.EVENT_PAYMENT_ERROR, (PaymentFailureResponse r) {
      if (done.isCompleted) return;
      // Code 2 = the user closed Checkout.
      if (r.code == Razorpay.PAYMENT_CANCELLED) {
        done.complete(null);
      } else {
        done.completeError(ApiException(status: 0, code: 'payment-failed', message: r.message ?? 'The payment did not go through.'));
      }
    });
    razorpay.on(Razorpay.EVENT_EXTERNAL_WALLET, (ExternalWalletResponse r) {
      // The wallet app finishes the payment; the webhook confirms the trip.
      if (!done.isCompleted) done.complete(null);
    });

    razorpay.open(options);
    try {
      return await done.future;
    } finally {
      razorpay.clear();
    }
  }

  /// The website: Razorpay's checkout.js, then the same server check.
  static Future<Booking?> _payOnWeb(BookingsApi bookings, String orderId, Map<String, Object?> options) async {
    final WebCheckoutResult? r;
    try {
      r = await openWebCheckout(options);
    } on WebCheckoutError catch (e) {
      throw ApiException(status: 0, code: 'payment-failed', message: e.message);
    }
    if (r == null) return null;
    try {
      return await bookings.verifyPayment(
        orderId: r.orderId.isEmpty ? orderId : r.orderId,
        paymentId: r.paymentId,
        signature: r.signature,
      );
    } on ApiException catch (e) {
      throw ApiException(
        status: e.status,
        code: e.code,
        message: 'Payment received. Confirming your trip can take a minute; pull to refresh.',
      );
    }
  }
}

/// "Pay within 14:59" countdown for accepted trips.
class PayCountdown extends StatefulWidget {
  const PayCountdown({super.key, required this.dueAt, this.style});
  final DateTime dueAt;
  final TextStyle? style;

  @override
  State<PayCountdown> createState() => _PayCountdownState();
}

class _PayCountdownState extends State<PayCountdown> {
  Timer? _t;

  @override
  void initState() {
    super.initState();
    _t = Timer.periodic(const Duration(seconds: 1), (_) => setState(() {}));
  }

  @override
  void dispose() {
    _t?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final left = widget.dueAt.difference(DateTime.now());
    if (left.isNegative) return Text('Payment time is up', style: widget.style);
    final h = left.inHours;
    final m = left.inMinutes.remainder(60).toString().padLeft(2, '0');
    final s = left.inSeconds.remainder(60).toString().padLeft(2, '0');
    return Text('Pay within ${h > 0 ? '$h:' : ''}$m:$s', style: widget.style);
  }
}
