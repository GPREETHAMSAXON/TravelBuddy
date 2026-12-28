import 'package:flutter/material.dart';

import '../theme/app_theme.dart';
import '../theme/app_typography.dart';

/// A login form field: icon, label and input in one card that lights up while
/// it is being edited. Every field has the same height.
class LoginInputField extends StatefulWidget {
  final String label;
  final String hint;
  final IconData icon;
  final TextEditingController controller;
  final TextInputType? keyboardType;
  final TextInputAction textInputAction;
  final Iterable<String>? autofillHints;
  final ValueChanged<String>? onSubmitted;

  /// Shows the show/hide button and hides the text until it is pressed.
  final bool isPassword;
  final bool obscureText;
  final VoidCallback? onToggleVisibility;

  const LoginInputField({
    super.key,
    required this.label,
    required this.hint,
    required this.icon,
    required this.controller,
    this.keyboardType,
    this.textInputAction = TextInputAction.next,
    this.autofillHints,
    this.onSubmitted,
    this.isPassword = false,
    this.obscureText = false,
    this.onToggleVisibility,
  });

  @override
  State<LoginInputField> createState() => _LoginInputFieldState();
}

class _LoginInputFieldState extends State<LoginInputField> {
  final FocusNode _focusNode = FocusNode();

  @override
  void initState() {
    super.initState();
    _focusNode.addListener(() => setState(() {}));
  }

  @override
  void dispose() {
    _focusNode.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final focused = _focusNode.hasFocus;
    return GestureDetector(
      onTap: _focusNode.requestFocus,
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 180),
        constraints: const BoxConstraints(minHeight: 68),
        padding: const EdgeInsets.fromLTRB(12, 8, 6, 8),
        decoration: BoxDecoration(
          color: focused ? Colors.white : AppTheme.inputBg,
          borderRadius: BorderRadius.circular(20),
          border: Border.all(
            color: focused ? AppTheme.primaryOrange : AppTheme.softBorder,
            width: 1.2,
          ),
          boxShadow: [
            BoxShadow(
              color: const Color(0xFFDC9566)
                  .withValues(alpha: focused ? 0.24 : 0.14),
              blurRadius: focused ? 20 : 14,
              offset: const Offset(0, 5),
            ),
          ],
        ),
        child: Row(
          children: [
            Container(
              width: 42,
              height: 42,
              decoration: BoxDecoration(
                color: AppTheme.iconBoxBg,
                borderRadius: BorderRadius.circular(13),
              ),
              child: Icon(widget.icon, color: AppTheme.iconOrange, size: 20),
            ),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(
                    widget.label,
                    style: AppTypography.label(
                      color:
                          focused ? AppTheme.primaryOrange : AppTheme.slateText,
                    ),
                  ),
                  TextField(
                    controller: widget.controller,
                    focusNode: _focusNode,
                    obscureText: widget.isPassword && widget.obscureText,
                    keyboardType: widget.keyboardType,
                    textInputAction: widget.textInputAction,
                    autofillHints: widget.autofillHints,
                    onSubmitted: widget.onSubmitted,
                    autocorrect: false,
                    enableSuggestions: false,
                    cursorColor: AppTheme.primaryOrange,
                    style: AppTypography.input(color: AppTheme.darkNavy),
                    decoration: InputDecoration(
                      isDense: true,
                      contentPadding: const EdgeInsets.symmetric(vertical: 3),
                      border: InputBorder.none,
                      hintText: widget.hint,
                      hintStyle:
                          AppTypography.input(color: AppTheme.lightSlate),
                    ),
                  ),
                ],
              ),
            ),
            if (widget.isPassword)
              IconButton(
                tooltip: widget.obscureText ? 'Show password' : 'Hide password',
                icon: Icon(
                  widget.obscureText
                      ? Icons.visibility_outlined
                      : Icons.visibility_off_outlined,
                  color: AppTheme.slateText,
                  size: 20,
                ),
                onPressed: widget.onToggleVisibility,
              ),
          ],
        ),
      ),
    );
  }
}
