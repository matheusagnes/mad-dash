/**
 * VizTypeSwitcher — every supported block type, ALWAYS visible as an icon
 * toggle. Incompatible types render at 35% opacity with a tooltip explaining
 * why (accepts() reason). While typeLocked=false the suggested type carries a
 * ✦ marker; picking any type manually locks it against suggestions.
 */
import { useMemo } from 'react';
import { Sparkles } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/shared/ui/tooltip';
import { useBuilderStore } from '../builder-store';
import { modelCompatMapping } from '../lib/model-fields';
import { suggestViz } from '../lib/suggest-viz';
import type { ResultColumn } from '../types';
import { VIZ_REGISTRY } from '../viz-registry';

export function VizTypeSwitcher({ columns }: { columns: ResultColumn[] }) {
  const { t } = useTranslation('builder');
  const kind = useBuilderStore((s) => s.kind);
  const sqlMapping = useBuilderStore((s) => s.draft.mapping);
  const model = useBuilderStore((s) => s.draft.model);
  const current = useBuilderStore((s) => s.draft.display.type);
  const typeLocked = useBuilderStore((s) => s.draft.typeLocked);
  const setDisplayType = useBuilderStore((s) => s.setDisplayType);

  const mapping = useMemo(
    () => (kind === 'model' ? modelCompatMapping(model) : sqlMapping),
    [kind, model, sqlMapping],
  );

  const suggested = typeLocked ? null : suggestViz(mapping, columns);

  return (
    <TooltipProvider delayDuration={100}>
      <div role="radiogroup" aria-label={t('vizType')} className="flex flex-wrap items-center gap-1">
        {VIZ_REGISTRY.map((viz) => {
          const accept = viz.accepts(mapping, columns);
          const reason = accept.ok ? null : accept.reasonKey;
          const selected = viz.id === current;
          const Icon = viz.icon;
          const label = t(viz.labelKey.replace('builder:', ''));

          const button = (
            <button
              type="button"
              role="radio"
              aria-checked={selected}
              aria-disabled={!accept.ok}
              aria-label={label}
              data-viz={viz.id}
              onClick={() => {
                if (accept.ok) setDisplayType(viz.id);
              }}
              className={cn(
                'relative flex h-8 w-8 items-center justify-center rounded-md border text-muted-foreground transition-colors',
                selected
                  ? 'border-primary bg-primary/10 text-primary'
                  : 'border-transparent hover:border-border hover:bg-muted',
                !accept.ok && 'cursor-not-allowed opacity-35 hover:border-transparent hover:bg-transparent',
              )}
            >
              <Icon aria-hidden className="h-4 w-4" />
              {suggested === viz.id && !selected && (
                <Sparkles
                  aria-hidden
                  data-suggested
                  className="absolute -right-1 -top-1 h-3 w-3 text-primary"
                />
              )}
            </button>
          );

          return (
            <Tooltip key={viz.id}>
              <TooltipTrigger asChild>{button}</TooltipTrigger>
              <TooltipContent side="bottom">
                <p className="font-medium">{label}</p>
                {reason !== null && (
                  <p className="text-xs text-muted-foreground">
                    {t(reason.replace('builder:', ''))}
                  </p>
                )}
                {suggested === viz.id && (
                  <p className="text-xs text-muted-foreground">{t('viz.suggested')}</p>
                )}
              </TooltipContent>
            </Tooltip>
          );
        })}
      </div>
    </TooltipProvider>
  );
}
