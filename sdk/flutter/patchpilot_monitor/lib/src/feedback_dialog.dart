import 'package:flutter/material.dart';

import '../patchpilot_monitor.dart';

/// Shows a dialog that asks the user what happened and sends it as feedback.
///
/// The message is required; the name and email are optional and only what
/// the user types. With [aboutLastError] the feedback names the last error,
/// as a crash dialog at the next start would. Returns whether it was sent.
Future<bool> showMonitorFeedback(
  BuildContext context, {
  bool aboutLastError = false,
  String title = 'Tell us what happened',
}) async {
  final sent = await showDialog<bool>(
    context: context,
    builder: (_) =>
        _FeedbackDialog(aboutLastError: aboutLastError, title: title),
  );
  return sent ?? false;
}

class _FeedbackDialog extends StatefulWidget {
  const _FeedbackDialog({required this.aboutLastError, required this.title});

  final bool aboutLastError;
  final String title;

  @override
  State<_FeedbackDialog> createState() => _FeedbackDialogState();
}

class _FeedbackDialogState extends State<_FeedbackDialog> {
  final _message = TextEditingController();
  final _name = TextEditingController();
  final _email = TextEditingController();
  bool _sending = false;

  @override
  void dispose() {
    _message.dispose();
    _name.dispose();
    _email.dispose();
    super.dispose();
  }

  Future<void> _send() async {
    setState(() => _sending = true);
    final errorId = widget.aboutLastError ? await Monitor.lastErrorId() : null;
    await Monitor.captureFeedback(
      _message.text,
      name: _name.text.trim().isEmpty ? null : _name.text.trim(),
      email: _email.text.trim().isEmpty ? null : _email.text.trim(),
      errorId: errorId,
    );
    if (mounted) Navigator.of(context).pop(true);
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text(widget.title),
      content: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            TextField(
              controller: _message,
              autofocus: true,
              minLines: 3,
              maxLines: 6,
              maxLength: 4000,
              onChanged: (_) => setState(() {}),
              decoration: const InputDecoration(
                labelText: 'What were you doing?',
              ),
            ),
            TextField(
              controller: _name,
              textCapitalization: TextCapitalization.words,
              decoration: const InputDecoration(labelText: 'Name (optional)'),
            ),
            TextField(
              controller: _email,
              keyboardType: TextInputType.emailAddress,
              decoration: const InputDecoration(labelText: 'Email (optional)'),
            ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: _sending ? null : () => Navigator.of(context).pop(false),
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: _sending || _message.text.trim().isEmpty ? null : _send,
          child: const Text('Send'),
        ),
      ],
    );
  }
}
