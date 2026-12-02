import 'package:material_ui/material_ui.dart';
import 'package:provider/provider.dart';

import '../services/inbox_service.dart';
import '../services/live/mqtt_link.dart';

/// Messages for the signed-in user: new assignments for their agency and
/// what is happening with the reports they sent.
class InboxScreen extends StatelessWidget {
  const InboxScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final inbox = context.watch<InboxService>();
    final messages = inbox.messages;
    return Scaffold(
      appBar: AppBar(
        title: const Text('Messages'),
        actions: [
          Padding(
            padding: const EdgeInsets.only(right: 16),
            child: Center(child: _LiveIndicator(state: inbox.live)),
          ),
        ],
      ),
      body: RefreshIndicator(
        onRefresh: inbox.refresh,
        child: messages.isEmpty
            ? ListView(
                children: const [
                  SizedBox(height: 120),
                  Center(
                    child: Text(
                      'No messages yet.\nUpdates on your reports and new '
                      'assignments appear here.',
                      textAlign: TextAlign.center,
                      style: TextStyle(color: Colors.white70, fontSize: 16),
                    ),
                  ),
                ],
              )
            : ListView.separated(
                itemCount: messages.length,
                separatorBuilder: (context, index) =>
                    const Divider(height: 1, color: Colors.white12),
                itemBuilder: (context, i) {
                  final m = messages[i];
                  return ListTile(
                    leading: Icon(
                      m.kind == 'report_status'
                          ? Icons.fact_check_outlined
                          : Icons.assignment_outlined,
                      color: m.read ? Colors.white54 : const Color(0xFF00FF95),
                    ),
                    title: Text(
                      m.title,
                      style: TextStyle(
                        fontSize: 16,
                        fontWeight: m.read ? FontWeight.w400 : FontWeight.w700,
                      ),
                    ),
                    subtitle: Text(
                      '${m.body}\n${_when(m.createdAt)}',
                      style:
                          const TextStyle(fontSize: 14, color: Colors.white70),
                    ),
                    isThreeLine: true,
                    onTap: () => inbox.markRead(m),
                  );
                },
              ),
      ),
    );
  }

  static String _when(DateTime t) {
    final d = DateTime.now().difference(t.toLocal());
    if (d.inMinutes < 1) return 'just now';
    if (d.inMinutes < 60) return '${d.inMinutes} min ago';
    if (d.inHours < 24) return '${d.inHours} h ago';
    return '${d.inDays} d ago';
  }
}

class _LiveIndicator extends StatelessWidget {
  final LiveState state;

  const _LiveIndicator({required this.state});

  @override
  Widget build(BuildContext context) {
    final (label, color) = switch (state) {
      LiveState.connected => ('Live', const Color(0xFF00FF95)),
      LiveState.connecting => ('Connecting', Colors.amber),
      LiveState.waiting => ('Reconnecting', Colors.amber),
      LiveState.refused => ('Sign in again', Colors.redAccent),
      LiveState.off => ('Updates every minute', Colors.white54),
    };
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(Icons.circle, size: 10, color: color),
        const SizedBox(width: 6),
        Text(label, style: TextStyle(fontSize: 13, color: color)),
      ],
    );
  }
}

/// Inbox button with a count of unread messages, for app bars.
class InboxButton extends StatelessWidget {
  const InboxButton({super.key});

  @override
  Widget build(BuildContext context) {
    final unread = context.watch<InboxService>().unread;
    return IconButton(
      tooltip: unread == 0 ? 'Messages' : 'Messages ($unread unread)',
      onPressed: () => Navigator.push(
        context,
        MaterialPageRoute(builder: (context) => const InboxScreen()),
      ),
      icon: Badge(
        isLabelVisible: unread > 0,
        label: Text('$unread'),
        child: const Icon(Icons.mail_outline, color: Colors.white70, size: 22),
      ),
    );
  }
}
