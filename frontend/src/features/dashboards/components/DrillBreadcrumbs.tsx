// Drill-down breadcrumbs: removable chips above the canvas
// ("All › country: BR ✕"). Each chip is one filter a drill click applied;
// removing it clears that filter (popDrill), "All" clears every drill filter.
// Renders nothing while no drill is active.
import { ChevronRight, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Fragment } from 'react';
import { useEditorStore } from '../editor-store';

export function DrillBreadcrumbs() {
  const { t } = useTranslation('dash');
  const drillStack = useEditorStore((s) => s.drillStack);
  const popDrill = useEditorStore((s) => s.popDrill);
  const clearDrill = useEditorStore((s) => s.clearDrill);

  if (drillStack.length === 0) return null;

  return (
    <nav aria-label={t('drill.trail')} className="flex flex-wrap items-center gap-1 text-xs">
      <button
        type="button"
        className="rounded-md px-2 py-1 font-medium text-muted-foreground transition-colors hover:bg-secondary hover:text-foreground"
        onClick={clearDrill}
      >
        {t('drill.all')}
      </button>
      {drillStack.map((crumb) => (
        <Fragment key={crumb.key}>
          <ChevronRight className="size-3 text-muted-foreground" aria-hidden />
          <span className="inline-flex items-center gap-1 rounded-md border bg-card px-2 py-1">
            <span className="text-muted-foreground">{crumb.label ?? crumb.key}:</span>
            <span className="font-medium">{crumb.value}</span>
            <button
              type="button"
              aria-label={t('drill.remove', { label: crumb.label ?? crumb.key })}
              className="ml-0.5 rounded-sm text-muted-foreground transition-colors hover:text-foreground"
              onClick={() => popDrill(crumb.key)}
            >
              <X className="size-3" />
            </button>
          </span>
        </Fragment>
      ))}
    </nav>
  );
}
