/**
 * One rendered key chord — `⌘ S`, or `G` `D` with a "depois" between them.
 *
 * Used by the cheat sheet AND by menu hints, so a shortcut is spelled exactly
 * the same wherever the user meets it. Sequence chords get the connective
 * word because `G D` alone reads as "press both".
 */
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { keyLabel, type ShortcutDef } from '../registry';

export function Kbd({ children, className }: { children: string; className?: string }) {
  return (
    <kbd
      className={cn(
        'inline-flex min-w-5 items-center justify-center rounded border border-border bg-secondary px-1.5 py-0.5 font-mono text-[10px] font-medium leading-none text-muted-foreground',
        className,
      )}
    >
      {children}
    </kbd>
  );
}

export function ShortcutKeys({
  shortcut,
  className,
}: {
  shortcut: ShortcutDef;
  className?: string;
}) {
  const { t } = useTranslation('shortcuts');
  const sequence = shortcut.kind === 'sequence' && shortcut.keys.length > 1;

  return (
    <span className={cn('inline-flex items-center gap-1', className)}>
      {shortcut.keys.map((key, index) => (
        <span key={key} className="inline-flex items-center gap-1">
          {index > 0 && sequence && (
            <span className="text-[10px] text-muted-foreground">{t('then')}</span>
          )}
          <Kbd>{keyLabel(key)}</Kbd>
        </span>
      ))}
    </span>
  );
}
