import 'package:community_alert_app/models/alert_model.dart';
import 'package:community_alert_app/services/api_service.dart';
import 'package:community_alert_app/services/auth_service.dart';
import 'package:community_alert_app/services/persistence_service.dart';
import 'package:community_alert_app/services/sync_service.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';

class FakeAuth extends ChangeNotifier implements AuthService {
  @override
  bool get isAuthenticated => true;

  @override
  String? get token => 'session-token';

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class FakePersistence extends Fake implements PersistenceService {
  @override
  Future<List<AlertModel>> getUnsyncedAlerts() async => [];
}

class FakeApi extends Fake implements ApiService {
  bool online = true;
  final heartbeats = <String>[];

  @override
  Future<bool> sendHeartbeat({
    required String token,
    required int queuedAlerts,
    required String platform,
    required String appVersion,
  }) async {
    heartbeats.add(token);
    return online;
  }
}

void main() {
  late FakeApi api;
  late SyncService sync;

  setUp(() {
    api = FakeApi();
    sync = SyncService(FakePersistence(), api, FakeAuth());
  });

  test('checks in on the first sync and not again within the interval',
      () async {
    await sync.syncNow();
    await sync.syncNow();
    await sync.syncNow();

    expect(api.heartbeats, ['session-token']);
  });

  test('retries on the next sync when a check-in did not get through',
      () async {
    api.online = false;
    await sync.syncNow();
    api.online = true;
    await sync.syncNow();
    await sync.syncNow();

    expect(api.heartbeats, hasLength(2));
  });
}
