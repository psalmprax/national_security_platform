import 'package:material_ui/material_ui.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter/foundation.dart' show kIsWeb;
import 'api_service.dart';
import 'biometric_service.dart';
import 'duress_reporter.dart';
import 'token_claims.dart';
import 'dart:math';
import 'dart:convert';
import 'package:crypto/crypto.dart';

class AuthService extends ChangeNotifier {
  final ApiService _apiService;
  final BiometricService _biometricService;
  final _storage = const FlutterSecureStorage();

  String? _token;
  String? _userId;
  String? _role;
  bool _isAuthenticated = false;
  bool _isOnboarded = false;
  bool _duressMode = false;
  bool _ninVerified = false;

  String? get token => _token;
  String? get userId => _userId;
  String? get role => _role;
  bool get isAuthenticated => _isAuthenticated;
  bool get isOnboarded => _isOnboarded;
  bool get duressMode => _duressMode;
  bool get ninVerified => _ninVerified;

  AuthService(this._apiService, this._biometricService);

  /// Sends the silent duress alert; set once at start-up.
  DuressReporter? duressReporter;

  Future<void> checkAuthStatus() async {
    if (kIsWeb) {
      _isAuthenticated =
          false; // Start fresh on web for now as storage might be unreliable
      notifyListeners();
      return;
    }
    _token = await _storage.read(key: 'jwt_token');
    _userId = await _storage.read(key: 'user_id');
    _role = await _storage.read(key: 'user_role');
    _isOnboarded = await _storage.read(key: 'is_onboarded') == 'true';
    _duressMode = await _storage.read(key: 'duress_mode') == 'true';
    _ninVerified = await _storage.read(key: 'nin_verified') == 'true';

    _isAuthenticated = _token != null;
    notifyListeners();
  }

  Future<bool> login(String phoneNumber, String password) async {
    final response = await _apiService.login(phoneNumber, password);
    if (response != null && response['success'] == true) {
      _token = response['token'];
      // Who we are signed in as comes from the session token itself.
      final claims = tokenClaims(_token);
      _userId = claims?['user_id'] as String?;
      _role = claims?['role'] as String?;

      if (kIsWeb) {
        _isAuthenticated = true;
        _duressMode = false;
        notifyListeners();
        return true;
      }
      await _storage.write(key: 'jwt_token', value: _token);
      await _storage.write(key: 'user_id', value: _userId);
      await _storage.write(key: 'user_role', value: _role);

      // Store credential hash for biometric auth
      final credentialHash = _hashCredentials(phoneNumber, password);
      await _storage.write(key: 'credential_hash', value: credentialHash);

      _isAuthenticated = true;
      _duressMode = false;
      notifyListeners();
      return true;
    }
    return false;
  }

  /// Login using biometrics
  Future<BiometricAuthResult> loginWithBiometrics() async {
    // Check if biometric is enabled
    if (!await _biometricService.isBiometricEnabled()) {
      return BiometricAuthResult.notAvailable;
    }

    // Authenticate
    final result = await _biometricService.authenticate();

    if (result == BiometricAuthResult.success) {
      // Retrieve stored credentials
      _token = await _storage.read(key: 'jwt_token');
      _userId = await _storage.read(key: 'user_id');
      _role = await _storage.read(key: 'user_role');
      _isOnboarded = await _storage.read(key: 'is_onboarded') == 'true';

      _isAuthenticated = true;
      _duressMode = false;
      notifyListeners();
      return BiometricAuthResult.success;
    } else if (result == BiometricAuthResult.duress) {
      // Duress mode - authenticate but mark as duress
      _token = await _storage.read(key: 'jwt_token');
      _userId = await _storage.read(key: 'user_id');
      _role = await _storage.read(key: 'user_role');
      _isOnboarded = await _storage.read(key: 'is_onboarded') == 'true';

      _isAuthenticated = true;
      _duressMode = true;
      await _storage.write(key: 'duress_mode', value: 'true');

      _sendDuressAlert();

      notifyListeners();
      return BiometricAuthResult.duress;
    }

    return result;
  }

  /// Enable biometric authentication
  Future<bool> setupBiometricAuth() async {
    if (kIsWeb || _userId == null) return false;

    final credentialHash = await _storage.read(key: 'credential_hash');
    if (credentialHash == null) return false;

    return await _biometricService.enableBiometricAuth(
        _userId!, credentialHash);
  }

  /// Check if biometric auth is enabled
  Future<bool> isBiometricEnabled() async {
    return await _biometricService.isBiometricEnabled();
  }

  /// Disable biometric authentication
  Future<void> disableBiometricAuth() async {
    if (kIsWeb) return;
    await _biometricService.disableBiometricAuth();
    notifyListeners();
  }

  /// Get description of available biometric types
  Future<String> getBiometricDescription() async {
    return await _biometricService.getBiometricTypeDescription();
  }

  /// Hash credentials for secure storage
  String _hashCredentials(String phoneNumber, String password) {
    final bytes = utf8.encode(phoneNumber + password);
    final digest = sha256.convert(bytes);
    return digest.toString();
  }

  /// Send silent duress alert to backend
  /// Silently tells responders the user is under duress. Deliberately
  /// logs nothing and is not awaited, so the unlock looks normal.
  void _sendDuressAlert() {
    final reporter = duressReporter;
    final token = _token;
    final userId = _userId;
    if (reporter == null || token == null || userId == null) return;
    reporter.report(token: token, userId: userId).catchError((_) => false);
  }

  Future<bool> register({
    required String fullName,
    required String email,
    required String phoneNumber,
    required String password,
    required String role,
    required String nin,
    required String stateId,
    required String lgaId,
    String? agencyId,
    String? rank,
    String? badgeNumber,
    String? monarchGrade,
    String? domainTerritory,
  }) async {
    return await _apiService.requestAccess(
      fullName: fullName,
      email: email,
      phoneNumber: phoneNumber,
      password: password,
      role: role,
      nin: nin,
      stateId: stateId,
      lgaId: lgaId,
      agencyId: agencyId,
      rank: rank,
      badgeNumber: badgeNumber,
      monarchGrade: monarchGrade,
      domainTerritory: domainTerritory,
    );
  }

  Future<bool> performOnboarding() async {
    if (_userId == null || _token == null) return false;

    // Simulate Hardware Identity Generation (PKI)
    final hwid = 'HWID-${Random().nextInt(1000000)}';
    final publicKey = 'PUB-${Random().nextInt(1000000)}';
    final signature = 'SIG-${Random().nextInt(1000000)}';

    final success = await _apiService.onboard(
        _userId!, hwid, publicKey, signature, _token!);
    if (success) {
      await _storage.write(key: 'is_onboarded', value: 'true');
      _isOnboarded = true;
      notifyListeners();
      return true;
    }
    return false;
  }

  Future<bool> verifyNIN(String nin) async {
    if (_token == null) return false;
    final result = await _apiService.verifyNIN(nin, _token!);
    if (result != null && result['success'] == true) {
      _ninVerified = true;
      await _storage.write(key: 'nin_verified', value: 'true');
      notifyListeners();
      return true;
    }
    return false;
  }

  Future<void> logout() async {
    await _biometricService.disableBiometricAuth();
    await _storage.deleteAll();
    _token = null;
    _userId = null;
    _role = null;
    _isAuthenticated = false;
    _isOnboarded = false;
    _duressMode = false;
    _ninVerified = false;
    notifyListeners();
  }
}
