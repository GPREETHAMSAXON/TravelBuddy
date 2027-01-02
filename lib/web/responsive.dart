import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';

/// Big-screen layout for the website, modelled on Instagram and Facebook on
/// the web: a sidebar instead of the bottom bar, content in a centred column
/// the width of a phone, and an optional panel on the right.
///
/// Only the website on screens at least [Breakpoints.wide] wide uses any of
/// this. Phones, narrow browser windows and the Android app keep the layout
/// exactly as it is.
class Breakpoints {
  Breakpoints._();

  /// Narrower than this, the website looks like the app.
  static const double wide = 720;

  /// The sidebar shows labels from here; below it, icons only.
  static const double labelledSidebar = 1120;

  /// The right-hand panel appears from here.
  static const double sidePanel = 1300;

  /// Width of the page content, like Instagram's feed column.
  static const double content = 600;

  static const double sidebarLabelled = 244;
  static const double sidebarIcons = 76;
  static const double panel = 320;

  /// Pop-ups shown as centred dialogs.
  static const double dialog = 560;
}

/// True on the website when the window is wide enough for the big layout.
/// Uses the real window size: inside a framed page MediaQuery reports the
/// column's width instead.
bool isWideWeb(BuildContext context) {
  if (!kIsWeb) return false;
  final view = View.of(context);
  return view.physicalSize.width / view.devicePixelRatio >= Breakpoints.wide;
}

/// How a page sits on a big screen.
enum WebPageLayout {
  /// A centred column the width of a phone (the default).
  column,

  /// A centred card on a soft background: sign-in and sign-up.
  card,

  /// A phone-shaped frame on black: reels.
  phone,

  /// The whole window: the home screens (they draw their own sidebar) and maps.
  full,
}

// -- Page frame -------------------------------------------------------------

/// Put around every page by [WebPageTransitions]: lays the page out by its
/// [WebPageLayout]. A page chooses its layout with [WebFrame.use] (for
/// card) or [WebFrame.wrap] (for phone and full) in its build method; the
/// frame reads the choice when it lays out, in the same frame, so the page
/// never flashes at the wrong width.
class WebFrame extends StatefulWidget {
  const WebFrame({super.key, required this.child});

  final Widget child;

  /// Chooses [layout] for the page [context] belongs to. Use it for
  /// [WebPageLayout.card]; [wrap] for layouts that change the width.
  static void use(BuildContext context, WebPageLayout layout) {
    context.getInheritedWidgetOfExactType<_FrameScope>()?.state._set(layout);
  }

  /// Chooses [layout] and gives [child] the matching screen size.
  static Widget wrap(BuildContext context, WebPageLayout layout, Widget child) {
    final state = context.getInheritedWidgetOfExactType<_FrameScope>()?.state;
    if (state == null || !state._active) return child;
    state._set(layout);
    final outer = state._outer;
    final size = outer.size;
    final width = switch (layout) {
      WebPageLayout.full => size.width,
      WebPageLayout.phone => _phoneWidth(size),
      _ => math.min(size.width, Breakpoints.content),
    };
    return MediaQuery(data: outer.copyWith(size: Size(width, size.height)), child: child);
  }

  @override
  State<WebFrame> createState() => _WebFrameState();
}

double _phoneWidth(Size s) => math.min(480, math.max(360, s.height * 9 / 16)).clamp(0, s.width).toDouble();

class _WebFrameState extends State<WebFrame> {
  WebPageLayout _layout = WebPageLayout.column;
  _RenderWebFrame? _render;
  bool _active = false;
  late MediaQueryData _outer;

  void _set(WebPageLayout layout) {
    if (_layout == layout) return;
    _layout = layout;
    _render?.layoutMode = layout;
  }

  @override
  Widget build(BuildContext context) {
    _outer = MediaQuery.of(context);
    _active = kIsWeb && _outer.size.width >= Breakpoints.wide;
    if (!_active) return widget.child;
    // Pages see a phone-width screen unless they ask for more (wrap).
    final column = _outer.copyWith(size: Size(math.min(_outer.size.width, Breakpoints.content), _outer.size.height));
    return _FrameScope(
      state: this,
      child: _FrameBox(
        state: this,
        child: MediaQuery(data: column, child: widget.child),
      ),
    );
  }
}

class _FrameScope extends InheritedWidget {
  const _FrameScope({required this.state, required super.child});

  final _WebFrameState state;

  @override
  bool updateShouldNotify(_FrameScope oldWidget) => false;
}

class _FrameBox extends SingleChildRenderObjectWidget {
  const _FrameBox({required this.state, super.child});

  final _WebFrameState state;

  @override
  RenderObject createRenderObject(BuildContext context) => state._render = _RenderWebFrame(state._layout);

  @override
  void updateRenderObject(BuildContext context, _RenderWebFrame renderObject) {
    state._render = renderObject;
    renderObject.layoutMode = state._layout;
  }
}

class _RenderWebFrame extends RenderShiftedBox {
  _RenderWebFrame(this._mode) : super(null);

  WebPageLayout _mode;
  set layoutMode(WebPageLayout value) {
    if (value == _mode) return;
    _mode = value;
    markNeedsLayout();
  }

  static const _backdrop = Color(0xFFF3ECE4);
  static const _cardMargin = 28.0;
  Rect _childRect = Rect.zero;

  @override
  void performLayout() {
    size = constraints.biggest;
    final c = child;
    if (c == null) return;
    final w = size.width, h = size.height;
    final Size childSize = switch (_mode) {
      WebPageLayout.full => size,
      WebPageLayout.phone => Size(_phoneWidth(size), h),
      WebPageLayout.column => Size(math.min(w, Breakpoints.content), h),
      WebPageLayout.card => Size(math.min(w, Breakpoints.content), h > 640 ? h - 2 * _cardMargin : h),
    };
    c.layout(BoxConstraints.tight(childSize), parentUsesSize: false);
    final offset = Offset((w - childSize.width) / 2, (h - childSize.height) / 2);
    (c.parentData! as BoxParentData).offset = offset;
    _childRect = offset & childSize;
  }

  @override
  void paint(PaintingContext context, Offset offset) {
    final c = child;
    if (c == null) return;
    final canvas = context.canvas;
    final rect = _childRect.shift(offset);
    switch (_mode) {
      case WebPageLayout.full:
        break;
      case WebPageLayout.phone:
        canvas.drawRect(offset & size, Paint()..color = const Color(0xFF0C0A09));
      case WebPageLayout.column:
        canvas.drawRect(offset & size, Paint()..color = _backdrop);
        // Soft edges, like a feed column.
        canvas.drawRect(rect.inflate(1), Paint()..color = const Color(0xFFE8DCCF));
      case WebPageLayout.card:
        canvas.drawRect(offset & size, Paint()..color = _backdrop);
        final rrect = RRect.fromRectAndRadius(rect, const Radius.circular(24));
        canvas.drawShadow(Path()..addRRect(rrect), Colors.black.withValues(alpha: 0.5), 10, false);
        final childOffset = (c.parentData! as BoxParentData).offset;
        context.pushClipRRect(
          needsCompositing,
          offset,
          _childRect,
          RRect.fromRectAndRadius(_childRect, const Radius.circular(24)),
          (ctx, o) => ctx.paintChild(c, o + childOffset),
        );
        return;
    }
    context.paintChild(c, offset + (c.parentData! as BoxParentData).offset);
  }
}

/// Page transitions that put every page in a [WebFrame]. The website
/// uses it for all platforms in the theme; the apps never do.
class WebPageTransitions extends PageTransitionsBuilder {
  const WebPageTransitions();

  static const _inner = FadeForwardsPageTransitionsBuilder();

  static PageTransitionsTheme get theme => const PageTransitionsTheme(builders: {
        TargetPlatform.android: WebPageTransitions(),
        TargetPlatform.iOS: WebPageTransitions(),
        TargetPlatform.macOS: WebPageTransitions(),
        TargetPlatform.windows: WebPageTransitions(),
        TargetPlatform.linux: WebPageTransitions(),
        TargetPlatform.fuchsia: WebPageTransitions(),
      });

  @override
  Widget buildTransitions<T>(
    PageRoute<T> route,
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
    Widget child,
  ) =>
      _inner.buildTransitions(route, context, animation, secondaryAnimation, WebFrame(child: child));
}

// -- Sidebar shell ------------------------------------------------------------

/// One entry in the sidebar.
class WebNavItem {
  const WebNavItem({
    required this.icon,
    required this.activeIcon,
    required this.label,
    this.badge = 0,
    this.alert = false,
  });

  final IconData icon;
  final IconData activeIcon;
  final String label;
  final int badge;

  /// Drawn in red (SOS).
  final bool alert;
}

/// The home screens on a big screen: the sidebar on the left (labels on wide
/// windows, icons on narrower ones, like Instagram), the page in a centred
/// column, and [panel] on the right when there is room.
class WebShell extends StatelessWidget {
  const WebShell({
    super.key,
    required this.items,
    required this.selected,
    required this.onSelect,
    required this.body,
    this.panel,
    this.background = const Color(0xFFF3ECE4),
  });

  final List<WebNavItem> items;
  final int selected;
  final ValueChanged<int> onSelect;
  final Widget body;
  final Widget? panel;
  final Color background;

  @override
  Widget build(BuildContext context) {
    final mq = MediaQuery.of(context);
    final w = mq.size.width;
    final labelled = w >= Breakpoints.labelledSidebar;
    final showPanel = panel != null && w >= Breakpoints.sidePanel;
    final sidebarW = labelled ? Breakpoints.sidebarLabelled : Breakpoints.sidebarIcons;
    final contentW = math.min(Breakpoints.content, w - sidebarW);
    return Scaffold(
      backgroundColor: background,
      body: Row(children: [
        _Sidebar(items: items, selected: selected, onSelect: onSelect, labelled: labelled, width: sidebarW),
        Expanded(
          child: Row(
            mainAxisAlignment: MainAxisAlignment.center,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              SizedBox(
                width: contentW,
                child: MediaQuery(data: mq.copyWith(size: Size(contentW, mq.size.height)), child: body),
              ),
              if (showPanel) ...[
                const SizedBox(width: 32),
                SizedBox(
                  width: Breakpoints.panel,
                  child: MediaQuery(
                    data: mq.copyWith(size: Size(Breakpoints.panel, mq.size.height)),
                    child: panel!,
                  ),
                ),
              ],
            ],
          ),
        ),
      ]),
    );
  }
}

class _Sidebar extends StatelessWidget {
  const _Sidebar({
    required this.items,
    required this.selected,
    required this.onSelect,
    required this.labelled,
    required this.width,
  });

  final List<WebNavItem> items;
  final int selected;
  final ValueChanged<int> onSelect;
  final bool labelled;
  final double width;

  static const _orange = Color(0xFFFF5E36);
  static const _navy = Color(0xFF162544);

  @override
  Widget build(BuildContext context) {
    return Container(
      width: width,
      decoration: const BoxDecoration(
        color: Color(0xFFFBF4ED),
        border: Border(right: BorderSide(color: Color(0xFFEDD5B8))),
      ),
      padding: EdgeInsets.symmetric(horizontal: labelled ? 14 : 10, vertical: 24),
      child: Column(
        crossAxisAlignment: labelled ? CrossAxisAlignment.stretch : CrossAxisAlignment.center,
        children: [
          Padding(
            padding: EdgeInsets.only(left: labelled ? 12 : 0, bottom: 28),
            child: labelled
                ? const Text('TravelBuddy',
                    style: TextStyle(fontSize: 24, fontWeight: FontWeight.w700, color: _orange, letterSpacing: -0.5))
                : const Icon(Icons.travel_explore_rounded, color: _orange, size: 30),
          ),
          for (var i = 0; i < items.length; i++) _item(context, i),
        ],
      ),
    );
  }

  Widget _item(BuildContext context, int i) {
    final item = items[i];
    final active = i == selected;
    final color = item.alert ? const Color(0xFFE53935) : (active ? _orange : _navy);
    Widget icon = Icon(active ? item.activeIcon : item.icon, color: color, size: 26);
    if (item.badge > 0) icon = Badge(label: Text('${item.badge}'), child: icon);
    final tile = Material(
      color: active ? const Color(0xFFFFE9DF) : Colors.transparent,
      borderRadius: BorderRadius.circular(14),
      child: InkWell(
        borderRadius: BorderRadius.circular(14),
        onTap: () => onSelect(i),
        child: Padding(
          padding: EdgeInsets.symmetric(horizontal: labelled ? 12 : 14, vertical: 12),
          child: labelled
              ? Row(children: [
                  icon,
                  const SizedBox(width: 16),
                  Expanded(
                    child: Text(item.label,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                            fontSize: 15, color: color, fontWeight: active || item.alert ? FontWeight.w700 : FontWeight.w500)),
                  ),
                ])
              : icon,
        ),
      ),
    );
    return Padding(
      padding: const EdgeInsets.only(bottom: 6),
      child: labelled ? tile : Tooltip(message: item.label, child: tile),
    );
  }
}

/// A card in the right-hand panel.
class WebPanelCard extends StatelessWidget {
  const WebPanelCard({super.key, required this.title, required this.children});

  final String title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return Container(
      margin: const EdgeInsets.only(bottom: 16),
      padding: const EdgeInsets.fromLTRB(16, 14, 16, 8),
      decoration: BoxDecoration(
        color: Colors.white,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: const Color(0xFFEDE6DD)),
      ),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Text(title, style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700, color: Color(0xFF162544))),
        const SizedBox(height: 6),
        ...children,
      ]),
    );
  }
}

// -- Pop-ups ---------------------------------------------------------------------

/// Drop-in for [showModalBottomSheet]: the same sheet in the apps and on
/// phones; a centred dialog on the website's big layout.
Future<T?> showAppSheet<T>({
  required BuildContext context,
  required WidgetBuilder builder,
  Color? backgroundColor,
  ShapeBorder? shape,
  bool isScrollControlled = false,
  bool useSafeArea = false,
  Clip? clipBehavior,
}) {
  if (!isWideWeb(context)) {
    return showModalBottomSheet<T>(
      context: context,
      builder: builder,
      backgroundColor: backgroundColor,
      shape: shape,
      isScrollControlled: isScrollControlled,
      useSafeArea: useSafeArea,
      clipBehavior: clipBehavior,
    );
  }
  return showDialog<T>(
    context: context,
    builder: (ctx) {
      final mq = MediaQuery.of(ctx);
      final maxH = mq.size.height * 0.86;
      return Dialog(
        backgroundColor: backgroundColor ?? Theme.of(ctx).colorScheme.surface,
        insetPadding: const EdgeInsets.all(24),
        clipBehavior: Clip.antiAlias,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
        child: ConstrainedBox(
          constraints: BoxConstraints(maxWidth: Breakpoints.dialog, maxHeight: maxH),
          child: MediaQuery(
            // Sheets pad for the phone's bottom edge; a dialog has none.
            data: mq.copyWith(
              size: Size(Breakpoints.dialog, maxH),
              padding: mq.padding.copyWith(bottom: 0, top: 0),
              viewPadding: mq.viewPadding.copyWith(bottom: 0, top: 0),
            ),
            child: _InDialog(child: Builder(builder: builder)),
          ),
        ),
      );
    },
  );
}

class _InDialog extends InheritedWidget {
  const _InDialog({required super.child});

  static bool of(BuildContext context) => context.getInheritedWidgetOfExactType<_InDialog>() != null;

  @override
  bool updateShouldNotify(_InDialog oldWidget) => false;
}

/// Drop-in for [DraggableScrollableSheet] inside [showAppSheet]: in a
/// dialog it fills the dialog and scrolls normally.
class AppDraggableSheet extends StatefulWidget {
  const AppDraggableSheet({
    super.key,
    required this.builder,
    this.initialChildSize = 0.5,
    this.minChildSize = 0.25,
    this.maxChildSize = 1.0,
    this.expand = true,
    this.snap = false,
  });

  final ScrollableWidgetBuilder builder;
  final double initialChildSize;
  final double minChildSize;
  final double maxChildSize;
  final bool expand;
  final bool snap;

  @override
  State<AppDraggableSheet> createState() => _AppDraggableSheetState();
}

class _AppDraggableSheetState extends State<AppDraggableSheet> {
  final _controller = ScrollController();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (_InDialog.of(context)) {
      // Tall enough for the content the sheet would show when pulled up.
      final h = MediaQuery.sizeOf(context).height * math.max(widget.initialChildSize, 0.7);
      return SizedBox(height: h, child: widget.builder(context, _controller));
    }
    return DraggableScrollableSheet(
      initialChildSize: widget.initialChildSize,
      minChildSize: widget.minChildSize,
      maxChildSize: widget.maxChildSize,
      expand: widget.expand,
      snap: widget.snap,
      builder: widget.builder,
    );
  }
}
