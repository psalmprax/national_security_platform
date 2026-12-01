import 'dart:async';
import 'dart:convert';

import 'package:community_alert_app/services/live/mqtt_link.dart';
import 'package:community_alert_app/services/live/mqtt_packet.dart';
import 'package:community_alert_app/services/live/transport.dart';
import 'package:flutter_test/flutter_test.dart';

class FakeTransport implements LiveTransport {
  final incoming = StreamController<List<int>>();
  final sent = <List<int>>[];
  bool closed = false;

  @override
  Stream<List<int>> get input => incoming.stream;

  @override
  void add(List<int> bytes) => sent.add(bytes);

  @override
  Future<void> close() async {
    closed = true;
  }

  List<int> get types => sent.map((p) => p[0] >> 4).toList();
}

Future<void> settle() => Future<void>.delayed(Duration.zero);

void main() {
  late FakeTransport t;
  late MqttLink link;

  setUp(() {
    t = FakeTransport();
    link = MqttLink((host, port, tls) async => t);
  });

  tearDown(() => link.dispose());

  Future<void> startLink() => link.start(
        host: 'broker.test',
        port: 8883,
        tls: true,
        username: 'user:u1',
        password: 'session-token',
        topic: 'nsp/v1/ng/users/u1/inbox',
        clientId: 'app1',
      );

  test('signs in, subscribes to the inbox and acknowledges messages',
      () async {
    final received = <MqttMessage>[];
    link.messages.listen(received.add);
    await startLink();
    expect(t.types, [MqttType.connect]);
    expect(utf8.decode(t.sent.first, allowMalformed: true),
        contains('session-token'));

    t.incoming.add([0x20, 2, 0, 0]);
    await settle();
    expect(link.state, LiveState.connected);
    expect(t.types, [MqttType.connect, MqttType.subscribe]);

    final topic = utf8.encode('nsp/v1/ng/users/u1/inbox');
    final payload = utf8.encode('{"id":"m1"}');
    t.incoming.add([
      0x32,
      2 + topic.length + 2 + payload.length,
      0,
      topic.length,
      ...topic,
      0,
      5,
      ...payload,
    ]);
    await settle();
    expect(received.single.topic, 'nsp/v1/ng/users/u1/inbox');
    expect(t.sent.last, [0x40, 2, 0, 5]); // PUBACK for packet 5
  });

  test('a refused login stops instead of retrying', () async {
    await startLink();
    t.incoming.add([0x20, 2, 0, 5]);
    await settle();
    expect(link.state, LiveState.refused);
    expect(link.lastError, 'not authorised');
    expect(t.closed, isTrue);
  });

  test('a dropped connection waits and reconnects', () async {
    await startLink();
    t.incoming.add([0x20, 2, 0, 0]);
    await settle();
    await t.incoming.close();
    await settle();
    expect(link.state, LiveState.waiting);
    await link.stop();
    expect(link.state, LiveState.off);
  });
}
