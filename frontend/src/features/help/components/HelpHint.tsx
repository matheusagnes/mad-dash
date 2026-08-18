/**
 * A "?" next to a genuinely non-obvious concept.
 *
 * Popover, not modal and not a tour: it opens where you clicked, Escape and a
 * click outside close it, and nothing on the page is blocked while it is up.
 * No tour library, no step counter, no "next" that hijacks the session.
 *
 * The trigger is a real button with an accessible name, so the concept is
 * reachable by keyboard and announced by a screen reader as "o que é isso?".
 */
import { HelpCircle } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { docHref, docPath, type HelpConceptId } from '../concepts';

export function HelpHint({
  concept,
  className,
  side = 'bottom',
}: {
  concept: HelpConceptId;
  className?: string;
  side?: 'top' | 'right' | 'bottom' | 'left';
}) {
  const { t } = useTranslation('help');
  const href = docHref(concept);

  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={t('trigger', { concept: t(`concepts.${concept}.title`) })}
          className={cn(
            'inline-grid h-5 w-5 shrink-0 place-items-center rounded-full text-muted-foreground transition-colors hover:bg-secondary hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
            className,
          )}
        >
          <HelpCircle aria-hidden className="h-3.5 w-3.5" />
        </button>
      </PopoverTrigger>
      <PopoverContent side={side} className="w-80">
        <p className="text-sm font-semibold text-foreground">{t(`concepts.${concept}.title`)}</p>
        <p className="mt-1.5 whitespace-pre-line text-sm text-muted-foreground">
          {t(`concepts.${concept}.body`)}
        </p>
        {href === null ? (
          <p className="mt-3 text-xs text-muted-foreground">
            {t('docPath')} <code className="font-mono">{docPath(concept)}</code>
          </p>
        ) : (
          <a
            href={href}
            target="_blank"
            rel="noreferrer"
            className="mt-3 inline-block text-xs font-medium text-primary hover:underline"
          >
            {t('learnMore')}
          </a>
        )}
      </PopoverContent>
    </Popover>
  );
}
