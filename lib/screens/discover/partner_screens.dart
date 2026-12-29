import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../api/api_error.dart';
import '../../api/catalog_api.dart';
import '../../api/partners_api.dart';
import '../../services/location.dart';
import '../../session/session.dart';
import '../../theme/app_theme.dart';
import '../../widgets/catalog_widgets.dart';

Future<void> _openOffer(BuildContext context, String bookUrl) async {
  if (bookUrl.isEmpty) {
    ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('This is an estimate; book it in the partner\'s app.')));
    return;
  }
  final ok = await launchUrl(PartnersApi.link(bookUrl), mode: LaunchMode.externalApplication);
  if (!ok && context.mounted) {
    ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('Could not open the partner\'s page.')));
  }
}

String _d(DateTime d) => '${d.day}/${d.month}';
String _dt(DateTime d) => '${d.day}/${d.month} ${d.hour.toString().padLeft(2, '0')}:${d.minute.toString().padLeft(2, '0')}';

/// Shared layout: a header with search options, then the partner results.
class _PartnerPage<T> extends StatelessWidget {
  const _PartnerPage({required this.title, required this.options, required this.result, required this.loading, required this.error, required this.itemBuilder, required this.onRetry});
  final String title;
  final Widget options;
  final PartnerResult<T>? result;
  final bool loading;
  final String? error;
  final Widget Function(T item) itemBuilder;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final r = result;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(backgroundColor: AppTheme.creamBg, foregroundColor: AppTheme.darkNavy, title: Text(title)),
      body: Column(
        children: [
          Padding(padding: const EdgeInsets.fromLTRB(16, 4, 16, 8), child: options),
          Expanded(
            child: loading
                ? const Center(child: CircularProgressIndicator())
                : error != null
                    ? LoadError(message: error!, onRetry: onRetry)
                    : r == null
                        ? const SizedBox.shrink()
                        : !r.available || r.items.isEmpty
                            ? EmptyState(
                                icon: Icons.travel_explore_rounded,
                                title: 'No offers right now',
                                message: r.note.isNotEmpty ? r.note : 'Partners did not return anything for this search.',
                              )
                            : ListView(
                                padding: const EdgeInsets.only(bottom: 40),
                                children: [
                                  if (r.note.isNotEmpty || r.failedProviders.isNotEmpty)
                                    Padding(
                                      padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
                                      child: Text(
                                        [
                                          if (r.note.isNotEmpty) r.note,
                                          if (r.failedProviders.isNotEmpty) 'Not answering: ${r.failedProviders.join(', ')}.',
                                        ].join(' '),
                                        style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText),
                                      ),
                                    ),
                                  for (final i in r.items) itemBuilder(i),
                                ],
                              ),
          ),
        ],
      ),
    );
  }
}

Widget _card({required List<Widget> children, VoidCallback? onTap}) => Builder(
      builder: (context) => InkWell(
        onTap: onTap,
        child: Container(
          margin: const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(16), border: Border.all(color: AppTheme.softBorder)),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: children),
        ),
      ),
    );

Widget _sampleTag() => Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(color: const Color(0xFFFFF4D6), borderRadius: BorderRadius.circular(6)),
      child: Text('SAMPLE', style: AppTheme.sans(fontSize: 9, fontWeight: FontWeight.w700, color: const Color(0xFF92400E))),
    );

// ---------------------------------------------------------------- hotels

class HotelsScreen extends StatefulWidget {
  const HotelsScreen({super.key});
  @override
  State<HotelsScreen> createState() => _HotelsScreenState();
}

class _HotelsScreenState extends State<HotelsScreen> {
  DateTimeRange _range = DateTimeRange(
    start: DateTime.now().add(const Duration(days: 1)),
    end: DateTime.now().add(const Duration(days: 2)),
  );
  int _guests = 2;
  PartnerResult<HotelOffer>? _result;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _search());
  }

  Future<void> _search() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final r = await PartnersApi(Session.of(context).api).hotels(
        CatalogApi.citySlug,
        checkIn: _range.start,
        checkOut: _range.end,
        guests: _guests,
      );
      setState(() => _result = r);
    } on ApiException catch (e) {
      setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return _PartnerPage<HotelOffer>(
      title: 'Hotels',
      result: _result,
      loading: _loading,
      error: _error,
      onRetry: _search,
      options: Row(
        children: [
          Expanded(
            child: OutlinedButton.icon(
              icon: const Icon(Icons.date_range_rounded, size: 18),
              label: Text('${_d(_range.start)} → ${_d(_range.end)}'),
              onPressed: () async {
                final r = await showDateRangePicker(
                  context: context,
                  firstDate: DateTime.now(),
                  lastDate: DateTime.now().add(const Duration(days: 365)),
                  initialDateRange: _range,
                );
                if (r != null && r.duration.inDays >= 1) {
                  setState(() => _range = r);
                  _search();
                }
              },
            ),
          ),
          const SizedBox(width: 8),
          DropdownButton<int>(
            value: _guests,
            items: [for (var g = 1; g <= 8; g++) DropdownMenuItem(value: g, child: Text('$g guests'))],
            onChanged: (g) {
              setState(() => _guests = g ?? 2);
              _search();
            },
          ),
        ],
      ),
      itemBuilder: (h) => _card(
        onTap: () => _openOffer(context, h.bookUrl),
        children: [
          if (h.imageUrl.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: CatalogPhoto(CatalogImage(url: h.imageUrl), height: 140, width: double.infinity, radius: 12),
            ),
          Row(children: [
            Expanded(child: Text(h.name, style: AppTheme.serif(fontSize: 16, fontWeight: FontWeight.bold))),
            if (h.sample) _sampleTag(),
          ]),
          Text('${'★' * h.stars} ${h.address}', maxLines: 1, overflow: TextOverflow.ellipsis, style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
          const SizedBox(height: 6),
          Row(children: [
            if (h.guestRating != null) Text('Guests ${h.guestRating!.toStringAsFixed(1)}/10  ', style: AppTheme.sans(fontSize: 12)),
            if (h.freeCancellation) Text('Free cancellation', style: AppTheme.sans(fontSize: 12, color: AppTheme.successGreen)),
            const Spacer(),
            Column(crossAxisAlignment: CrossAxisAlignment.end, children: [
              Text('${h.pricePerNight.label}/night', style: AppTheme.sans(fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
              Text('${h.totalPrice.label} total${h.taxesIncluded ? '' : ' + taxes'}', style: AppTheme.sans(fontSize: 11, color: AppTheme.slateText)),
            ]),
          ]),
          Text('via ${h.provider}', style: AppTheme.sans(fontSize: 11, color: AppTheme.slateText)),
        ],
      ),
    );
  }
}

// ---------------------------------------------------------------- transport

class TransportScreen extends StatefulWidget {
  const TransportScreen({super.key, this.toPlace});
  final Place? toPlace;
  @override
  State<TransportScreen> createState() => _TransportScreenState();
}

class _TransportScreenState extends State<TransportScreen> {
  final _to = TextEditingController();
  LatLng? _from;
  PartnerResult<RideOption>? _result;
  bool _loading = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _to.text = widget.toPlace?.name ?? '';
    _from = LocationService.last;
    if (widget.toPlace != null) WidgetsBinding.instance.addPostFrameCallback((_) => _search());
  }

  @override
  void dispose() {
    _to.dispose();
    super.dispose();
  }

  Future<void> _useMyLocation() async {
    final p = await LocationService.current(context, why: 'To show fares from where you are now.');
    if (p != null) {
      setState(() => _from = p);
      _search();
    }
  }

  Future<void> _search() async {
    final toText = _to.text.trim();
    if (widget.toPlace == null && toText.isEmpty) return;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final r = await PartnersApi(Session.of(context).api).transport(
        CatalogApi.citySlug,
        from: _from?.query,
        toPlaceId: widget.toPlace != null && toText == widget.toPlace!.name ? widget.toPlace!.id : null,
        to: widget.toPlace != null && toText == widget.toPlace!.name ? null : toText,
      );
      setState(() => _result = r);
    } on ApiException catch (e) {
      setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  static const _icons = {
    'bike_taxi': Icons.two_wheeler_rounded,
    'auto': Icons.electric_rickshaw,
    'mini_cab': Icons.local_taxi_rounded,
    'sedan': Icons.directions_car_rounded,
    'suv': Icons.airport_shuttle_rounded,
    'bus': Icons.directions_bus_rounded,
  };

  @override
  Widget build(BuildContext context) {
    return _PartnerPage<RideOption>(
      title: 'Transport',
      result: _result,
      loading: _loading,
      error: _error,
      onRetry: _search,
      options: Column(
        children: [
          TextField(
            controller: _to,
            textInputAction: TextInputAction.search,
            onSubmitted: (_) => _search(),
            decoration: InputDecoration(
              labelText: 'Where to?',
              border: const OutlineInputBorder(),
              suffixIcon: IconButton(icon: const Icon(Icons.search_rounded), onPressed: _search),
            ),
          ),
          Align(
            alignment: Alignment.centerLeft,
            child: TextButton.icon(
              onPressed: _useMyLocation,
              icon: Icon(_from == null ? Icons.my_location_rounded : Icons.check_circle_rounded, size: 18),
              label: Text(_from == null ? 'From my location' : 'From my location (set)'),
            ),
          ),
        ],
      ),
      itemBuilder: (r) => _card(
        onTap: () => _openOffer(context, r.bookUrl),
        children: [
          Row(children: [
            Icon(_icons[r.mode] ?? Icons.commute_rounded, color: AppTheme.primaryOrange),
            const SizedBox(width: 10),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Text(r.label, style: AppTheme.sans(fontSize: 14, fontWeight: FontWeight.bold)),
                Text(
                  '${r.provider} · ${r.seats} seats${r.etaMinutes == null ? '' : ' · ${r.etaMinutes} min away'}',
                  style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText),
                ),
              ]),
            ),
            Column(crossAxisAlignment: CrossAxisAlignment.end, children: [
              Text(r.fareLabel, style: AppTheme.sans(fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
              if (r.estimate) Text('estimate', style: AppTheme.sans(fontSize: 11, color: AppTheme.slateText)),
            ]),
          ]),
        ],
      ),
    );
  }
}

// ---------------------------------------------------------------- rentals

class RentalsScreen extends StatefulWidget {
  const RentalsScreen({super.key});
  @override
  State<RentalsScreen> createState() => _RentalsScreenState();
}

class _RentalsScreenState extends State<RentalsScreen> {
  late DateTime _pickup;
  late DateTime _dropoff;
  bool _withDriver = false;
  PartnerResult<RentalOffer>? _result;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    final t = DateTime.now().add(const Duration(days: 1));
    _pickup = DateTime(t.year, t.month, t.day, 9);
    _dropoff = _pickup.add(const Duration(hours: 24));
    WidgetsBinding.instance.addPostFrameCallback((_) => _search());
  }

  Future<DateTime?> _pick(DateTime initial) async {
    final d = await showDatePicker(context: context, initialDate: initial, firstDate: DateTime.now(), lastDate: DateTime.now().add(const Duration(days: 180)));
    if (d == null || !mounted) return null;
    final t = await showTimePicker(context: context, initialTime: TimeOfDay.fromDateTime(initial));
    return DateTime(d.year, d.month, d.day, (t ?? TimeOfDay.fromDateTime(initial)).hour, (t ?? TimeOfDay.fromDateTime(initial)).minute);
  }

  Future<void> _search() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final r = await PartnersApi(Session.of(context).api).rentals(CatalogApi.citySlug, pickupAt: _pickup, dropoffAt: _dropoff, withDriver: _withDriver);
      setState(() => _result = r);
    } on ApiException catch (e) {
      setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return _PartnerPage<RentalOffer>(
      title: 'Car rentals',
      result: _result,
      loading: _loading,
      error: _error,
      onRetry: _search,
      options: Column(
        children: [
          Row(children: [
            Expanded(
              child: OutlinedButton(
                onPressed: () async {
                  final d = await _pick(_pickup);
                  if (d != null) {
                    setState(() {
                      _pickup = d;
                      if (!_dropoff.isAfter(_pickup)) _dropoff = _pickup.add(const Duration(hours: 24));
                    });
                    _search();
                  }
                },
                child: Text('Pick up ${_dt(_pickup)}'),
              ),
            ),
            const SizedBox(width: 8),
            Expanded(
              child: OutlinedButton(
                onPressed: () async {
                  final d = await _pick(_dropoff);
                  if (d != null && d.isAfter(_pickup)) {
                    setState(() => _dropoff = d);
                    _search();
                  }
                },
                child: Text('Return ${_dt(_dropoff)}'),
              ),
            ),
          ]),
          SwitchListTile(
            contentPadding: EdgeInsets.zero,
            title: const Text('With a driver'),
            value: _withDriver,
            onChanged: (v) {
              setState(() => _withDriver = v);
              _search();
            },
          ),
        ],
      ),
      itemBuilder: (o) => _card(
        onTap: () => _openOffer(context, o.bookUrl),
        children: [
          Row(children: [
            Expanded(child: Text(o.vehicle, style: AppTheme.serif(fontSize: 16, fontWeight: FontWeight.bold))),
            if (o.sample) _sampleTag(),
          ]),
          Text(
            '${o.seats} seats · ${o.transmission} · ${o.fuel}${o.withDriver ? ' · with driver' : ''} · ${o.provider}',
            style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText),
          ),
          const SizedBox(height: 6),
          Row(children: [
            Expanded(
              child: Text(
                [
                  if (o.includedKm != null) '${o.includedKm} km included',
                  if (o.extraKmPrice != null) '${o.extraKmPrice!.label}/extra km',
                  if (o.deposit != null) 'Deposit ${o.deposit!.label}',
                ].join(' · '),
                style: AppTheme.sans(fontSize: 11.5, color: AppTheme.slateText),
              ),
            ),
            Text(o.price.label, style: AppTheme.sans(fontSize: 15, fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
          ]),
        ],
      ),
    );
  }
}
