import 'dart:async';
import 'dart:convert';
import 'dart:ui' as ui;

import 'package:camera_platform_interface/camera_platform_interface.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:image_picker_platform_interface/image_picker_platform_interface.dart';
import 'package:travelbuddy/models/buddy_account.dart';
import 'package:travelbuddy/screens/screen2_identity.dart';
import 'package:travelbuddy/screens/selfie_camera_screen.dart';
import 'package:travelbuddy/services/app_functions.dart';
import 'package:travelbuddy/services/buddy_service.dart';

late Uint8List picture;

class FakePicker extends ImagePickerPlatform {
  final sources = <ImageSource>[];
  Object? failure;
  bool cancelled = false;

  @override
  Future<XFile?> getImageFromSource({
    required ImageSource source,
    ImagePickerOptions options = const ImagePickerOptions(),
  }) async {
    sources.add(source);
    if (failure != null) throw failure!;
    return cancelled ? null : XFile.fromData(picture);
  }
}

class FakeCamera extends CameraPlatform {
  List<CameraDescription> cameras = const [
    CameraDescription(
      name: 'rear',
      lensDirection: CameraLensDirection.back,
      sensorOrientation: 90,
    ),
    CameraDescription(
      name: 'selfie',
      lensDirection: CameraLensDirection.front,
      sensorOrientation: 270,
    ),
  ];
  CameraException? refusal;

  /// Stays open, as on a phone.
  final _errors = StreamController<CameraErrorEvent>.broadcast();
  final opened = <String>[];
  bool? audio;
  int closed = 0;

  @override
  Future<List<CameraDescription>> availableCameras() async => cameras;

  @override
  Future<int> createCameraWithSettings(
      CameraDescription cameraDescription, MediaSettings mediaSettings) async {
    if (refusal != null) throw refusal!;
    opened.add(cameraDescription.name);
    audio = mediaSettings.enableAudio;
    return opened.length;
  }

  @override
  Future<void> initializeCamera(int cameraId,
      {ImageFormatGroup imageFormatGroup = ImageFormatGroup.unknown}) async {}

  @override
  Stream<CameraInitializedEvent> onCameraInitialized(int cameraId) =>
      Stream.value(CameraInitializedEvent(cameraId, 1280, 720,
          ExposureMode.auto, false, FocusMode.auto, false));

  @override
  Stream<CameraErrorEvent> onCameraError(int cameraId) => _errors.stream;

  @override
  Stream<CameraClosingEvent> onCameraClosing(int cameraId) =>
      const Stream.empty();

  @override
  Stream<DeviceOrientationChangedEvent> onDeviceOrientationChanged() =>
      const Stream.empty();

  @override
  Widget buildPreview(int cameraId) => const ColoredBox(color: Colors.teal);

  @override
  Future<XFile> takePicture(int cameraId) async => XFile.fromData(picture);

  @override
  Future<void> dispose(int cameraId) async => closed++;
}

void main() {
  late FakePicker picker;
  late FakeCamera camera;
  late List<Map<String, Object?>> sent;
  Object? failure;

  setUp(() {
    ImagePickerPlatform.instance = picker = FakePicker();
    CameraPlatform.instance = camera = FakeCamera();
    sent = [];
    failure = null;
    final original = BuddyService.instance;
    addTearDown(() => BuddyService.instance = original);
    BuddyService.instance = BuddyService(send: (body) async {
      sent.add(body);
      if (failure != null) throw failure!;
      return {
        'buddy': {'id_type': body['id_type'], 'id_submitted_at': 'now'},
      };
    });
  });

  Future<void> open(WidgetTester tester,
      {double width = 360, double text = 1}) async {
    // The real fonts, because the test font is far wider.
    await tester.runAsync(() async {
      final families =
          jsonDecode(await rootBundle.loadString('FontManifest.json')) as List;
      for (final family in families) {
        final loader = FontLoader(family['family'] as String);
        for (final font in family['fonts'] as List) {
          loader.addFont(rootBundle.load(font['asset'] as String));
        }
        await loader.load();
      }
      final recorder = ui.PictureRecorder();
      Canvas(recorder)
        ..drawRect(const Rect.fromLTWH(0, 0, 300, 400),
            Paint()..color = const Color(0xFF8AA7C4))
        ..drawCircle(const Offset(150, 180), 90,
            Paint()..color = const Color(0xFFE2B690));
      final image = recorder.endRecording().toImageSync(300, 400);
      picture = (await image.toByteData(format: ui.ImageByteFormat.png))!
          .buffer
          .asUint8List();
    });
    tester.view.physicalSize = Size(width, 804);
    tester.view.devicePixelRatio = 1;
    tester.platformDispatcher.textScaleFactorTestValue = text;
    addTearDown(tester.view.reset);
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
    await tester.pumpWidget(MaterialApp(
      key: UniqueKey(),
      home: Builder(
        builder: (context) => TextButton(
          onPressed: () => Navigator.of(context).push(MaterialPageRoute<void>(
            builder: (_) =>
                const Screen2IdentityVerification(account: BuddyAccount()),
          )),
          child: const Text('Open'),
        ),
      ),
    ));
    await tester.tap(find.text('Open'));
    await tester.pumpAndSettle();
  }

  // Not pumpAndSettle: the loading circle in the camera never stops.
  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 8; i++) {
      await tester.runAsync(() => Future<void>.delayed(Duration.zero));
      await tester.pump(const Duration(milliseconds: 100));
    }
  }

  Future<void> tap(WidgetTester tester, String text) async {
    await tester.ensureVisible(find.text(text).last);
    await settle(tester);
    await tester.tap(find.text(text).last);
    await settle(tester);
  }

  Future<void> addSelfie(WidgetTester tester) async {
    await tap(tester, 'Take a Selfie');
    await tap(tester, 'Capture Selfie');
    await tap(tester, 'Use This Photo');
  }

  testWidgets('photos come from the camera, gallery and front camera',
      (tester) async {
    await open(tester);
    await tap(tester, 'Send for Review');
    expect(find.textContaining('front of your ID.'), findsOneWidget);

    await tap(tester, 'Front Side');
    await tap(tester, 'Take Photo');
    await tap(tester, 'Back Side');
    await tap(tester, 'Choose from Gallery');
    expect(picker.sources, [ImageSource.camera, ImageSource.gallery]);
    await tap(tester, 'Send for Review');
    expect(find.text('Take a selfie.'), findsOneWidget);
    expect(sent, isEmpty);

    await tap(tester, 'Take a Selfie');
    expect(camera.opened, ['selfie']);
    expect(camera.audio, isFalse);
    await tap(tester, 'Capture Selfie');
    await tap(tester, 'Retake');
    expect(camera.opened, ['selfie', 'selfie']);
    await tap(tester, 'Capture Selfie');
    await tap(tester, 'Use This Photo');
    expect(find.byType(SelfieCameraScreen), findsNothing);
    expect(camera.closed, 2);
    expect(find.text('Take a Selfie'), findsNothing);

    // Nothing is lost when sending fails.
    failure = Exception('offline');
    await tap(tester, 'Send for Review');
    expect(find.textContaining('were not sent'), findsOneWidget);
    failure = const AppFunctionConflict('You are already verified.');
    await tap(tester, 'Send for Review');
    expect(find.text('You are already verified.'), findsOneWidget);
    failure = null;
    await tap(tester, 'Send for Review');
    final body = sent.last;
    expect(body['action'], 'identity');
    expect(body['id_type'], 'Aadhaar Card');
    for (final photo in ['front', 'back', 'selfie']) {
      expect(base64Decode(body[photo]! as String), picture);
    }
    expect(find.byType(Screen2IdentityVerification), findsNothing);
  });

  testWidgets('a photo can be removed, and a new ID type clears both',
      (tester) async {
    await open(tester);
    await tap(tester, 'Front Side');
    await tap(tester, 'Choose from Gallery');
    expect(find.text('Front Side'), findsNothing);
    await tester.tap(find.byTooltip('Remove photo: Front Side'));
    await settle(tester);
    expect(find.text('Front Side'), findsOneWidget);

    await tap(tester, 'Front Side');
    await tap(tester, 'Choose from Gallery');
    await tap(tester, 'Passport');
    expect(find.text('Front Side'), findsOneWidget);
    await tap(tester, 'Front Side');
    await tap(tester, 'Choose from Gallery');
    await addSelfie(tester);
    await tap(tester, 'Send for Review');
    expect(sent.single['id_type'], 'Passport');
    expect(sent.single['back'], isNull);
  });

  testWidgets('cancelling and refused permissions are handled', (tester) async {
    await open(tester);
    picker.cancelled = true;
    await tap(tester, 'Front Side');
    await tap(tester, 'Take Photo');
    expect(find.byType(SnackBar), findsNothing);
    picker.failure = PlatformException(code: 'camera_access_denied');
    await tap(tester, 'Front Side');
    await tap(tester, 'Take Photo');
    expect(find.textContaining('Allow camera access'), findsOneWidget);

    camera.refusal = CameraException('CameraAccessDenied', 'no');
    await tap(tester, 'Take a Selfie');
    expect(find.text('Open Settings'), findsOneWidget);
    camera.refusal = null;
    await tap(tester, 'Try Again');
    expect(find.text('Capture Selfie'), findsOneWidget);
    expect(camera.opened, ['selfie']);
  });

  testWidgets('the rear camera is never used for a selfie', (tester) async {
    camera.cameras = [camera.cameras.first];
    await open(tester);
    await tap(tester, 'Take a Selfie');
    expect(find.textContaining('No front camera'), findsOneWidget);
    expect(camera.opened, isEmpty);
  });

  testWidgets('the camera is released in the background', (tester) async {
    await open(tester);
    await tap(tester, 'Take a Selfie');
    for (final state in [
      AppLifecycleState.inactive,
      AppLifecycleState.hidden,
      AppLifecycleState.paused,
    ]) {
      tester.binding.handleAppLifecycleStateChanged(state);
    }
    await settle(tester);
    expect(camera.closed, 1);
    for (final state in [
      AppLifecycleState.hidden,
      AppLifecycleState.inactive,
      AppLifecycleState.resumed,
    ]) {
      tester.binding.handleAppLifecycleStateChanged(state);
    }
    await settle(tester);
    expect(camera.opened, ['selfie', 'selfie']);
  });

  testWidgets('the screens fit narrow phones and large text', (tester) async {
    for (final width in [320.0, 411.0]) {
      for (final text in [1.0, 1.3]) {
        await open(tester, width: width, text: text);
        await tap(tester, 'Passport');
        await tap(tester, 'Front Side');
        await tap(tester, 'Choose from Gallery');
        await addSelfie(tester);
        expect(tester.takeException(), isNull, reason: '$width at $text');
      }
    }
  });
}
