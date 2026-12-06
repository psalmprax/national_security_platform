import 'dart:convert';

import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api_service.dart';

/// The country this deployment serves, as the server describes it
/// (GET /api/v1/deployment): its name, dialling code, what its areas are
/// called, its data-protection law, whether it has a national ID check and
/// whether traditional rulers are used.
class DeploymentInfo {
  final String iso2;
  final String name;
  final int? callingCode;
  final String level1;
  final String level2;
  final String? privacyLaw;
  final String? privacyAuthority;
  final String? privacyContact;

  /// The national ID check offered, e.g. NIN; null when there is none.
  final String? idCode;
  final String? idLabel;
  final int idLength;

  /// What a number looks like (e.g. "GHA-123456789-1"), whether it is
  /// digits only, and the regular expression it matches once normalised.
  final String? idExample;
  final bool idNumeric;
  final String? idPattern;
  final bool traditionalRulers;

  const DeploymentInfo({
    required this.iso2,
    required this.name,
    this.callingCode,
    this.level1 = 'Region',
    this.level2 = 'District',
    this.privacyLaw,
    this.privacyAuthority,
    this.privacyContact,
    this.idCode,
    this.idLabel,
    this.idLength = 0,
    this.idExample,
    this.idNumeric = true,
    this.idPattern,
    this.traditionalRulers = false,
  });

  static DeploymentInfo? fromJson(Map<String, dynamic>? d) {
    final country = d?['country'];
    if (d == null || country is! Map || country['name'] is! String) {
      return null;
    }
    String? text(Object? v) => v is String && v.trim().isNotEmpty ? v : null;
    final labels = d['labels'] is Map ? d['labels'] as Map : const {};
    final privacy = d['privacy'] is Map ? d['privacy'] as Map : const {};
    final id = d['identity'] is Map ? d['identity'] as Map : null;
    final code = d['calling_code'];
    return DeploymentInfo(
      iso2: country['iso2'] as String? ?? '',
      name: country['name'] as String,
      callingCode: code is int && code > 0 ? code : null,
      level1: text(labels['level1']) ?? 'Region',
      level2: text(labels['level2']) ?? 'District',
      privacyLaw: text(privacy['law']),
      privacyAuthority: text(privacy['authority']),
      privacyContact: text(privacy['contact']),
      idCode: text(id?['code']),
      idLabel: text(id?['label']),
      idLength: id?['length'] is int ? id!['length'] as int : 0,
      idExample: text(id?['example']),
      idNumeric: id?['numeric'] is bool ? id!['numeric'] as bool : true,
      idPattern: text(id?['pattern']),
      traditionalRulers: d['traditional_rulers'] == true,
    );
  }

  bool get hasIdCheck => idCode != null;

  /// The hint under the ID field.
  String get idHint =>
      idExample ?? (idLength > 0 ? '$idLength digits' : 'as on your card');

  /// e.g. "+233 …" for a phone field.
  String get phoneHint => callingCode != null ? '+$callingCode …' : '+…';
}

/// One administrative area offered at registration.
class AreaOption {
  final String id;
  final String name;
  final String? parentId;

  const AreaOption(this.id, this.name, [this.parentId]);

  static AreaOption? fromJson(Object? v) {
    if (v is! Map || v['id'] is! String || v['name'] is! String) return null;
    final p = v['parent_id'];
    return AreaOption(
        v['id'] as String, v['name'] as String, p is String ? p : null);
  }
}

/// Loads the deployment description once and keeps the last copy, so the
/// app knows its country even when it starts offline.
class DeploymentService extends ChangeNotifier {
  static const _cacheKey = 'deployment_json';
  final ApiService _api;
  DeploymentInfo? _info;

  DeploymentService(this._api);

  DeploymentInfo? get info => _info;

  Future<void> load() async {
    SharedPreferences? prefs;
    try {
      prefs = await SharedPreferences.getInstance();
      final cached = prefs.getString(_cacheKey);
      if (cached != null) {
        _info =
            DeploymentInfo.fromJson(jsonDecode(cached) as Map<String, dynamic>);
        notifyListeners();
      }
    } catch (_) {}
    final fresh = await _api.fetchDeployment();
    final info = DeploymentInfo.fromJson(fresh);
    if (info == null) return;
    _info = info;
    notifyListeners();
    try {
      await prefs?.setString(_cacheKey, jsonEncode(fresh));
    } catch (_) {}
  }

  /// The country's areas of one level (1 = states/regions, 2 = LGAs/districts).
  Future<List<AreaOption>> areas(int level) async {
    final list = await _api.fetchDeploymentAreas(level);
    return [
      for (final v in list ?? const [])
        if (AreaOption.fromJson(v) case final a?) a,
    ];
  }
}
