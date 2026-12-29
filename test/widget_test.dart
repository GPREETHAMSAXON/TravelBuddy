import 'package:flutter_test/flutter_test.dart';
import 'package:travelbuddy/api/api_error.dart';
import 'package:travelbuddy/widgets/form_widgets.dart';

void main() {
  test('phone numbers become E.164', () {
    expect(toE164('98765 43210'), '+919876543210');
    expect(toE164('098765-43210'), '+919876543210');
    expect(toE164('+44 7700 900123'), '+447700900123');
    expect(toE164(''), '');
  });

  test('email check', () {
    expect(looksLikeEmail('saxon@example.com'), isTrue);
    expect(looksLikeEmail('saxon@'), isFalse);
  });

  test('rate-limit message says how long to wait', () {
    expect(ApiException.friendlyMessage('rate-limited', null, const Duration(seconds: 30)), contains('30 seconds'));
  });
}
