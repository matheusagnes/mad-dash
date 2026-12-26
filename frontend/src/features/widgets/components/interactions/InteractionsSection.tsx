/**
 * InteractionsSection — the "Interactions" accordion of the builder rail
 * (sql, model and pivot kinds): configures display.drill via radio-cards
 * Off | Go down | Filter this dashboard | Open a dashboard | Open a URL, each with a
 * natural-language preview of what a click will do.
 *
 * Tier B: display.drill is not part of the query-spec projections, so edits
 * never refetch the preview — meta.drill only materializes on real renders,
 * which is fine: the builder shows the LOCAL config state.
 *
 * Emit: model/pivot default to every dimension (as = field ref) — no emit
 * editor for them in v1. The sql kind has no dimension metadata, so it gets
 * an explicit column→key list (required by the save-time validator).
 */
import { Plus, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useBuilderStore } from '../../builder-store';
import type { CatalogItem } from '../../lib/model-fields';
import type { DrillConfig, DrillConfigMode, DrillEmitEntry, WidgetKind } from '../../types';
import { ColumnClicks } from './ColumnClicks';
import { FieldList } from './FieldList';
import { PointsEditor } from './PointsEditor';
import { DashboardTarget, UrlTarget } from './targets';

type CardId = 'off' | Exclude<DrillConfigMode, 'none'>;

interface Props {
  kind: WidgetKind;
  /** Drillable dimension refs (model/pivot); ignored for sql. */
  dimensionRefs?: string[];
  /** The metrics in the card (model). */
  metricRefs?: string[];
  /** What the model has; none for sql, whose numbers open nothing. */
  catalog?: CatalogItem[];
  /** Its numbers are not the ones of the model, so there is nothing of it to open. */
  isInSteps?: boolean;
}

export function InteractionsSection({
  kind,
  dimensionRefs = [],
  metricRefs = [],
  catalog = [],
  isInSteps = false,
}: Props) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const drill = useBuilderStore((s) => s.draft.display.drill);

  const type = useBuilderStore((s) => s.draft.display.type);

  const mode = drill?.enabled === true ? (drill.mode ?? 'filter') : 'off';
  const active: CardId = mode === 'none' ? 'off' : mode;

  // The keys a click will emit (drives previews + the params map).
  const emitEntries: DrillEmitEntry[] =
    kind === 'sql'
      ? (drill?.emit ?? [])
      : drill?.emit && drill.emit.length > 0
        ? drill.emit
        : dimensionRefs.map((ref): DrillEmitEntry => ({ from: ref }));
  const emitKeys = emitEntries.map((e) => e.as ?? e.from).filter((key) => key !== '');

  const patch = (partial: Partial<DrillConfig>, coalesce?: string) =>
    store.setDrill(
      { enabled: true, mode: active === 'off' ? 'filter' : active, ...drill, ...partial },
      coalesce,
    );

  const selectCard = (card: CardId) => {
    if (card === active) return;
    if (card === 'off') {
      const { columns } = drill ?? {};
      store.setDrill(columns && { enabled: true, mode: 'none', columns });
      return;
    }
    // Switching modes keeps emit/target so nothing configured is lost.
    store.setDrill({ ...drill, enabled: true, mode: card });
  };

  const noKeys = kind !== 'sql' && dimensionRefs.length === 0;
  const opensPoints = kind !== 'sql' && !isInSteps && catalog.length > 0;

  const previewKeys = emitKeys.length > 0 ? emitKeys.join(', ') : '—';
  const preview: Record<Exclude<CardId, 'off'>, string> = {
    filter: t('interactions.preview.filter', { keys: previewKeys }),
    dashboard: t('interactions.preview.dashboard', { keys: previewKeys }),
    url: t('interactions.preview.url'),
    levels: t('interactions.preview.levels'),
  };

  const cards: Array<{ id: CardId; title: string; desc: string }> = [
    { id: 'off', title: t('interactions.off'), desc: t('interactions.offDesc') },
    ...(kind === 'sql' || isInSteps
      ? []
      : [{ id: 'levels' as const, title: t('interactions.levels'), desc: preview.levels }]),
    { id: 'filter', title: t('interactions.filter'), desc: preview.filter },
    { id: 'dashboard', title: t('interactions.dashboard'), desc: preview.dashboard },
    { id: 'url', title: t('interactions.url'), desc: preview.url },
  ];

  return (
    <div className="flex flex-col gap-3">
      {noKeys && <p className="text-xs text-muted-foreground">{t('interactions.noDims')}</p>}

      <div role="radiogroup" aria-label={t('panel.interactions')} className="flex flex-col gap-1.5">
        {cards.map((card) => (
          <button
            key={card.id}
            type="button"
            role="radio"
            aria-checked={active === card.id}
            disabled={noKeys && card.id !== 'off' && card.id !== 'levels'}
            className={cn(
              'rounded-md border p-2 text-left transition-colors disabled:opacity-50',
              active === card.id ? 'border-primary bg-primary/5' : 'hover:bg-secondary',
            )}
            onClick={() => selectCard(card.id)}
          >
            <span className="block text-xs font-semibold">{card.title}</span>
            <span className="block text-[11px] text-muted-foreground">{card.desc}</span>
          </button>
        ))}
      </div>

      {active !== 'off' && kind === 'sql' && <SqlEmitEditor drill={drill} onPatch={patch} />}
      {active === 'dashboard' && (
        <DashboardTarget drill={drill} emitKeys={emitKeys} onPatch={patch} />
      )}
      {active === 'url' && <UrlTarget drill={drill} emitKeys={emitKeys} onPatch={patch} />}
      {active === 'levels' && (
        <FieldList
          label={t('interactions.levelsTitle')}
          hint={t('interactions.levelsHint')}
          catalog={catalog}
          value={drill?.levels ?? []}
          onChange={(levels) => patch({ levels })}
          grouped
        />
      )}
      {kind === 'model' && type === 'table' && dimensionRefs.length > 0 && (
        <ColumnClicks
          catalog={catalog}
          columns={[...dimensionRefs, ...metricRefs]}
          emit={dimensionRefs.map((from) => ({ from }))}
          drill={drill}
          onChange={store.setDrill}
        />
      )}
      {opensPoints && <PointsEditor catalog={catalog} />}
    </div>
  );
}

/** sql kind: explicit result-column → filter-key list (validator requires it). */
function SqlEmitEditor({
  drill,
  onPatch,
}: {
  drill: DrillConfig | undefined;
  onPatch: (partial: Partial<DrillConfig>, coalesce?: string) => void;
}) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const emit = drill?.emit ?? [];

  const update = (index: number, key: 'from' | 'as', value: string) => {
    const next = emit.map((e, i) => (i === index ? { ...e, [key]: value } : e));
    onPatch({ emit: next }, `emit.${index}.${key}`);
  };

  return (
    <div className="flex flex-col gap-1.5">
      <Label>{t('interactions.emitTitle')}</Label>
      {emit.map((entry, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <Input
            value={entry.from}
            onChange={(e) => update(index, 'from', e.target.value)}
            onBlur={() => store.endCoalesce()}
            placeholder={t('interactions.emitFrom')}
            aria-label={t('interactions.emitFrom')}
          />
          <Input
            value={entry.as ?? ''}
            onChange={(e) => update(index, 'as', e.target.value)}
            onBlur={() => store.endCoalesce()}
            placeholder={entry.from || t('interactions.emitAs')}
            aria-label={t('interactions.emitAs')}
          />
          <Button
            variant="ghost"
            size="icon"
            aria-label={t('interactions.removeEmit')}
            onClick={() => onPatch({ emit: emit.filter((_, i) => i !== index) })}
          >
            <X className="h-3.5 w-3.5" />
          </Button>
        </div>
      ))}
      <Button
        variant="outline"
        size="sm"
        className="self-start"
        onClick={() => onPatch({ emit: [...emit, { from: '' }] })}
      >
        <Plus className="h-3.5 w-3.5" /> {t('interactions.addEmit')}
      </Button>
    </div>
  );
}
