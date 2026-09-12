/**
 * The `?` cheat sheet — the discoverability half of the keyboard layer.
 *
 * A dialog, not a tour: Escape closes it, nothing is blocked behind it, and
 * it renders the SAME registry the dispatcher reads, so a binding can never
 * exist without being documented here.
 *
 * Bindings that depend on the screen (save, publish, create…) are marked
 * "nesta tela" when the current screen has claimed them, so the sheet answers
 * "why did ⌘S do nothing?" instead of leaving the user guessing.
 */
import { useTranslation } from 'react-i18next';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { SHORTCUT_GROUPS, shortcutsInGroup, useShortcutStore, type ShortcutDef } from '../registry';
import { ShortcutKeys } from './Kbd';

function Row({ shortcut }: { shortcut: ShortcutDef }) {
  const { t } = useTranslation('shortcuts');
  const handlers = useShortcutStore((state) => state.handlers);
  const contextual = shortcut.action !== undefined;
  const available = !contextual || handlers[shortcut.action!] !== undefined;

  return (
    <div className="flex items-center gap-3 py-1.5">
      <span className="min-w-0 flex-1 text-sm text-foreground">
        {t(`items.${shortcut.id}`)}
        {contextual && (
          <span className="ml-2 text-[10px] uppercase tracking-wide text-muted-foreground">
            {available ? t('availableHere') : t('contextual')}
          </span>
        )}
      </span>
      <ShortcutKeys shortcut={shortcut} />
    </div>
  );
}

export function ShortcutsSheet({ canEdit = true }: { canEdit?: boolean }) {
  const { t } = useTranslation('shortcuts');
  const open = useShortcutStore((state) => state.cheatSheetOpen);
  const setOpen = useShortcutStore((state) => state.setCheatSheetOpen);

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('title')}</DialogTitle>
          <DialogDescription>{t('subtitle')}</DialogDescription>
        </DialogHeader>

        <div className="grid gap-6 sm:grid-cols-2">
          {SHORTCUT_GROUPS.map((group) => (
            <section key={group}>
              <h3 className="mb-1 text-[11px] font-bold uppercase tracking-wide text-muted-foreground">
                {t(`groups.${group}`)}
              </h3>
              <div className="divide-y divide-border/60">
                {shortcutsInGroup(group)
                  .filter((shortcut) => canEdit || !shortcut.requiresEditor)
                  .map((shortcut) => (
                    <Row key={shortcut.id} shortcut={shortcut} />
                  ))}
              </div>
            </section>
          ))}
        </div>

        <p className="text-xs text-muted-foreground">{t('footnote')}</p>
      </DialogContent>
    </Dialog>
  );
}
