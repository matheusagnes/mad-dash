/**
 * Switching the visualization is free: it never touches the question, so the
 * step chain survives every flip. A viz the current question cannot wear is
 * DISABLED with the reason spelled out — the one thing worse than a missing
 * chart type is a chart type that silently renders nothing.
 */
import { ChartColumn, ChartLine, Grid3x3, Hash, Table } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { ResultColumn } from '@/features/widgets/types';
import { cn } from '@/lib/cn';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';
import { vizOptions } from '../lib/viz-compat';
import { EXPLORE_VIZ, type ExploreQuestion, type ExploreViz } from '../types';

const ICONS: Record<ExploreViz, typeof Table> = {
  table: Table,
  bar: ChartColumn,
  line: ChartLine,
  kpis: Hash,
  pivot: Grid3x3,
};

export function VizSwitcher({
  question,
  columns,
  onPick,
}: {
  question: ExploreQuestion;
  columns: ResultColumn[];
  onPick: (viz: ExploreViz) => void;
}) {
  const { t } = useTranslation();

  return (
    <div
      role="group"
      aria-label={t('explore:viz.label')}
      className="flex items-center gap-1 rounded-md border border-border p-1"
    >
      {vizOptions(EXPLORE_VIZ, question, columns).map(({ viz, accept }) => {
        const Icon = ICONS[viz];
        const active = question.viz === viz;
        const label = t(`explore:viz.${viz}`);
        const button = (
          <button
            type="button"
            key={viz}
            onClick={() => onPick(viz)}
            disabled={!accept.ok}
            aria-pressed={active}
            aria-label={label}
            className={cn(
              'flex items-center gap-1.5 rounded px-2 py-1 text-xs font-medium transition-colors',
              active ? 'bg-primary text-primary-foreground' : 'hover:bg-accent',
              !accept.ok && 'cursor-not-allowed opacity-35',
            )}
          >
            <Icon aria-hidden className="h-4 w-4" />
            <span className="hidden sm:inline">{label}</span>
          </button>
        );
        if (accept.ok) return button;
        return (
          <Tooltip key={viz}>
            {/* A disabled button emits no pointer events — the span carries them. */}
            <TooltipTrigger asChild>
              <span tabIndex={0}>{button}</span>
            </TooltipTrigger>
            <TooltipContent>{t(accept.reasonKey)}</TooltipContent>
          </Tooltip>
        );
      })}
    </div>
  );
}
