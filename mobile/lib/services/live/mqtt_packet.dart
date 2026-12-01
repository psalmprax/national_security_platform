// MQTT 3.1.1 packets: just what the app's live link needs (connect,
// subscribe, receive, keep alive). Kept free of I/O so it can be tested.
import 'dart:convert';
import 'dart:typed_data';

/// Packet types (high nibble of the first byte).
class MqttType {
  static const connect = 1;
  static const connack = 2;
  static const publish = 3;
  static const puback = 4;
  static const subscribe = 8;
  static const suback = 9;
  static const pingreq = 12;
  static const pingresp = 13;
  static const disconnect = 14;
}

/// CONNACK return codes, as the broker explains a refusal.
const connackReasons = <int, String>{
  1: 'unsupported protocol version',
  2: 'client ID rejected',
  3: 'server unavailable',
  4: 'bad user name or password',
  5: 'not authorised',
};

Uint8List _string(String s) {
  final bytes = utf8.encode(s);
  return Uint8List.fromList([bytes.length >> 8, bytes.length & 0xff, ...bytes]);
}

Uint8List _remainingLength(int n) {
  final out = <int>[];
  do {
    var digit = n % 128;
    n ~/= 128;
    if (n > 0) digit |= 0x80;
    out.add(digit);
  } while (n > 0);
  return Uint8List.fromList(out);
}

Uint8List _packet(int header, List<int> body) {
  return Uint8List.fromList(
      [header, ..._remainingLength(body.length), ...body]);
}

/// CONNECT with user name and password.
Uint8List encodeConnect({
  required String clientId,
  required String username,
  required String password,
  int keepAliveSeconds = 30,
  bool cleanSession = true,
}) {
  final flags = 0x80 | 0x40 | (cleanSession ? 0x02 : 0);
  return _packet(MqttType.connect << 4, [
    ..._string('MQTT'),
    4, // protocol level 3.1.1
    flags,
    keepAliveSeconds >> 8,
    keepAliveSeconds & 0xff,
    ..._string(clientId),
    ..._string(username),
    ..._string(password),
  ]);
}

/// SUBSCRIBE to one topic at QoS 1.
Uint8List encodeSubscribe(int packetId, String topic) =>
    encodeSubscribeMany(packetId, [topic]);

/// SUBSCRIBE to several topics at QoS 1 in one packet; the broker answers
/// with one return code per topic, in order.
Uint8List encodeSubscribeMany(int packetId, List<String> topics) {
  return _packet((MqttType.subscribe << 4) | 0x02, [
    packetId >> 8,
    packetId & 0xff,
    for (final t in topics) ...[..._string(t), 1],
  ]);
}

Uint8List encodePuback(int packetId) =>
    _packet(MqttType.puback << 4, [packetId >> 8, packetId & 0xff]);

Uint8List encodePingreq() => _packet(MqttType.pingreq << 4, const []);

Uint8List encodeDisconnect() => _packet(MqttType.disconnect << 4, const []);

/// One packet as read from the wire.
class MqttFrame {
  final int header;
  final Uint8List body;

  MqttFrame(this.header, this.body);

  int get type => header >> 4;
}

/// A message delivered to the app.
class MqttMessage {
  final String topic;
  final Uint8List payload;
  final int qos;
  final int? packetId;

  MqttMessage(this.topic, this.payload, this.qos, this.packetId);
}

/// Reads PUBLISH. Returns null if the frame is malformed.
MqttMessage? parsePublish(MqttFrame f) {
  if (f.type != MqttType.publish || f.body.length < 2) return null;
  final qos = (f.header >> 1) & 0x03;
  final topicLength = (f.body[0] << 8) | f.body[1];
  var offset = 2 + topicLength;
  if (offset > f.body.length) return null;
  final topic = utf8.decode(f.body.sublist(2, offset), allowMalformed: true);
  int? packetId;
  if (qos > 0) {
    if (offset + 2 > f.body.length) return null;
    packetId = (f.body[offset] << 8) | f.body[offset + 1];
    offset += 2;
  }
  return MqttMessage(topic, f.body.sublist(offset), qos, packetId);
}

/// Splits a byte stream into packets, however the bytes arrive.
class MqttFrameDecoder {
  /// Packets larger than this end the connection (the inbox sends small ones).
  static const maxPacketBytes = 256 * 1024;

  final List<int> _buffer = [];

  /// Adds received bytes and returns every complete packet.
  List<MqttFrame> add(List<int> bytes) {
    _buffer.addAll(bytes);
    final frames = <MqttFrame>[];
    while (true) {
      if (_buffer.length < 2) break;
      var length = 0;
      var multiplier = 1;
      var i = 1;
      var complete = false;
      while (i < _buffer.length && i <= 4) {
        final digit = _buffer[i];
        length += (digit & 0x7f) * multiplier;
        multiplier *= 128;
        i++;
        if (digit & 0x80 == 0) {
          complete = true;
          break;
        }
      }
      if (!complete) {
        if (i > 4) throw const FormatException('bad remaining length');
        break;
      }
      if (length > maxPacketBytes) {
        throw const FormatException('packet too large');
      }
      if (_buffer.length < i + length) break;
      frames.add(MqttFrame(
          _buffer[0], Uint8List.fromList(_buffer.sublist(i, i + length))));
      _buffer.removeRange(0, i + length);
    }
    return frames;
  }
}
