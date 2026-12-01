// Renders the app's real screens at phone size for the visual guide.
// Scratch-branch only; run with --update-goldens to (re)write the PNGs.
import 'dart:io';

import 'package:community_alert_app/screens/agency_selection_screen.dart';
import 'package:community_alert_app/screens/consent_screen.dart';
import 'package:community_alert_app/screens/login_screen.dart';
import 'package:community_alert_app/screens/panic_screen.dart';
import 'package:community_alert_app/screens/register_screen.dart';
import 'package:community_alert_app/screens/settings_screen.dart';
import 'package:community_alert_app/services/api_service.dart';
import 'package:community_alert_app/services/auth_service.dart';
import 'package:community_alert_app/services/biometric_service.dart';
import 'package:community_alert_app/services/persistence_service.dart';
import 'package:community_alert_app/services/settings_service.dart';
import 'package:community_alert_app/services/sync_service.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:provider/provider.dart';
import 'package:shared_preferences/shared_preferences.dart';

class FakeAuth extends ChangeNotifier implements AuthService {
  FakeAuth({this.signedIn = false, this.biometrics = false, this.nin = false});
  final bool signedIn;
  final bool biometrics;
  final bool nin;

  @override
  bool get isAuthenticated => signedIn;
  @override
  String? get token => signedIn ? 'token' : null;
  @override
  String? get userId => signedIn ? '550e8400-e29b-41d4-a716-446655440000' : null;
  // What the app currently stores for every user after sign-in.
  @override
  String? get role => signedIn ? 'TRADITIONAL_RULER' : null;
  @override
  bool get ninVerified => nin;
  @override
  bool get duressMode => false;
  @override
  bool get isOnboarded => signedIn;
  @override
  Future<bool> isBiometricEnabled() async => biometrics;
  @override
  Future<BiometricAuthResult> loginWithBiometrics() async =>
      BiometricAuthResult.cancelled;
  @override
  Future<bool> login(String phoneNumber, String password) async => false;

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class FakeBiometrics extends Fake implements BiometricService {
  FakeBiometrics(this.available);
  final bool available;
  @override
  Future<bool> canAuthenticateWithBiometrics() async => available;
  @override
  Future<String> getBiometricTypeDescription() async => 'FINGERPRINT';
}

class FakePersistence extends Fake implements PersistenceService {}

class FakeApi extends Fake implements ApiService {}

class FakeSync extends Fake implements SyncService {}

Future<void> loadFamily(String family, List<String> files) async {
  final loader = FontLoader(family);
  for (final f in files) {
    final bytes = File(f).readAsBytesSync();
    loader.addFont(Future.value(ByteData.view(bytes.buffer)));
  }
  await loader.load();
}

Future<void> shoot(
  WidgetTester tester,
  String name,
  Widget screen, {
  FakeAuth? auth,
  bool biometrics = false,
  Future<void> Function(WidgetTester)? act,
}) async {
  // A 360x780 dp phone, captured at 3x: the app lays out at phone size and
  // is scaled up inside the capture so the PNG is 1080x2340 and crisp.
  tester.view.physicalSize = const Size(1080, 2340);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  debugDisableShadows = false;

  final authService = auth ?? FakeAuth();
  final settings = SettingsService();
  final app = MultiProvider(
      providers: [
        ChangeNotifierProvider<AuthService>.value(value: authService),
        Provider<BiometricService>.value(value: FakeBiometrics(biometrics)),
        Provider<PersistenceService>.value(value: FakePersistence()),
        Provider<ApiService>.value(value: FakeApi()),
        Provider<SyncService>.value(value: FakeSync()),
        ChangeNotifierProvider<SettingsService>.value(value: settings),
      ],
      // Same theme as lib/main.dart. 'Inter' is not bundled, so devices fall
      // back to their system font; Roboto is registered under that name here.
      child: MaterialApp(
        debugShowCheckedModeBanner: false,
        theme: ThemeData(
          brightness: Brightness.dark,
          primaryColor: const Color(0xFF00FF95),
          scaffoldBackgroundColor: const Color(0xFF050505),
          colorScheme: const ColorScheme.dark(
            primary: Color(0xFF00FF95),
            surface: Color(0xFF0A0A0A),
            error: Color(0xFFFF003C),
          ),
          fontFamily: 'Inter',
          textTheme: const TextTheme(
            headlineMedium: TextStyle(
              color: Colors.white,
              fontWeight: FontWeight.w900,
              letterSpacing: 2.0,
            ),
          ),
        ),
        home: screen,
      ),
  );
  await tester.pumpWidget(
    RepaintBoundary(
      key: const ValueKey('shot'),
      child: Transform.scale(
        scale: 3,
        alignment: Alignment.topLeft,
        child: Align(
          alignment: Alignment.topLeft,
          child: SizedBox(
            width: 360,
            height: 780,
            child: MediaQuery(
              data: const MediaQueryData(
                size: Size(360, 780),
                devicePixelRatio: 3,
                padding: EdgeInsets.only(top: 24),
                viewPadding: EdgeInsets.only(top: 24),
              ),
              child: app,
            ),
          ),
        ),
      ),
    ),
  );
  await tester.pump(const Duration(milliseconds: 300));
  if (act != null) await act(tester);
  await tester.pump(const Duration(milliseconds: 300));
  await expectLater(
      find.byKey(const ValueKey('shot')), matchesGoldenFile('shots/$name.png'));
  debugDisableShadows = true;
}

void main() {
  setUpAll(() async {
    SharedPreferences.setMockInitialValues({});
    const fonts = 'test/golden/fonts';
    final roboto = Directory(fonts)
        .listSync()
        .map((e) => e.path)
        .where((p) => p.contains('Roboto-') && p.endsWith('.ttf'))
        .toList();
    for (final family in ['Roboto', 'Inter', 'FlutterTest', 'sans-serif']) {
      await loadFamily(family, roboto);
    }
    for (final family in ['MaterialIcons', 'packages/material_ui/MaterialIcons']) {
      await loadFamily(family, ['$fonts/MaterialIcons-Regular.otf']);
    }
    for (final family in ['monospace', 'Courier', 'RobotoMono']) {
      await loadFamily(family, ['$fonts/Mono.ttf', '$fonts/Mono-Bold.ttf']);
    }
  });

  testWidgets('1 sign in', (t) => shoot(t, '01_sign_in', const LoginScreen()));

  testWidgets('2 sign in rejected', (t) {
    return shoot(t, '02_sign_in_rejected', const LoginScreen(),
        act: (t) async {
      await t.enterText(find.byType(TextField).at(0), '+2348012345678');
      await t.enterText(find.byType(TextField).at(1), 'wrong-pass');
      await t.ensureVisible(find.text('INITIALIZE SESSION'));
      await t.tap(find.text('INITIALIZE SESSION'));
      await t.pump(const Duration(milliseconds: 200));
      
    });
  });

  testWidgets('3 sign in with fingerprint', (t) {
    return shoot(t, '03_sign_in_fingerprint', const LoginScreen(),
        auth: FakeAuth(biometrics: true), biometrics: true);
  });

  testWidgets('4 request access', (t) {
    return shoot(t, '04_request_access', const RegisterScreen());
  });

  testWidgets('5 request access lower', (t) {
    return shoot(t, '05_request_access_more', const RegisterScreen(),
        act: (t) async {
      t.state<ScrollableState>(find.byType(Scrollable).first).position.jumpTo(520);
    });
  });

  testWidgets('6 home', (t) {
    return shoot(t, '06_home_emergency', const PanicScreen(),
        auth: FakeAuth(signedIn: true));
  });

  testWidgets('8 settings', (t) {
    return shoot(t, '08_settings', const SettingsScreen(),
        auth: FakeAuth(signedIn: true));
  });

  testWidgets('9 settings lower', (t) {
    return shoot(t, '09_settings_lower', const SettingsScreen(),
        auth: FakeAuth(signedIn: true), act: (t) async {
      t.state<ScrollableState>(find.byType(Scrollable).first).position.jumpTo(620);
    });
  });

  testWidgets('10 consent (not reachable today)', (t) {
    return shoot(
        t,
        '10_consent_unreached',
        ConsentScreen(onConsentGiven: () {}, onDecline: () {}));
  });

  testWidgets('11 agency selection (not reachable today)', (t) {
    return shoot(t, '11_agency_selection_unreached',
        const AgencySelectionScreen());
  });
}
