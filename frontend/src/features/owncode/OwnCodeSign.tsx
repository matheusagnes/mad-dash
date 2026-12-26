import { Code2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { useOwnCode } from './api';

/** Tells who edits whose code a card runs, or that nobody let it run yet. */
export function OwnCodeSign({ code, className }: { code?: string; className?: string }) {
  const { t, i18n } = useTranslation('owncode');
  const { data } = useOwnCode(code);
  if (!data) return null;
  const text = !data.enabled
    ? t('sign.off')
    : data.allowed && data.at
      ? t('sign.by', {
          name: data.by,
          date: new Date(data.at).toLocaleDateString(i18n.language),
        })
      : t('sign.waiting');
  return (
    <p className={cn('flex items-center gap-1.5 text-xs text-muted-foreground', className)}>
      <Code2 className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
      <span className="min-w-0 truncate" title={text}>
        {text}
      </span>
    </p>
  );
}
