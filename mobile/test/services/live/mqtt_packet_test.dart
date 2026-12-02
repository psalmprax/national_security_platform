import 'dart:convert';
import 'dart:typed_data';

import 'package:community_alert_app/services/live/mqtt_packet.dart';
import 'package:flutter_test/flutter_test.dart';

List<int> publishFrame(String topic, List<int> payload, {int? packetId}) {
  final t = utf8.encode(topic);
  final body = <int>[
    t.length >> 8,
    t.length & 0xff,
    ...t,
    if (packetId != null) ...[packetId >> 8, packetId & 0xff],
    ...payload,
  ];
  final header = packetId != null ? 0x32 : 0x30;
  final len = <int>[];
  var n = body.length;
  do {
    var d = n % 128;
    n ~/= 128;
    if (n > 0) d |= 0x80;
    len.add(d);
  } while (n > 0);
  return [header, ...len, ...body];
}

void main() {
  test('CONNECT carries protocol 3.1.1, the login and keep-alive', () {
    final p = encodeConnect(
        clientId: 'c', username: 'u', password: 'p', keepAliveSeconds: 30);
    expect(p, [
      0x10, 19, // CONNECT, remaining length
      0, 4, 0x4d, 0x51, 0x54, 0x54, // "MQTT"
      4, // level
      0xc2, // user name, password, clean session
      0, 30, // keep-alive
      0, 1, 0x63, // client ID
      0, 1, 0x75, // user name
      0, 1, 0x70, // password
    ]);
  });

  test('SUBSCRIBE asks for QoS 1 on one topic', () {
    expect(
        encodeSubscribe(7, 'a/b'), [0x82, 8, 0, 7, 0, 3, 0x61, 0x2f, 0x62, 1]);
    expect(encodeSubscribeMany(7, ['a', 'bc']),
        [0x82, 11, 0, 7, 0, 1, 0x61, 1, 0, 2, 0x62, 0x63, 1]);
  });

  test('long passwords use a multi-byte remaining length', () {
    final p = encodeConnect(clientId: 'c', username: 'u', password: 'x' * 300);
    // 19 bytes of header fields + 299 extra password bytes = 318
    expect(p.sublist(0, 3), [0x10, 318 % 128 | 0x80, 318 ~/ 128]);
    expect(p.length, 3 + 318);
  });

  test('the decoder reassembles packets split across reads', () {
    final d = MqttFrameDecoder();
    final bytes = [
      0x20, 2, 0, 0, // CONNACK accepted
      ...publishFrame('nsp/v1/ng/users/u1/inbox', utf8.encode('{"id":"m1"}'),
          packetId: 9),
    ];
    final frames = <MqttFrame>[];
    for (var i = 0; i < bytes.length; i += 3) {
      frames.addAll(
          d.add(bytes.sublist(i, i + 3 > bytes.length ? bytes.length : i + 3)));
    }
    expect(frames.map((f) => f.type), [MqttType.connack, MqttType.publish]);
    final m = parsePublish(frames[1])!;
    expect(m.topic, 'nsp/v1/ng/users/u1/inbox');
    expect(m.qos, 1);
    expect(m.packetId, 9);
    expect(utf8.decode(m.payload), '{"id":"m1"}');
  });

  test('QoS 0 messages have no packet ID', () {
    final f = MqttFrameDecoder().add(publishFrame('t', [1, 2, 3])).single;
    final m = parsePublish(f)!;
    expect(m.qos, 0);
    expect(m.packetId, isNull);
    expect(m.payload, Uint8List.fromList([1, 2, 3]));
  });

  test('a malformed length is refused', () {
    expect(() => MqttFrameDecoder().add([0x30, 0xff, 0xff, 0xff, 0xff, 1]),
        throwsFormatException);
  });
}
