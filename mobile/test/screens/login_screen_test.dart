import 'package:community_alert_app/screens/login_screen.dart';
import 'package:community_alert_app/services/auth_service.dart';
import 'package:community_alert_app/services/biometric_service.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';

class FakeAuth extends ChangeNotifier implements AuthService {
  bool accept = false;
  String? phone;
  String? password;

  @override
  Future<bool> isBiometricEnabled() async => false;

  @override
  Future<bool> login(String phoneNumber, String password) async {
    phone = phoneNumber;
    this.password = password;
    return accept;
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class FakeBiometrics extends Fake implements BiometricService {
  @override
  Future<bool> canAuthenticateWithBiometrics() async => false;
}

Future<void> showLogin(WidgetTester tester, FakeAuth auth) async {
  // A typical phone screen, so the layout matches what users see.
  tester.view.physicalSize = const Size(1080, 2400);
  tester.view.devicePixelRatio = 3;
  addTearDown(tester.view.reset);

  await tester.pumpWidget(
    MultiProvider(
      providers: [
        ChangeNotifierProvider<AuthService>.value(value: auth),
        Provider<BiometricService>.value(value: FakeBiometrics()),
      ],
      child: const MaterialApp(home: LoginScreen()),
    ),
  );
  await tester.pump();
}

Future<void> signIn(WidgetTester tester, String phone, String password) async {
  await tester.enterText(find.byType(TextField).at(0), phone);
  await tester.enterText(find.byType(TextField).at(1), password);
  await tester.ensureVisible(find.text('INITIALIZE SESSION'));
  await tester.tap(find.text('INITIALIZE SESSION'));
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 100));
}

void main() {
  testWidgets('sends the entered credentials and shows a rejection',
      (tester) async {
    final auth = FakeAuth();
    await showLogin(tester, auth);

    await signIn(tester, '+2348000000100', 'wrong-password');

    expect(auth.phone, '+2348000000100');
    expect(auth.password, 'wrong-password');
    expect(find.text('INVALID CREDENTIALS // ACCESS DENIED'), findsOneWidget);
  });

  testWidgets('shows no error after a successful sign-in', (tester) async {
    final auth = FakeAuth()..accept = true;
    await showLogin(tester, auth);

    await signIn(tester, '+2348000000100', 'correct-password');

    expect(find.text('INVALID CREDENTIALS // ACCESS DENIED'), findsNothing);
  });

  testWidgets('does not offer biometric sign-in until it is set up',
      (tester) async {
    await showLogin(tester, FakeAuth());

    expect(find.text('QUICK ACCESS'), findsNothing);
  });
}
