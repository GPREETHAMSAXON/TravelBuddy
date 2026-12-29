import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/catalog_api.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';
import '../bookings/booking_request_screen.dart';
import 'buddies_tab.dart';

/// The trip cart: places and experiences the traveller plans to do, with
/// estimated prices. Each item becomes a booking request with a buddy.
class CartScreen extends StatefulWidget {
  const CartScreen({super.key});

  @override
  State<CartScreen> createState() => _CartScreenState();
}

class _CartScreenState extends State<CartScreen> {
  Key _key = UniqueKey();

  void _reload() => setState(() => _key = UniqueKey());

  Future<void> _remove(CartItem item) async {
    final messenger = ScaffoldMessenger.of(context);
    try {
      await CatalogApi(Session.of(context).api).removeFromCart(item.id);
      _reload();
    } on ApiException catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(e.message)));
    }
  }

  Future<void> _request(CartItem item) async {
    final date = DateTime.tryParse(item.date);
    final route = item.buddyId == null
        ? MaterialPageRoute<void>(
            builder: (_) => Scaffold(
              appBar: AppBar(title: Text('Choose a buddy for ${item.title}')),
              body: BuddiesTab(
                placeId: item.place?.id,
                experienceId: item.experience?.id,
                cartItemId: item.id,
                initialDate: date,
                initialStart: item.start,
                initialDuration: item.tripDuration,
              ),
            ),
          )
        : MaterialPageRoute<void>(
            builder: (_) => BookingRequestScreen(
              buddyId: item.buddyId!,
              buddyName: item.buddyName ?? 'your buddy',
              date: date,
              start: item.start,
              duration: item.tripDuration,
              partySize: item.travellers,
              note: item.note,
              placeId: item.place?.id,
              experienceId: item.experience?.id,
              cartItemId: item.id,
            ),
          );
    await Navigator.of(context).push(route);
    _reload();
  }

  @override
  Widget build(BuildContext context) {
    final api = CatalogApi(Session.of(context).api);
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(backgroundColor: AppTheme.creamBg, foregroundColor: AppTheme.darkNavy, title: const Text('My trip')),
      body: Loader<Cart>(
        key: _key,
        load: api.cart,
        builder: (context, cart, reload) {
          if (cart.items.isEmpty) {
            return const EmptyState(
              icon: Icons.shopping_cart_outlined,
              title: 'Your trip is empty',
              message: 'Add places and experiences, then request a buddy for each.',
            );
          }
          return ListView(
            padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
            children: [
              for (final i in cart.items)
                Container(
                  margin: const EdgeInsets.only(bottom: 12),
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    color: Colors.white,
                    borderRadius: BorderRadius.circular(16),
                    border: Border.all(color: i.unavailable ? AppTheme.primaryRed : AppTheme.softBorder),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          CatalogPhoto(i.image, width: 56, height: 56, radius: 10, thumb: true),
                          const SizedBox(width: 12),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(i.title, style: AppTheme.sans(fontSize: 14, fontWeight: FontWeight.bold)),
                                Text(
                                  '${i.date}${i.start == null ? '' : ' · ${i.start}'} · ${tripDurations[i.tripDuration] ?? i.tripDuration}'
                                  ' · ${i.travellers} ${i.travellers == 1 ? 'person' : 'people'}',
                                  style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText),
                                ),
                                Text(
                                  i.buddyName == null ? 'No buddy chosen yet' : 'With ${i.buddyName}',
                                  style: AppTheme.sans(fontSize: 12, color: AppTheme.darkNavy),
                                ),
                                if (i.unavailable)
                                  Text('No longer available at that time',
                                      style: AppTheme.sans(fontSize: 12, color: AppTheme.primaryRed, fontWeight: FontWeight.w600)),
                              ],
                            ),
                          ),
                          Text(i.estimatedPrice.label,
                              style: AppTheme.sans(fontSize: 13, fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
                        ],
                      ),
                      const SizedBox(height: 8),
                      Row(
                        mainAxisAlignment: MainAxisAlignment.end,
                        children: [
                          TextButton(onPressed: () => _remove(i), child: const Text('Remove')),
                          const SizedBox(width: 6),
                          FilledButton(
                            style: FilledButton.styleFrom(backgroundColor: AppTheme.primaryOrange),
                            onPressed: () => _request(i),
                            child: Text(i.buddyId == null ? 'Choose a buddy' : 'Request'),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
              const Divider(),
              Row(
                children: [
                  Expanded(child: Text('Estimated total', style: AppTheme.sans(fontSize: 15, fontWeight: FontWeight.w700))),
                  Text(cart.total.label, style: AppTheme.serif(fontSize: 20, fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
                ],
              ),
              const SizedBox(height: 6),
              Text(
                'Prices are estimates. You pay each trip after the buddy accepts it.',
                style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText),
              ),
            ],
          );
        },
      ),
    );
  }
}
