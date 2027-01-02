
import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';

import '../api/api_error.dart';
import '../api/assistant_api.dart';
import '../api/catalog_api.dart';
import '../api/money.dart';
import '../models/traveller_registration_data.dart';
import '../session/session.dart';
import '../theme/app_theme.dart';
import '../widgets/catalog_widgets.dart';
import 'discover/add_to_trip_sheet.dart';
import 'discover/buddy_profile_screen.dart';
import 'discover/place_screen.dart';
import '../web/responsive.dart';

/// The AI travel assistant: a conversation per chat, answers streamed as
/// they are written, with cards for places, buddies, fares and day plans,
/// and thumbs up/down on each answer.
class TravellerAiAssistantScreen extends StatefulWidget {
  final TravellerRegistrationData data;
  const TravellerAiAssistantScreen({super.key, required this.data, this.sessionId});
  final String? sessionId;

  @override
  State<TravellerAiAssistantScreen> createState() => _TravellerAiAssistantScreenState();
}

class _TravellerAiAssistantScreenState extends State<TravellerAiAssistantScreen> {
  final _text = TextEditingController();
  final _scroll = ScrollController();
  final List<AssistantMessage> _messages = [];
  List<QuickAction> _quick = const [];
  String? _sessionId;
  String _area = '';
  bool _streaming = false;
  CancelToken? _cancel;
  String? _error;

  AssistantApi get _api => AssistantApi(Session.of(context).api);

  static const _icons = {
    'best_beaches': Icons.beach_access_rounded,
    'must_visit': Icons.place_rounded,
    'plan_itinerary': Icons.route_rounded,
    'cab_fare': Icons.local_taxi_rounded,
    'food': Icons.restaurant_rounded,
    'find_buddies': Icons.people_alt_rounded,
  };

  @override
  void initState() {
    super.initState();
    _sessionId = widget.sessionId;
    WidgetsBinding.instance.addPostFrameCallback((_) => _init());
  }

  @override
  void dispose() {
    _cancel?.cancel();
    _text.dispose();
    _scroll.dispose();
    super.dispose();
  }

  Future<void> _init() async {
    try {
      final q = await _api.quickActions(CatalogApi.citySlug);
      if (mounted) setState(() => _quick = q);
      if (_sessionId != null) {
        final s = await _api.session(_sessionId!);
        if (mounted) {
          setState(() {
            _messages
              ..clear()
              ..addAll(s.messages);
            _area = s.area;
          });
        }
        _toBottom();
      }
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    }
  }

  void _toBottom() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (_scroll.hasClients) {
        _scroll.animateTo(_scroll.position.maxScrollExtent, duration: const Duration(milliseconds: 200), curve: Curves.easeOut);
      }
    });
  }

  Future<void> _ask({String? text, QuickAction? quick}) async {
    final t = text?.trim() ?? '';
    if (_streaming || (t.isEmpty && quick == null)) return;
    final api = _api;
    setState(() {
      _error = null;
      _streaming = true;
      _messages.add(AssistantMessage(id: 'local-user', role: 'user', content: quick?.label ?? t, cards: [], status: 'complete', quickAction: quick?.id));
      _messages.add(AssistantMessage(id: 'local-reply', role: 'assistant', content: '', cards: [], status: 'streaming'));
    });
    _text.clear();
    _toBottom();
    final reply = _messages.last;
    final user = _messages[_messages.length - 2];
    _cancel = CancelToken();
    try {
      _sessionId ??= (await api.start(city: CatalogApi.citySlug, area: _area)).id;
      await for (final e in api.ask(_sessionId!, text: quick == null ? t : null, quickAction: quick?.id, cancel: _cancel)) {
        if (!mounted) return;
        setState(() {
          switch (e.event) {
            case 'start':
              user.id = e.data['userMessageId'] as String? ?? user.id;
            case 'status':
              reply.lookingUp = e.data['text'] as String?;
            case 'delta':
              reply.lookingUp = null;
              reply.content += e.data['text'] as String? ?? '';
            case 'card':
              reply.cards.add(e.data);
            case 'error':
              reply.status = 'failed';
              _error = e.data['message'] as String? ?? 'The assistant could not answer.';
            case 'done':
              reply.id = e.data['messageId'] as String? ?? reply.id;
              reply.status = e.data['status'] as String? ?? 'complete';
              reply.lookingUp = null;
          }
        });
        _toBottom();
      }
      if (reply.status == 'streaming') setState(() => reply.status = 'complete');
    } on ApiException catch (e) {
      if (mounted) {
        setState(() {
          reply.status = 'failed';
          _error = switch (e.code) {
            'daily-limit' => "You've reached today's limit for the assistant. It resets tomorrow.",
            'assistant-busy' => 'The assistant is busy right now. Please try again in a little while.',
            _ => e.message,
          };
        });
      }
    } on DioException catch (e) {
      if (mounted) {
        setState(() {
          reply.status = CancelToken.isCancel(e) ? 'stopped' : 'failed';
          if (!CancelToken.isCancel(e)) _error = 'The connection dropped. Please try again.';
        });
      }
    } finally {
      if (mounted) {
        setState(() {
          _streaming = false;
          reply.lookingUp = null;
          if (reply.content.isEmpty && reply.cards.isEmpty && reply.status != 'complete') _messages.remove(reply);
        });
      }
    }
  }

  Future<void> _feedback(AssistantMessage m, String rating) async {
    if (m.id.startsWith('local')) return;
    String? reason;
    if (rating == 'down') {
      reason = await showDialog<String>(
        context: context,
        builder: (ctx) => SimpleDialog(
          title: const Text('What was wrong?'),
          children: [
            for (final r in const {'wrong': 'It was wrong', 'outdated': 'Out of date', 'unhelpful': 'Not helpful', 'unsafe': 'Unsafe advice', 'other': 'Something else'}.entries)
              SimpleDialogOption(onPressed: () => Navigator.pop(ctx, r.key), child: Text(r.value)),
          ],
        ),
      );
      if (reason == null) return;
    }
    if (!mounted) return;
    final messenger = ScaffoldMessenger.of(context);
    setState(() => m.feedback = rating);
    try {
      await _api.feedback(m.id, rating, reason: reason);
      messenger.showSnackBar(const SnackBar(content: Text('Thanks for the feedback'), duration: Duration(seconds: 1)));
    } on ApiException catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(e.message)));
    }
  }

  Future<void> _setArea() async {
    final c = TextEditingController(text: _area);
    final v = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Where are you?'),
        content: TextField(controller: c, autofocus: true, decoration: const InputDecoration(hintText: 'An area, e.g. RK Beach, MVP Colony')),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, ''), child: const Text('Clear')),
          FilledButton(onPressed: () => Navigator.pop(ctx, c.text.trim()), child: const Text('Use')),
        ],
      ),
    );
    if (v == null) return;
    setState(() {
      _area = v;
      // A new area starts a new conversation, so the assistant uses it.
      if (_messages.isEmpty) _sessionId = null;
    });
  }

  Future<void> _history() async {
    final picked = await showAppSheet<String>(
      context: context,
      backgroundColor: Colors.white,
      isScrollControlled: true,
      shape: const RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(24))),
      builder: (ctx) => SizedBox(
        height: MediaQuery.of(ctx).size.height * 0.6,
        child: Loader<List<AssistantSession>>(
          load: _api.sessions,
          builder: (ctx, items, reload) => ListView(
            children: [
              ListTile(
                leading: const Icon(Icons.add_comment_outlined),
                title: const Text('New chat'),
                onTap: () => Navigator.pop(ctx, ''),
              ),
              const Divider(),
              if (items.isEmpty) const ListTile(title: Text('No earlier chats')),
              for (final s in items)
                ListTile(
                  title: Text(s.title.isEmpty ? 'Chat' : s.title, maxLines: 1, overflow: TextOverflow.ellipsis),
                  subtitle: Text('${s.lastMessageAt.day}/${s.lastMessageAt.month}${s.area.isEmpty ? '' : ' · ${s.area}'}'),
                  trailing: IconButton(
                    icon: const Icon(Icons.delete_outline_rounded),
                    onPressed: () async {
                      await _api.delete(s.id);
                      reload();
                    },
                  ),
                  onTap: () => Navigator.pop(ctx, s.id),
                ),
            ],
          ),
        ),
      ),
    );
    if (picked == null || !mounted) return;
    _cancel?.cancel();
    setState(() {
      _messages.clear();
      _sessionId = picked.isEmpty ? null : picked;
      _error = null;
    });
    if (picked.isNotEmpty) _init();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(
        backgroundColor: AppTheme.creamBg,
        foregroundColor: AppTheme.darkNavy,
        title: Row(children: [
          const Icon(Icons.auto_awesome_rounded, color: AppTheme.primaryOrange, size: 20),
          const SizedBox(width: 6),
          Text('Travel assistant', style: AppTheme.serif(fontSize: 19, fontWeight: FontWeight.bold)),
        ]),
        actions: [
          IconButton(tooltip: 'Chats', onPressed: _history, icon: const Icon(Icons.history_rounded)),
        ],
      ),
      body: Column(
        children: [
          Expanded(
            child: _messages.isEmpty
                ? ListView(
                    padding: const EdgeInsets.all(20),
                    children: [
                      Text('Ask me anything about your trip', style: AppTheme.serif(fontSize: 22, fontWeight: FontWeight.bold)),
                      const SizedBox(height: 6),
                      Text(
                        'I look things up in TravelBuddy: places, verified buddies, fares and day plans. Prices are estimates.',
                        style: AppTheme.sans(color: AppTheme.slateText, height: 1.4),
                      ),
                      const SizedBox(height: 18),
                      GridView.count(
                        crossAxisCount: 2,
                        shrinkWrap: true,
                        physics: const NeverScrollableScrollPhysics(),
                        mainAxisSpacing: 10,
                        crossAxisSpacing: 10,
                        childAspectRatio: 2.4,
                        children: [
                          for (final q in _quick)
                            InkWell(
                              onTap: () => _ask(quick: q),
                              borderRadius: BorderRadius.circular(16),
                              child: Container(
                                padding: const EdgeInsets.symmetric(horizontal: 12),
                                decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(16), border: Border.all(color: AppTheme.softBorder)),
                                child: Row(children: [
                                  Icon(_icons[q.id] ?? Icons.lightbulb_outline_rounded, color: AppTheme.primaryOrange),
                                  const SizedBox(width: 8),
                                  Expanded(child: Text(q.label, maxLines: 2, style: AppTheme.sans(fontSize: 12.5, fontWeight: FontWeight.w700))),
                                ]),
                              ),
                            ),
                        ],
                      ),
                      if (_error != null) Padding(padding: const EdgeInsets.only(top: 16), child: Text(_error!, style: AppTheme.sans(color: AppTheme.primaryRed))),
                    ],
                  )
                : ListView.builder(
                    controller: _scroll,
                    padding: const EdgeInsets.fromLTRB(12, 8, 12, 16),
                    itemCount: _messages.length + (_error != null ? 1 : 0),
                    itemBuilder: (context, i) {
                      if (i >= _messages.length) {
                        return Padding(
                          padding: const EdgeInsets.all(8),
                          child: Text(_error!, textAlign: TextAlign.center, style: AppTheme.sans(color: AppTheme.primaryRed)),
                        );
                      }
                      return _message(_messages[i]);
                    },
                  ),
          ),
          SafeArea(
            top: false,
            child: Padding(
              padding: const EdgeInsets.fromLTRB(12, 4, 8, 8),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Align(
                    alignment: Alignment.centerLeft,
                    child: ActionChip(
                      avatar: const Icon(Icons.location_on_outlined, size: 16),
                      label: Text(_area.isEmpty ? 'Add where you are' : _area),
                      onPressed: _setArea,
                    ),
                  ),
                  Row(children: [
                    Expanded(
                      child: TextField(
                        controller: _text,
                        minLines: 1,
                        maxLines: 4,
                        maxLength: 2000,
                        textInputAction: TextInputAction.send,
                        onSubmitted: (v) => _ask(text: v),
                        decoration: InputDecoration(
                          hintText: 'Ask about places, fares, buddies…',
                          counterText: '',
                          filled: true,
                          fillColor: Colors.white,
                          border: OutlineInputBorder(borderRadius: BorderRadius.circular(24), borderSide: BorderSide.none),
                          contentPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
                        ),
                      ),
                    ),
                    const SizedBox(width: 6),
                    _streaming
                        ? IconButton.filled(
                            tooltip: 'Stop',
                            style: IconButton.styleFrom(backgroundColor: AppTheme.darkNavy),
                            onPressed: () => _cancel?.cancel(),
                            icon: const Icon(Icons.stop_rounded, color: Colors.white),
                          )
                        : IconButton.filled(
                            style: IconButton.styleFrom(backgroundColor: AppTheme.primaryOrange),
                            onPressed: () => _ask(text: _text.text),
                            icon: const Icon(Icons.send_rounded, color: Colors.white),
                          ),
                  ]),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _message(AssistantMessage m) {
    if (m.role == 'user') {
      return Align(
        alignment: Alignment.centerRight,
        child: Container(
          margin: const EdgeInsets.symmetric(vertical: 4),
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
          constraints: BoxConstraints(maxWidth: MediaQuery.of(context).size.width * 0.78),
          decoration: const BoxDecoration(
            color: AppTheme.primaryOrange,
            borderRadius: BorderRadius.only(topLeft: Radius.circular(16), topRight: Radius.circular(16), bottomLeft: Radius.circular(16), bottomRight: Radius.circular(4)),
          ),
          child: Text(m.content, style: AppTheme.sans(color: Colors.white)),
        ),
      );
    }
    return Container(
      margin: const EdgeInsets.symmetric(vertical: 6),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (m.lookingUp != null || (m.status == 'streaming' && m.content.isEmpty))
            Row(children: [
              const SizedBox(width: 14, height: 14, child: CircularProgressIndicator(strokeWidth: 2)),
              const SizedBox(width: 8),
              Text(m.lookingUp ?? 'Thinking…', style: AppTheme.sans(fontSize: 12.5, color: AppTheme.slateText)),
            ]),
          if (m.content.isNotEmpty)
            Container(
              padding: const EdgeInsets.all(14),
              decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(16), border: Border.all(color: AppTheme.softBorder)),
              child: MarkdownBody(
                data: m.content,
                selectable: true,
                styleSheet: MarkdownStyleSheet(p: AppTheme.sans(fontSize: 14, height: 1.45)),
              ),
            ),
          for (final c in m.cards) Padding(padding: const EdgeInsets.only(top: 8), child: _card(c)),
          if (m.status == 'blocked') Text('I can\'t help with that.', style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
          if (m.status == 'stopped') Text('Stopped.', style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
          if (m.status == 'complete' && !m.id.startsWith('local'))
            Row(children: [
              IconButton(
                visualDensity: VisualDensity.compact,
                tooltip: 'Helpful',
                onPressed: () => _feedback(m, 'up'),
                icon: Icon(m.feedback == 'up' ? Icons.thumb_up_alt_rounded : Icons.thumb_up_alt_outlined, size: 18),
              ),
              IconButton(
                visualDensity: VisualDensity.compact,
                tooltip: 'Not helpful',
                onPressed: () => _feedback(m, 'down'),
                icon: Icon(m.feedback == 'down' ? Icons.thumb_down_alt_rounded : Icons.thumb_down_alt_outlined, size: 18),
              ),
            ]),
        ],
      ),
    );
  }

  Widget _cardBox({required List<Widget> children, VoidCallback? onTap}) => InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(14),
        child: Container(
          width: double.infinity,
          padding: const EdgeInsets.all(12),
          decoration: BoxDecoration(color: const Color(0xFFFFFAF5), borderRadius: BorderRadius.circular(14), border: Border.all(color: AppTheme.softBorder)),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: children),
        ),
      );

  String? _money(Object? o) => Money.fromJson(o)?.label;

  Widget _card(Map<String, dynamic> c) {
    switch (c['type']) {
      case 'place':
        final id = c['id'] as String?;
        final price = _money(c['priceFrom']);
        return _cardBox(
          onTap: id == null ? null : () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => PlaceScreen(placeId: id))),
          children: [
            Row(children: [
              CatalogPhoto(CatalogImage(url: c['imageUrl'] as String?, asset: c['imageAsset'] as String?), width: 56, height: 56, radius: 10),
              const SizedBox(width: 10),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Text(c['name'] as String? ?? '', style: AppTheme.sans(fontWeight: FontWeight.w800)),
                  Text(c['tagline'] as String? ?? '', maxLines: 2, overflow: TextOverflow.ellipsis, style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
                  if (price != null) Text('From $price', style: AppTheme.sans(fontSize: 12, fontWeight: FontWeight.w700, color: AppTheme.primaryOrange)),
                ]),
              ),
              if (id != null) SaveHeart(placeId: id, size: 18),
            ]),
            if (id != null)
              Align(
                alignment: Alignment.centerRight,
                child: TextButton.icon(
                  onPressed: () => showAddToTripSheet(context, title: c['name'] as String? ?? 'Place', placeId: id),
                  icon: const Icon(Icons.add_rounded, size: 16),
                  label: const Text('Add to trip'),
                ),
              ),
          ],
        );
      case 'buddy':
        final id = c['id'] as String?;
        final rate = _money(c['hourlyRate']);
        final rating = (c['rating'] as num?)?.toDouble();
        return _cardBox(
          onTap: id == null ? null : () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => BuddyProfileScreen(buddyId: id))),
          children: [
            Row(children: [
              PersonAvatar(name: c['displayName'] as String? ?? ''),
              const SizedBox(width: 10),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Row(children: [
                    Flexible(child: Text(c['displayName'] as String? ?? '', style: AppTheme.sans(fontWeight: FontWeight.w800))),
                    if (c['verified'] == true) const Padding(padding: EdgeInsets.only(left: 4), child: Icon(Icons.verified_rounded, size: 15, color: Color(0xFF2563EB))),
                  ]),
                  RatingLine(rating: rating, count: (c['reviewCount'] as num?)?.toInt() ?? 0),
                ]),
              ),
              if (rate != null) Text('$rate/hr', style: AppTheme.sans(fontWeight: FontWeight.bold, color: AppTheme.primaryOrange)),
            ]),
          ],
        );
      case 'fare':
        return _cardBox(children: [
          Text('${c['from']} → ${c['to']}', style: AppTheme.sans(fontWeight: FontWeight.w800)),
          Text('About ${c['distanceKm']} km${c['night'] == true ? ' · night rates' : ''}', style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
          const SizedBox(height: 6),
          for (final o in (c['options'] as List?) ?? const [])
            if (o is Map)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 2),
                child: Row(children: [
                  Expanded(child: Text('${o['label']} (${o['seats']} seats)', style: AppTheme.sans(fontSize: 13))),
                  Text('${_money(o['low']) ?? ''}–${_money(o['high']) ?? ''}', style: AppTheme.sans(fontSize: 13, fontWeight: FontWeight.w700)),
                ]),
              ),
          if ((c['note'] as String?)?.isNotEmpty ?? false) Text(c['note'] as String, style: AppTheme.sans(fontSize: 11, color: AppTheme.slateText)),
        ]);
      case 'itinerary':
        return _cardBox(children: [
          Text('Day plan · ${c['start']}–${c['end']}', style: AppTheme.sans(fontWeight: FontWeight.w800)),
          const SizedBox(height: 6),
          for (final s in (c['stops'] as List?) ?? const [])
            if (s is Map)
              InkWell(
                onTap: s['placeId'] == null ? null : () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => PlaceScreen(placeId: s['placeId'] as String))),
                child: Padding(
                  padding: const EdgeInsets.symmetric(vertical: 4),
                  child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    SizedBox(width: 92, child: Text('${s['arrive']}–${s['leave']}', style: AppTheme.sans(fontSize: 12.5, fontWeight: FontWeight.w700))),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                        Text(s['name'] as String? ?? '', style: AppTheme.sans(fontSize: 13)),
                        if ((s['travelMinutes'] as num? ?? 0) > 0)
                          Text(
                            '${s['travelMinutes']} min travel${_money(s['cabEstimate']) == null ? '' : ' · cab ≈ ${_money(s['cabEstimate'])}'}',
                            style: AppTheme.sans(fontSize: 11, color: AppTheme.slateText),
                          ),
                      ]),
                    ),
                  ]),
                ),
              ),
          if ((c['note'] as String?)?.isNotEmpty ?? false) Text(c['note'] as String, style: AppTheme.sans(fontSize: 11, color: AppTheme.slateText)),
        ]);
      case 'experience':
        final id = c['id'] as String?;
        final price = _money(c['priceFrom']);
        return _cardBox(
          onTap: id == null ? null : () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => ExperienceScreen(experienceId: id))),
          children: [
            Text(c['title'] as String? ?? '', style: AppTheme.sans(fontWeight: FontWeight.w800)),
            Text(c['summary'] as String? ?? '', maxLines: 3, overflow: TextOverflow.ellipsis, style: AppTheme.sans(fontSize: 12, color: AppTheme.slateText)),
            Text('${c['durationDays']} days${price == null ? '' : ' · from $price'}', style: AppTheme.sans(fontSize: 12, fontWeight: FontWeight.w700, color: AppTheme.primaryOrange)),
          ],
        );
      case 'action':
        final ok = c['ok'] == true;
        return Row(children: [
          Icon(ok ? Icons.check_circle_rounded : Icons.error_outline_rounded, size: 18, color: ok ? AppTheme.successGreen : AppTheme.primaryRed),
          const SizedBox(width: 6),
          Expanded(
            child: Text(
              ok ? '${c['name']} added to your ${c['kind'] == 'wishlist' ? 'wishlist' : 'trip'}' : 'Could not add ${c['name']}',
              style: AppTheme.sans(fontSize: 12.5),
            ),
          ),
        ]);
      default:
        return const SizedBox.shrink();
    }
  }
}
