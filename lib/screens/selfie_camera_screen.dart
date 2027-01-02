import 'dart:async';
import 'dart:typed_data';

import 'package:camera/camera.dart';
import 'package:flutter/material.dart';
import 'package:permission_handler/permission_handler.dart';

import '../theme/app_theme.dart';
import '../theme/app_typography.dart';
import '../widgets/gradient_button.dart';

/// Opens the front camera and gives back the selfie the person keeps, or null.
class SelfieCameraScreen extends StatefulWidget {
  const SelfieCameraScreen({super.key});

  @override
  State<SelfieCameraScreen> createState() => _SelfieCameraScreenState();
}

class _SelfieCameraScreenState extends State<SelfieCameraScreen>
    with WidgetsBindingObserver {
  CameraController? _camera;
  Uint8List? _photo;
  String? _problem;
  bool _denied = false;
  bool _opening = false;
  bool _taking = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _open();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _camera?.dispose();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      if (_photo == null) _open();
    } else if (state == AppLifecycleState.paused) {
      // Another app may need the camera.
      _close();
    }
  }

  void _close() {
    final camera = _camera;
    if (camera == null) return;
    setState(() => _camera = null);
    camera.dispose();
  }

  Future<void> _open() async {
    if (_opening || _camera != null) return;
    _opening = true;
    setState(() {
      _problem = null;
      _denied = false;
    });
    CameraController? camera;
    try {
      final front = (await availableCameras())
          .where((c) => c.lensDirection == CameraLensDirection.front)
          .firstOrNull;
      if (front == null) {
        _problem = 'No front camera was found on this device.';
        return;
      }
      camera = CameraController(
        front,
        ResolutionPreset.high,
        enableAudio: false,
      );
      await camera.initialize();
      if (mounted) {
        _camera = camera;
        camera = null;
      }
    } on CameraException catch (error) {
      debugPrint('Selfie camera error: ${error.code}');
      _denied = error.code.startsWith('CameraAccess');
      _problem = _denied
          ? 'Allow camera access to take your selfie.'
          : 'The camera could not be opened. Please try again.';
    } catch (error) {
      debugPrint('Selfie camera error: $error');
      _problem = 'The camera could not be opened. Please try again.';
    } finally {
      _opening = false;
      unawaited(camera?.dispose());
      if (mounted) setState(() {});
    }
  }

  Future<void> _take() async {
    final camera = _camera;
    if (camera == null || _taking) return;
    setState(() => _taking = true);
    try {
      final photo = await (await camera.takePicture()).readAsBytes();
      if (!mounted) return;
      setState(() => _photo = photo);
      _close();
    } catch (error) {
      debugPrint('Selfie was not taken: $error');
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            'The photo was not taken. Please try again.',
            style: AppTypography.notification(color: Colors.white),
          ),
          backgroundColor: AppTheme.darkNavy,
        ),
      );
    } finally {
      if (mounted) setState(() => _taking = false);
    }
  }

  void _retake() {
    setState(() => _photo = null);
    _open();
  }

  @override
  Widget build(BuildContext context) {
    final photo = _photo;
    return Scaffold(
      backgroundColor: AppTheme.creamBg,
      appBar: AppBar(
        backgroundColor: AppTheme.creamBg,
        surfaceTintColor: Colors.transparent,
        foregroundColor: AppTheme.darkNavy,
        title: Text('Take a Selfie', style: AppTypography.sectionTitle()),
      ),
      body: SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(20, 8, 20, 16),
          child: _problem != null
              ? _buildProblem(_problem!)
              : Column(
                  children: [
                    Expanded(
                      child: Center(
                        child: AspectRatio(
                          aspectRatio: 3 / 4,
                          child: _oval(photo != null
                              ? Image.memory(
                                  photo,
                                  fit: BoxFit.cover,
                                  gaplessPlayback: true,
                                )
                              : _preview()),
                        ),
                      ),
                    ),
                    const SizedBox(height: 16),
                    Text(
                      photo == null
                          ? 'Keep your face inside the oval, in good light.'
                          : 'Is your face clear and easy to see?',
                      textAlign: TextAlign.center,
                      style: AppTypography.bodySmall(color: AppTheme.slateText),
                    ),
                    const SizedBox(height: 16),
                    if (photo == null)
                      GradientButton(
                        text: 'Capture Selfie',
                        showArrow: false,
                        isLoading: _taking,
                        onPressed: _camera == null ? null : _take,
                      )
                    else ...[
                      GradientButton(
                        text: 'Use This Photo',
                        showArrow: false,
                        onPressed: () => Navigator.pop(context, photo),
                      ),
                      TextButton(
                        onPressed: _retake,
                        child: Text(
                          'Retake',
                          style: AppTypography.button(
                            color: AppTheme.primaryOrange,
                          ),
                        ),
                      ),
                    ],
                  ],
                ),
        ),
      ),
    );
  }

  Widget _oval(Widget child) => Container(
        foregroundDecoration: const ShapeDecoration(
          shape: OvalBorder(
            side: BorderSide(color: AppTheme.primaryOrange, width: 3),
          ),
        ),
        child: ClipOval(
          child: ColoredBox(color: AppTheme.iconBoxBg, child: child),
        ),
      );

  Widget _preview() {
    final camera = _camera;
    final size = camera?.value.previewSize;
    if (camera == null || size == null) {
      return const Center(
        child: CircularProgressIndicator(color: AppTheme.primaryOrange),
      );
    }
    // The preview size is given sideways, as the sensor sees it.
    return FittedBox(
      fit: BoxFit.cover,
      clipBehavior: Clip.hardEdge,
      child: SizedBox(
        width: size.shortestSide,
        height: size.longestSide,
        child: CameraPreview(camera),
      ),
    );
  }

  Widget _buildProblem(String message) => Center(
        child: SingleChildScrollView(
          child: Column(
            children: [
              const Icon(
                Icons.no_photography_outlined,
                color: AppTheme.primaryOrange,
                size: 44,
              ),
              const SizedBox(height: 16),
              Text(
                message,
                textAlign: TextAlign.center,
                style: AppTypography.body(color: AppTheme.darkNavy),
              ),
              const SizedBox(height: 24),
              GradientButton(
                text: 'Try Again',
                showArrow: false,
                onPressed: _open,
              ),
              if (_denied)
                TextButton(
                  onPressed: openAppSettings,
                  child: Text(
                    'Open Settings',
                    style: AppTypography.button(color: AppTheme.primaryOrange),
                  ),
                ),
            ],
          ),
        ),
      );
}
