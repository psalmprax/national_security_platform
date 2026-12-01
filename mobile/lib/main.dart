import 'package:material_ui/material_ui.dart';
import 'package:provider/provider.dart';
import 'screens/panic_screen.dart';
import 'screens/login_screen.dart';
import 'screens/consent_screen.dart';
import 'services/persistence_service.dart';
import 'services/api_service.dart';
import 'services/sync_service.dart';
import 'services/auth_service.dart';
import 'services/inbox_service.dart';
import 'services/push_service.dart';
import 'services/biometric_service.dart';
import 'services/settings_service.dart';
import 'services/ads_service.dart';
import 'services/subscription_service.dart';
import 'services/device_position.dart';
import 'services/duress_reporter.dart';
import 'services/deployment_service.dart';
import 'services/warnings_service.dart';

void main() async {
  WidgetsFlutterBinding.ensureInitialized();

  final persistenceService = PersistenceService();
  await persistenceService.init();

  final apiService = ApiService();
  final biometricService = BiometricService();
  final authService = AuthService(apiService, biometricService);
  // Under duress the app unlocks as normal and silently tells responders.
  authService.duressReporter = DuressReporter(
    apiService,
    DevicePosition().current,
    queue: (alert) => persistenceService.saveAlert(alert).then((_) {}),
  );
  await authService.checkAuthStatus();

  final settingsService = SettingsService();
  await settingsService.init();

  // Which country this deployment serves (its dialling code, area names,
  // data-protection law); the last copy is kept for offline starts.
  final deploymentService = DeploymentService(apiService);
  deploymentService.load();

  final subscriptionService = SubscriptionService();
  await subscriptionService.initialize();

  final adService = AdService();
  await adService.initialize();

  final syncService = SyncService(persistenceService, apiService, authService);
  syncService.startAutoSync();

  // Messages for the signed-in user: live over MQTT while the app is open,
  // push notifications while it is closed.
  final inboxService = InboxService(apiService);
  // Public warnings for the country, live on the same link; those for where
  // the phone is come first.
  final warningsService =
      WarningsService(apiService, position: DevicePosition().current);
  inboxService.onWarning = warningsService.receive;
  warningsService.load();
  // Firebase, or UnifiedPush through the deployment's own push server.
  final pushService =
      PushService(apiService, unifiedPush: UnifiedPushLink.forPlatform());
  String? inboxToken;
  void followSession() {
    final token = authService.isAuthenticated ? authService.token : null;
    if (token == inboxToken) return;
    final previous = inboxToken;
    inboxToken = token;
    if (token == null) {
      inboxService.stop();
      pushService.stop(previous);
    } else {
      inboxService.start(
        token: token,
        duress: authService.duressMode,
        language:
            WidgetsBinding.instance.platformDispatcher.locale.languageCode,
      );
      pushService.start(
        sessionToken: token,
        duress: authService.duressMode,
        onMessage: inboxService.refresh,
      );
    }
  }

  authService.addListener(followSession);
  followSession();
  // Catch up when the app returns to the foreground.
  AppLifecycleListener(onResume: () {
    inboxService.resume();
    warningsService.load();
  });

  runApp(
    MultiProvider(
      providers: [
        ChangeNotifierProvider<AuthService>.value(value: authService),
        Provider<BiometricService>.value(value: biometricService),
        Provider<PersistenceService>.value(value: persistenceService),
        Provider<ApiService>.value(value: apiService),
        Provider<SyncService>.value(value: syncService),
        ChangeNotifierProvider<SettingsService>.value(value: settingsService),
        ChangeNotifierProvider<InboxService>.value(value: inboxService),
        ChangeNotifierProvider<WarningsService>.value(value: warningsService),
        ChangeNotifierProvider<DeploymentService>.value(
            value: deploymentService),
      ],
      child: const CommunityAlertApp(),
    ),
  );
}

class CommunityAlertApp extends StatelessWidget {
  const CommunityAlertApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'National Security Platform',
      theme: _buildTheme(),
      home: Consumer<AuthService>(
        builder: (context, auth, _) {
          if (!auth.isAuthenticated) {
            return const LoginScreen();
          }
          return const PanicScreen();
        },
      ),
    );
  }

  ThemeData _buildTheme() {
    return ThemeData(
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
    );
  }
}

/// Wrapper that shows consent screen if needed
class ConsentWrapper extends StatefulWidget {
  final Widget child;

  const ConsentWrapper({super.key, required this.child});

  @override
  State<ConsentWrapper> createState() => _ConsentWrapperState();
}

class _ConsentWrapperState extends State<ConsentWrapper> {
  bool _showConsent = false;
  bool _isLoading = true;

  @override
  void initState() {
    super.initState();
    _checkConsent();
  }

  Future<void> _checkConsent() async {
    final hasConsent = await hasGivenConsent();
    setState(() {
      _showConsent = !hasConsent;
      _isLoading = false;
    });
  }

  @override
  Widget build(BuildContext context) {
    if (_isLoading) {
      return const Scaffold(
        body: Center(child: CircularProgressIndicator()),
      );
    }

    if (_showConsent) {
      return ConsentScreen(
        onConsentGiven: () {
          setState(() => _showConsent = false);
        },
        onDecline: () {
          // User declined - show limited functionality message
          showDialog(
            context: context,
            barrierDismissible: false,
            builder: (context) => AlertDialog(
              title: const Text('Limited Access'),
              content: const Text(
                'Without providing consent, some features may be limited. '
                'You can change your preferences anytime in Settings.',
              ),
              actions: [
                TextButton(
                  onPressed: () {
                    Navigator.pop(context);
                    setState(() => _showConsent = false);
                  },
                  child: const Text('Continue'),
                ),
              ],
            ),
          );
        },
      );
    }

    return widget.child;
  }
}
