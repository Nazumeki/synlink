import 'package:cupertino_ui/cupertino_ui.dart';
import 'package:intl/intl.dart';

import 'design.dart';
import 'sign_in_store.dart';

class SavedSignInsPanel extends StatefulWidget {
  const SavedSignInsPanel({super.key, required this.store});
  final SignInStore store;

  @override
  State<SavedSignInsPanel> createState() => _SavedSignInsPanelState();
}

class _SavedSignInsPanelState extends State<SavedSignInsPanel> {
  late Future<List<SignInInfo>> entries = widget.store.list();
  bool removing = false;
  bool failed = false;

  Future<void> forget([SignInScope? scope, String? details]) async {
    final strings = context.strings;
    final confirmed = await showCupertinoDialog<bool>(
      context: context,
      builder: (context) => CupertinoAlertDialog(
        title: Text(scope == null ? strings.forgetAll : strings.forgetFor(scope.server)),
        content: Text(
          scope == null ? strings.forgetAllDetail : '$details\n\n${strings.forgetDetail}',
        ),
        actions: [
          CupertinoDialogAction(
            isDefaultAction: true,
            onPressed: () => Navigator.pop(context, false),
            child: Text(strings.cancel),
          ),
          CupertinoDialogAction(
            isDestructiveAction: true,
            onPressed: () => Navigator.pop(context, true),
            child: Text(strings.forget),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    setState(() {
      removing = true;
      failed = false;
    });
    try {
      if (scope == null) {
        await widget.store.forgetAll();
      } else {
        await widget.store.forget(scope);
      }
    } catch (_) {
      failed = true;
    }
    if (mounted) {
      setState(() {
        removing = false;
        entries = widget.store.list();
      });
    }
  }

  Widget entry(SignInInfo item) {
    final scope = item.scope;
    final kind = switch (scope.type) {
      'auth/cas' => 'aTrust · CAS',
      'auth/httpsOauth2' => 'aTrust · OAuth 2',
      'auth/psw' => 'aTrust · ${context.strings.password}',
      _ => 'EasyConnect',
    };
    final expires = item.expires;
    final details = [kind, if (scope.domain.isNotEmpty) scope.domain, ?item.account].join(' · ');
    return Column(
      children: [
        Container(height: 1, color: context.divider),
        Padding(
          padding: const EdgeInsets.symmetric(vertical: 13),
          child: Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(scope.server, style: subheading),
                    const SizedBox(height: 4),
                    Message(details, error: false),
                    if (scope.browser)
                      Message(
                        expires == null
                            ? context.strings.savedProvider
                            : context.strings.sessionExpires(
                                DateFormat.MMMd(Localizations.localeOf(context).languageCode)
                                    .add_Hm()
                                    .format(expires),
                              ),
                        error: false,
                      ),
                  ],
                ),
              ),
              ActionButton(
                label: '${context.strings.forgetFor(scope.server)}, $details',
                onPressed: removing ? null : () => forget(scope, details),
                child: Icon(CupertinoIcons.trash, color: context.danger, size: 21),
              ),
            ],
          ),
        ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) => PanelBody(
    children: [
      PanelTitle(context.strings.savedSignIns),
      const SizedBox(height: 16),
      if (failed) Message(context.strings.forgetFailed),
      FutureBuilder<List<SignInInfo>>(
        future: entries,
        builder: (context, snapshot) {
          if (snapshot.connectionState != ConnectionState.done) {
            return const CupertinoActivityIndicator();
          }
          final items = snapshot.data;
          if (items != null && items.isEmpty) {
            return Message(context.strings.noSavedSignIns, error: false);
          }
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (items == null) ...[
                Message(context.strings.storageError),
                ActionButton(
                  onPressed: () => setState(() => entries = widget.store.list()),
                  child: Text(context.strings.retry, style: subheading),
                ),
              ] else ...[
                for (final item in items) entry(item),
                if (items.any((item) => item.scope.browser))
                  Message(context.strings.sessionHelp, error: false),
              ],
              if (items == null || items.length > 1) ...[
                const SizedBox(height: 12),
                ActionButton(
                  onPressed: removing ? null : forget,
                  child: Text(
                    context.strings.forgetAll,
                    style: subheading.copyWith(color: context.danger),
                  ),
                ),
              ],
            ],
          );
        },
      ),
    ],
  );
}
