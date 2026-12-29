import 'package:flutter/material.dart';

import '../theme/app_theme.dart';
import 'gradient_button.dart';

/// A labelled text field in the app's style, with an error line under it.
class AppField extends StatelessWidget {
  const AppField({
    super.key,
    required this.label,
    required this.controller,
    required this.icon,
    this.error,
    this.obscure = false,
    this.onToggleObscure,
    this.keyboardType,
    this.hint,
    this.autofillHints,
    this.textInputAction,
    this.onSubmitted,
    this.maxLength,
  });

  final String label;
  final TextEditingController controller;
  final IconData icon;
  final String? error;
  final bool obscure;
  final VoidCallback? onToggleObscure;
  final TextInputType? keyboardType;
  final String? hint;
  final Iterable<String>? autofillHints;
  final TextInputAction? textInputAction;
  final ValueChanged<String>? onSubmitted;
  final int? maxLength;

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
          decoration: BoxDecoration(
            color: AppTheme.inputBg,
            borderRadius: BorderRadius.circular(20),
            border: Border.all(color: error != null ? AppTheme.primaryRed : AppTheme.softBorder),
          ),
          child: Row(
            children: [
              Container(
                width: 40,
                height: 40,
                decoration: BoxDecoration(color: AppTheme.iconBoxBg, borderRadius: BorderRadius.circular(12)),
                child: Icon(icon, color: AppTheme.iconOrange, size: 20),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(label,
                        style: AppTheme.sans(fontSize: 11, fontWeight: FontWeight.w500, color: AppTheme.lightSlate)),
                    TextField(
                      controller: controller,
                      obscureText: obscure,
                      keyboardType: keyboardType,
                      autofillHints: autofillHints,
                      textInputAction: textInputAction,
                      onSubmitted: onSubmitted,
                      maxLength: maxLength,
                      style: AppTheme.sans(fontSize: 13.5, fontWeight: FontWeight.w600),
                      decoration: InputDecoration(
                        isDense: true,
                        hintText: hint,
                        counterText: '',
                        contentPadding: const EdgeInsets.only(top: 2, bottom: 2),
                        border: InputBorder.none,
                      ),
                    ),
                  ],
                ),
              ),
              if (onToggleObscure != null)
                IconButton(
                  icon: Icon(obscure ? Icons.visibility_outlined : Icons.visibility_off_outlined,
                      color: AppTheme.lightSlate, size: 20),
                  onPressed: onToggleObscure,
                ),
            ],
          ),
        ),
        if (error != null)
          Padding(
            padding: const EdgeInsets.only(left: 14, top: 4),
            child: Text(error!, style: AppTheme.sans(fontSize: 11.5, color: AppTheme.primaryRed)),
          ),
      ],
    );
  }
}

/// The gradient button, with a spinner while [busy].
class BusyButton extends StatelessWidget {
  const BusyButton({super.key, required this.text, required this.busy, required this.onPressed});

  final String text;
  final bool busy;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    return Stack(
      alignment: Alignment.center,
      children: [
        GradientButton(text: busy ? '' : text, showArrow: !busy, onPressed: busy ? () {} : onPressed),
        if (busy)
          const SizedBox(
            width: 22,
            height: 22,
            child: CircularProgressIndicator(strokeWidth: 2.5, color: Colors.white),
          ),
      ],
    );
  }
}

/// A red box with an error message.
class ErrorBanner extends StatelessWidget {
  const ErrorBanner(this.message, {super.key});
  final String? message;

  @override
  Widget build(BuildContext context) {
    if (message == null) return const SizedBox.shrink();
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(bottom: 12),
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: const Color(0xFFFFEBEE),
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: const Color(0xFFFFCDD2)),
      ),
      child: Text(message!, style: AppTheme.sans(fontSize: 12.5, color: const Color(0xFFB71C1C))),
    );
  }
}

/// A plain page with the app's background, a back button and a title.
class SimplePage extends StatelessWidget {
  const SimplePage({super.key, required this.title, required this.children, this.subtitle});

  final String title;
  final String? subtitle;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(
        backgroundColor: AppTheme.creamBg,
        elevation: 0,
        foregroundColor: AppTheme.darkNavy,
      ),
      body: SafeArea(
        top: false,
        child: ListView(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 32),
          children: [
            Text(title, style: AppTheme.serif(fontSize: 26)),
            if (subtitle != null) ...[
              const SizedBox(height: 6),
              Text(subtitle!, style: AppTheme.sans(fontSize: 13, color: AppTheme.slateText, height: 1.4)),
            ],
            const SizedBox(height: 20),
            ...children,
          ],
        ),
      ),
    );
  }
}

/// Turns a local phone number into E.164 (+91 by default).
String toE164(String input, {String countryCode = '+91'}) {
  final digits = input.replaceAll(RegExp(r'[^0-9+]'), '');
  if (digits.isEmpty) return '';
  if (digits.startsWith('+')) return digits;
  if (digits.startsWith('0')) return '$countryCode${digits.substring(1)}';
  return '$countryCode$digits';
}

bool looksLikeEmail(String s) => RegExp(r'^[^@\s]+@[^@\s]+\.[^@\s]+$').hasMatch(s.trim());
