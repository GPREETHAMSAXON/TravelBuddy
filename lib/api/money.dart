/// Money as the API sends it: an amount in the smallest unit (paise) and a
/// currency code.
class Money {
  const Money(this.amountMinor, [this.currency = 'INR']);
  final int amountMinor;
  final String currency;

  static Money? fromJson(Object? o) {
    if (o is! Map) return null;
    return Money((o['amountMinor'] as num).toInt(), o['currency'] as String? ?? 'INR');
  }

  Map<String, dynamic> toJson() => {'amountMinor': amountMinor, 'currency': currency};

  bool get isZero => amountMinor == 0;

  /// "₹1,299" or "₹1,299.50", with Indian digit grouping (1,00,000).
  String get label {
    final symbol = currency == 'INR' ? '₹' : '$currency ';
    final negative = amountMinor < 0;
    final abs = amountMinor.abs();
    final rupees = abs ~/ 100;
    final paise = abs % 100;
    final s = indianGrouping(rupees);
    return '${negative ? '-' : ''}$symbol$s${paise == 0 ? '' : '.${paise.toString().padLeft(2, '0')}'}';
  }

  @override
  String toString() => label;

  static String indianGrouping(int n) {
    final digits = n.toString();
    if (digits.length <= 3) return digits;
    final last3 = digits.substring(digits.length - 3);
    var rest = digits.substring(0, digits.length - 3);
    final parts = <String>[];
    while (rest.length > 2) {
      parts.insert(0, rest.substring(rest.length - 2));
      rest = rest.substring(0, rest.length - 2);
    }
    if (rest.isNotEmpty) parts.insert(0, rest);
    return '${parts.join(',')},$last3';
  }
}
