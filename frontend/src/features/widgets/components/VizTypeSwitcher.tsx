/**
 * Named recommendations first, with the complete gallery one action away.
 * Compatibility and conversion still use the registry and existing store.
 */
import { useId, useMemo, useState } from 'react';
import { Sparkles } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/shared/ui/tooltip';
import { useBuilderStore } from '../builder-store';
import { modelCompatMapping } from '../lib/model-fields';
import { drawnMapping } from '../lib/spec-map';
import { suggestViz } from '../lib/suggest-viz';
import type { ResultColumn } from '../types';
import { VIZ_REGISTRY } from '../viz-registry';

export function VizTypeSwitcher({ columns }: { columns: ResultColumn[] }) {
  const { t } = useTranslation('builder');
  const [expanded, setExpanded] = useState(false);
  const groupId = useId();
  const kind = useBuilderStore((s) => s.kind);
  const sqlMapping = useBuilderStore((s) => s.draft.mapping);
  const model = useBuilderStore((s) => s.draft.model);
  const current = useBuilderStore((s) => s.draft.display.type);
  const style = useBuilderStore((s) => s.draft.display.style);
  const typeLocked = useBuilderStore((s) => s.draft.typeLocked);
  const setDisplayType = useBuilderStore((s) => s.setDisplayType);

  const mapping = useMemo(
    () => drawnMapping(kind === 'model' ? modelCompatMapping(model) : sqlMapping, style),
    [kind, model, sqlMapping, style],
  );

  const suggested = typeLocked ? null : suggestViz(mapping, columns);
  const ranking = [
    suggestViz(mapping, columns),
    'table',
    'bar',
    'line',
    'kpis',
    'donut',
    ...VIZ_REGISTRY.map((viz) => viz.id),
  ];
  const recommended = [...new Set(ranking)]
    .flatMap((id) => {
      const viz = VIZ_REGISTRY.find((item) => item.id === id);
      return viz && viz.accepts(mapping, columns).ok ? [viz] : [];
    })
    .slice(0, 4);
  // Preserve reading order while selecting with arrow keys. An uncommon
  // stored choice still belongs in the compact picker, in its last slot.
  if (!recommended.some((viz) => viz.id === current)) {
    const selected = VIZ_REGISTRY.find((viz) => viz.id === current);
    if (selected) recommended.splice(3, 1, selected);
  }
  // The ranges of a histogram are made by the model.
  const visible = expanded
    ? VIZ_REGISTRY.filter((viz) => viz.id !== 'histogram' || kind === 'model')
    : recommended;

  return (
    <TooltipProvider delayDuration={100}>
      <div className="flex flex-col gap-2">
        <div
          id={groupId}
          role="radiogroup"
          aria-label={t('vizType')}
          className="flex flex-wrap items-center gap-2"
        >
          {visible.map((viz) => {
            const accept =
              kind === 'model' && model.goal && viz.id !== 'gauge'
                ? { ok: false, reasonKey: 'builder:goal.locked' }
                : viz.accepts(mapping, columns);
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
                tabIndex={selected ? 0 : -1}
                data-viz={viz.id}
                onKeyDown={(event) => {
                  if (
                    !['ArrowRight', 'ArrowDown', 'ArrowLeft', 'ArrowUp', 'Home', 'End'].includes(
                      event.key,
                    )
                  )
                    return;
                  event.preventDefault();
                  const buttons = Array.from(
                    event.currentTarget
                      .closest('[role="radiogroup"]')!
                      .querySelectorAll<HTMLButtonElement>('[role="radio"][aria-disabled="false"]'),
                  );
                  if (buttons.length === 0) return;
                  const index = buttons.indexOf(event.currentTarget);
                  const next =
                    event.key === 'Home'
                      ? 0
                      : event.key === 'End'
                        ? buttons.length - 1
                        : (index +
                            (['ArrowRight', 'ArrowDown'].includes(event.key) ? 1 : -1) +
                            buttons.length) %
                          buttons.length;
                  buttons[next].focus();
                  buttons[next].click();
                }}
                onClick={() => {
                  if (accept.ok) setDisplayType(viz.id);
                }}
                className={cn(
                  'relative flex min-h-10 items-center justify-center gap-2 rounded-md border px-3 py-2 text-xs font-medium text-muted-foreground transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                  selected
                    ? 'border-primary bg-primary/10 text-primary'
                    : 'border-transparent hover:border-border hover:bg-muted',
                  !accept.ok &&
                    'cursor-not-allowed opacity-35 hover:border-transparent hover:bg-transparent',
                )}
              >
                <Icon aria-hidden className="h-4 w-4" />
                <span>{label}</span>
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
        <button
          type="button"
          aria-expanded={expanded}
          aria-controls={groupId}
          onClick={() => setExpanded(!expanded)}
          className="self-start rounded text-xs font-medium text-primary underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          {t(expanded ? 'viz.showRecommended' : 'viz.showAll')}
        </button>
      </div>
    </TooltipProvider>
  );
}
