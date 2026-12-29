import 'package:flutter/material.dart';

import '../../api/buddy_api.dart';
import '../../api/money.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import '../bookings/booking_screen.dart';
import 'bank_details_screen.dart';

/// Earnings from the ledger: on hold, on its way, paid out; per-period
/// totals by day; and each trip's payout.
class EarningsScreen extends StatefulWidget {
  const EarningsScreen({super.key});
  @override
  State<EarningsScreen> createState() => _EarningsScreenState();
}

class _EarningsScreenState extends State<EarningsScreen> {
  String _period = 'month';
  Key _key = UniqueKey();

  @override
  Widget build(BuildContext context) {
    final api = BuddyApi(Session.of(context).api);
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(backgroundColor: AppTheme.creamBg, foregroundColor: AppTheme.darkNavy, title: const Text('Earnings')),
      body: Loader<(Earnings, List<Payout>)>(
        key: _key,
        load: () async {
          final r = await Future.wait([api.earnings(_period), api.payouts()]);
          return (r[0] as Earnings, r[1] as List<Payout>);
        },
        builder: (context, data, reload) {
          final (e, payouts) = data;
          final maxDay = e.byDay.fold<int>(1, (m, d) => d.$2.amountMinor > m ? d.$2.amountMinor : m);
          return RefreshIndicator(
            onRefresh: reload,
            child: ListView(
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 40),
              children: [
                Container(
                  padding: const EdgeInsets.all(18),
                  decoration: BoxDecoration(gradient: AppTheme.primaryGradient, borderRadius: BorderRadius.circular(20)),
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Text('Lifetime earnings', style: AppTheme.sans(fontSize: 12, color: Colors.white70)),
                    Text(e.lifetime.label, style: AppTheme.sans(fontSize: 28, fontWeight: FontWeight.bold, color: Colors.white)),
                    const SizedBox(height: 12),
                    Row(children: [
                      _stat('On hold', e.onHold),
                      _stat('On its way', e.processing),
                      _stat('Paid out', e.paidOut),
                    ]),
                  ]),
                ),
                const SizedBox(height: 8),
                Text(
                  'TravelBuddy keeps ${e.commissionPercent}% of each trip. Money is held until the trip is over and the dispute window has passed.',
                  style: AppTheme.sans(fontSize: 11.5, color: AppTheme.slateText),
                ),
                const SizedBox(height: 14),
                if (e.payoutAccount == null)
                  Card(
                    color: const Color(0xFFFFF7ED),
                    child: ListTile(
                      leading: const Icon(Icons.account_balance_outlined, color: AppTheme.primaryOrange),
                      title: const Text('Add your bank account'),
                      subtitle: const Text('Payouts wait until you do.'),
                      trailing: const Icon(Icons.chevron_right_rounded),
                      onTap: () async {
                        await Navigator.of(context).push(MaterialPageRoute(builder: (_) => const BankDetailsScreen()));
                        setState(() => _key = UniqueKey());
                      },
                    ),
                  )
                else
                  Card(
                    child: ListTile(
                      leading: const Icon(Icons.account_balance_rounded),
                      title: Text('${e.payoutAccount!.beneficiaryName} · ••••${e.payoutAccount!.accountLast4}'),
                      subtitle: Text('${e.payoutAccount!.ifsc} · ${e.payoutAccount!.status}'),
                    ),
                  ),
                const SizedBox(height: 14),
                SegmentedButton<String>(
                  segments: const [
                    ButtonSegment(value: 'week', label: Text('Week')),
                    ButtonSegment(value: 'month', label: Text('Month')),
                    ButtonSegment(value: 'year', label: Text('Year')),
                    ButtonSegment(value: 'all', label: Text('All')),
                  ],
                  selected: {_period},
                  onSelectionChanged: (s) => setState(() {
                    _period = s.first;
                    _key = UniqueKey();
                  }),
                ),
                const SizedBox(height: 12),
                Row(children: [
                  Expanded(child: Text('${e.periodTrips} trips', style: AppTheme.sans(color: AppTheme.slateText))),
                  Text(e.periodEarned.label, style: AppTheme.serif(fontSize: 22, fontWeight: FontWeight.bold)),
                ]),
                if (e.byDay.isNotEmpty) ...[
                  const SizedBox(height: 10),
                  SizedBox(
                    height: 90,
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.end,
                      children: [
                        for (final d in e.byDay)
                          Expanded(
                            child: Tooltip(
                              message: '${d.$1.day}/${d.$1.month}: ${d.$2.label}',
                              child: Container(
                                margin: const EdgeInsets.symmetric(horizontal: 1),
                                height: 4 + 86 * (d.$2.amountMinor.clamp(0, maxDay) / maxDay),
                                decoration: BoxDecoration(
                                  color: d.$2.amountMinor > 0 ? AppTheme.primaryOrange : const Color(0xFFECCBBA),
                                  borderRadius: BorderRadius.circular(3),
                                ),
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                ],
                const SizedBox(height: 20),
                Text('Payouts', style: AppTheme.serif(fontSize: 17, fontWeight: FontWeight.bold)),
                if (payouts.isEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 12),
                    child: Text('Your first payout appears after your first trip.', style: AppTheme.sans(color: AppTheme.slateText)),
                  ),
                for (final p in payouts)
                  ListTile(
                    contentPadding: EdgeInsets.zero,
                    title: Text('Trip ${p.bookingReference} · ${p.tripDate}'),
                    subtitle: Text(p.status == 'on_hold' && p.releaseAt != null
                        ? 'Released ${p.releaseAt!.day}/${p.releaseAt!.month}'
                        : p.status == 'paid' && p.paidAt != null
                            ? 'Paid ${p.paidAt!.day}/${p.paidAt!.month}'
                            : p.statusLabel),
                    trailing: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.end, children: [
                      Text(p.amount.label, style: AppTheme.sans(fontWeight: FontWeight.bold)),
                      Text(p.statusLabel, style: AppTheme.sans(fontSize: 11, color: AppTheme.slateText)),
                    ]),
                    onTap: () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => BookingScreen(bookingId: p.bookingId))),
                  ),
              ],
            ),
          );
        },
      ),
    );
  }

  Widget _stat(String label, Money m) => Expanded(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(label, style: AppTheme.sans(fontSize: 11, color: Colors.white70)),
          Text(m.label, style: AppTheme.sans(fontSize: 14, fontWeight: FontWeight.bold, color: Colors.white)),
        ]),
      );
}
