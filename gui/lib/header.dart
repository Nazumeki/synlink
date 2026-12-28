import 'package:cupertino_ui/cupertino_ui.dart';

import 'design.dart';

final appLanguages = {const Locale('en', 'US'): 'English', const Locale('zh', 'CH'): '简体中文'};

class AppHeader extends StatelessWidget {
  const AppHeader({
    super.key,
    required this.profiles,
    required this.onLanguageChanged,
    required this.settings,
  });

  final VoidCallback profiles, settings;
  final ValueChanged<Locale> onLanguageChanged;

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, box) {
      final strings = context.strings;
      final scale = MediaQuery.textScalerOf(context).scale(16).clamp(16, double.infinity) / 16;
      final showProfiles = box.maxWidth >= 280 * scale;
      final showLanguage = box.maxWidth >= 350 * scale;
      final separator = Container(width: 1, height: 20, color: context.divider);
      return Align(
        alignment: AlignmentDirectional.centerEnd,
        child: Glass(
          radius: 30,
          child: Padding(
            padding: const EdgeInsets.all(3),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                ActionButton(
                  label: showProfiles ? null : strings.profiles,
                  onPressed: profiles,
                  padding: EdgeInsets.symmetric(horizontal: showProfiles ? 15 : 0),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      const Icon(CupertinoIcons.folder, size: 21),
                      if (showProfiles) ...[
                        const SizedBox(width: 8),
                        Text(strings.profiles, style: subheading),
                      ],
                    ],
                  ),
                ),
                separator,
                _LanguageMenu(showLabel: showLanguage, onChanged: onLanguageChanged),
                separator,
                ActionButton(
                  label: strings.settings,
                  onPressed: settings,
                  child: const Icon(CupertinoIcons.gear_alt, size: 23),
                ),
              ],
            ),
          ),
        ),
      );
    },
  );
}

class _LanguageMenu extends StatefulWidget {
  const _LanguageMenu({required this.showLabel, required this.onChanged});

  final bool showLabel;
  final ValueChanged<Locale> onChanged;

  @override
  State<_LanguageMenu> createState() => _LanguageMenuState();
}

class _LanguageMenuState extends State<_LanguageMenu> {
  final focus = FocusNode();
  final menu = MenuController();
  LocalHistoryEntry? history;

  @override
  void dispose() {
    history?.remove();
    focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final current = Localizations.localeOf(context);
    return CupertinoMenuAnchor(
      controller: menu,
      childFocusNode: focus,
      consumeOutsideTaps: true,
      constrainCrossAxis: true,
      onOpen: () {
        history = LocalHistoryEntry(onRemove: menu.close);
        ModalRoute.of(context)!.addLocalHistoryEntry(history!);
      },
      onClose: () => history?.remove(),
      menuChildren: [
        for (final entry in appLanguages.entries)
          CupertinoMenuItem(
            onPressed: () => widget.onChanged(entry.key),
            subtitle: Text(entry.key.toLanguageTag()),
            leading: entry.key == current
                ? Icon(CupertinoIcons.check_mark, color: context.accent)
                : null,
            child: Semantics(selected: entry.key == current, child: Text(entry.value)),
          ),
      ],
      builder: (context, controller, _) => Semantics(
        value: appLanguages[current],
        expanded: controller.isOpen,
        child: ActionButton(
          label: context.strings.language,
          focusNode: focus,
          onPressed: () => controller.isOpen ? controller.close() : controller.open(),
          padding: EdgeInsets.symmetric(horizontal: widget.showLabel ? 14 : 0),
          child: ExcludeSemantics(
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Icon(CupertinoIcons.globe, size: 21),
                if (widget.showLabel) ...[
                  const SizedBox(width: 7),
                  Text(current.languageCode == 'zh' ? '中文' : 'EN', style: subheading),
                  const SizedBox(width: 6),
                  const Icon(CupertinoIcons.chevron_down, size: 13),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}
