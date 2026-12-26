import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { diffLines } from '../../lib/line-diff';

const SIGN = { same: ' ', added: '+', removed: '-' } as const;

/** What changes in the SQL, line by line, before anybody takes it. */
export function SqlDiff({ before, after }: { before: string; after: string }) {
  const { t } = useTranslation('sql');
  const lines = useMemo(() => diffLines(before, after), [before, after]);
  return (
    <div
      role="region"
      aria-label={t('assistant.changes')}
      tabIndex={0}
      className="max-h-80 overflow-auto rounded-md border border-border font-mono text-xs"
    >
      <ul className="w-max min-w-full py-1">
        {lines.map(({ kind, text }, at) => (
          <li
            key={at}
            className={cn(
              'whitespace-pre px-2',
              kind === 'added' && 'bg-emerald-500/15',
              kind === 'removed' && 'bg-destructive/15 text-muted-foreground',
            )}
          >
            {kind !== 'same' && <span className="sr-only">{t(`assistant.${kind}`)}: </span>}
            <span aria-hidden className="mr-2 select-none text-muted-foreground">
              {SIGN[kind]}
            </span>
            {text}
          </li>
        ))}
      </ul>
    </div>
  );
}
