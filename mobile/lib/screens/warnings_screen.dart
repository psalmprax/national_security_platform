import 'package:material_ui/material_ui.dart';
import 'package:provider/provider.dart';

import '../services/warnings_service.dart';

/// Public warnings in force: for where the phone is first, then elsewhere
/// in the country.
class WarningsScreen extends StatelessWidget {
  const WarningsScreen({super.key});

  static Color severityColor(String s) => switch (s) {
        'Extreme' => const Color(0xFFFF003C),
        'Severe' => const Color(0xFFFF8A00),
        'Moderate' => const Color(0xFFFFC400),
        _ => const Color(0xFF00A3FF),
      };

  @override
  Widget build(BuildContext context) {
    final svc = context.watch<WarningsService>();
    final list = svc.active;
    return Scaffold(
      backgroundColor: const Color(0xFF0A0E14),
      appBar: AppBar(
        backgroundColor: Colors.transparent,
        title: const Text('Public warnings'),
      ),
      body: RefreshIndicator(
        onRefresh: svc.load,
        child: list.isEmpty
            ? ListView(children: const [
                Padding(
                  padding: EdgeInsets.all(32),
                  child: Text('No warnings in force.',
                      textAlign: TextAlign.center,
                      style: TextStyle(color: Colors.white54)),
                ),
              ])
            : ListView.separated(
                padding: const EdgeInsets.all(16),
                itemCount: list.length,
                separatorBuilder: (_, __) => const SizedBox(height: 12),
                itemBuilder: (context, i) => _WarningCard(list[i]),
              ),
      ),
    );
  }
}

class _WarningCard extends StatelessWidget {
  final PublicWarning w;
  const _WarningCard(this.w);

  @override
  Widget build(BuildContext context) {
    final color = WarningsScreen.severityColor(w.severity);
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.08),
        border: Border.all(color: color.withValues(alpha: 0.5)),
        borderRadius: BorderRadius.circular(10),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(children: [
            Text(w.severity.toUpperCase(),
                style: TextStyle(
                    color: color, fontWeight: FontWeight.bold, fontSize: 12)),
            const SizedBox(width: 8),
            if (w.here == true)
              const Text('WHERE YOU ARE',
                  style: TextStyle(
                      color: Colors.white,
                      fontWeight: FontWeight.bold,
                      fontSize: 12)),
          ]),
          const SizedBox(height: 6),
          Text(w.headline,
              style: const TextStyle(
                  color: Colors.white,
                  fontSize: 16,
                  fontWeight: FontWeight.w600)),
          if (w.instruction.isNotEmpty) ...[
            const SizedBox(height: 6),
            Text(w.instruction,
                style: const TextStyle(color: Colors.white, fontSize: 14)),
          ],
          if (w.description.isNotEmpty) ...[
            const SizedBox(height: 6),
            Text(w.description,
                style: const TextStyle(color: Colors.white70, fontSize: 13)),
          ],
          const SizedBox(height: 8),
          Text(
              '${w.areaDesc} · until ${TimeOfDay.fromDateTime(w.expires.toLocal()).format(context)}'
              '${w.senderName.isNotEmpty ? ' · ${w.senderName}' : ''}',
              style: const TextStyle(color: Colors.white54, fontSize: 12)),
        ],
      ),
    );
  }
}

/// Warnings button for app bars, marked when a warning covers where the
/// phone is.
class WarningsButton extends StatelessWidget {
  const WarningsButton({super.key});

  @override
  Widget build(BuildContext context) {
    final svc = context.watch<WarningsService>();
    final here = svc.hereCount;
    final total = svc.active.length;
    return IconButton(
      tooltip: total == 0 ? 'Public warnings' : 'Public warnings ($total)',
      onPressed: () => Navigator.push(
        context,
        MaterialPageRoute(builder: (context) => const WarningsScreen()),
      ),
      icon: Badge(
        isLabelVisible: total > 0,
        backgroundColor: here > 0 ? const Color(0xFFFF003C) : Colors.grey,
        label: Text('$total'),
        child: const Icon(Icons.campaign_outlined,
            color: Colors.white70, size: 22),
      ),
    );
  }
}
