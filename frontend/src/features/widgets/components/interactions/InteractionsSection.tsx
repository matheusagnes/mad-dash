/**
 * InteractionsSection — the "Interactions" accordion of the builder rail
 * (sql, model and pivot kinds): configures display.drill via radio-cards
 * Off | Filter this dashboard | Open a dashboard | Open a URL, each with a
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
import { ExternalLink, Plus, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { useDashboardList } from '@/features/dashboards/queries';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { useBuilderStore } from '../../builder-store';
import type { DrillConfig, DrillConfigMode, DrillEmitEntry, WidgetKind } from '../../types';

type CardId = 'off' | DrillConfigMode;

interface Props {
  kind: WidgetKind;
  /** Drillable dimension refs (model/pivot); ignored for sql. */
  dimensionRefs?: string[];
}

export function InteractionsSection({ kind, dimensionRefs = [] }: Props) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const drill = useBuilderStore((s) => s.draft.display.drill);

  const active: CardId = drill?.enabled === true ? drill.mode ?? 'filter' : 'off';

  // The keys a click will emit (drives previews + the params map).
  const emitEntries: DrillEmitEntry[] =
    kind === 'sql'
      ? drill?.emit ?? []
      : drill?.emit && drill.emit.length > 0
        ? drill.emit
        : dimensionRefs.map((ref): DrillEmitEntry => ({ from: ref }));
  const emitKeys = emitEntries.map((e) => e.as ?? e.from).filter((key) => key !== '');

  const patch = (partial: Partial<DrillConfig>, coalesce?: string) =>
    store.setDrill({ enabled: true, mode: active === 'off' ? 'filter' : active, ...drill, ...partial }, coalesce);

  const selectCard = (card: CardId) => {
    if (card === active) return;
    if (card === 'off') {
      store.setDrill(undefined);
      return;
    }
    // Switching modes keeps emit/target so nothing configured is lost.
    store.setDrill({ ...drill, enabled: true, mode: card });
  };

  const noKeys = kind !== 'sql' && dimensionRefs.length === 0;

  const previewKeys = emitKeys.length > 0 ? emitKeys.join(', ') : '—';
  const preview: Record<Exclude<CardId, 'off'>, string> = {
    filter: t('interactions.preview.filter', { keys: previewKeys }),
    dashboard: t('interactions.preview.dashboard', { keys: previewKeys }),
    url: t('interactions.preview.url'),
  };

  const cards: Array<{ id: CardId; title: string; desc: string }> = [
    { id: 'off', title: t('interactions.off'), desc: t('interactions.offDesc') },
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
            disabled={noKeys && card.id !== 'off'}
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
      {active === 'dashboard' && <DashboardTarget drill={drill} emitKeys={emitKeys} onPatch={patch} />}
      {active === 'url' && <UrlTarget drill={drill} emitKeys={emitKeys} onPatch={patch} />}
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

/** dashboard mode: published-dashboard picker + emitted-key → target-key map. */
function DashboardTarget({
  drill,
  emitKeys,
  onPatch,
}: {
  drill: DrillConfig | undefined;
  emitKeys: string[];
  onPatch: (partial: Partial<DrillConfig>, coalesce?: string) => void;
}) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const list = useDashboardList('');
  const published = (list.data?.items ?? []).filter((d) => d.publishedAt !== null);
  const target = drill?.target ?? {};
  const params = target.params ?? Object.fromEntries(emitKeys.map((key) => [key, `{{${key}}}`]));

  /** The target filter key currently receiving {{token}} (default: the token). */
  const keyFor = (token: string) =>
    Object.entries(params).find(([, template]) => template === `{{${token}}}`)?.[0] ?? '';

  const setKeyFor = (token: string, key: string) => {
    const next: Record<string, string> = {};
    for (const [k, template] of Object.entries(params)) {
      if (template !== `{{${token}}}`) next[k] = template;
    }
    if (key !== '') next[key] = `{{${token}}}`;
    onPatch({ target: { ...target, params: next } }, `params.${token}`);
  };

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-col gap-1.5">
        <Label>{t('interactions.targetDashboard')}</Label>
        <Select
          value={target.dashboard ?? ''}
          onValueChange={(dashboard) =>
            onPatch({
              target: { ...target, dashboard, params: target.params ?? params },
            })
          }
        >
          <SelectTrigger aria-label={t('interactions.targetDashboard')}>
            <SelectValue placeholder={t('interactions.targetPlaceholder')} />
          </SelectTrigger>
          <SelectContent>
            {published.length === 0 && (
              <p className="px-2 py-1.5 text-xs text-muted-foreground">
                {t('interactions.noPublished')}
              </p>
            )}
            {published.map((d) => (
              <SelectItem key={d.ulid} value={d.ulid}>
                {d.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {emitKeys.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <Label>{t('interactions.paramsTitle')}</Label>
          {emitKeys.map((token) => (
            <div key={token} className="flex items-center gap-1.5">
              <span className="shrink-0 rounded bg-secondary px-1.5 py-0.5 font-mono text-[11px]">
                {`{{${token}}}`}
              </span>
              <span className="text-xs text-muted-foreground">→</span>
              <Input
                value={keyFor(token)}
                onChange={(e) => setKeyFor(token, e.target.value)}
                onBlur={() => store.endCoalesce()}
                placeholder={token}
                aria-label={t('interactions.paramKeyFor', { token })}
              />
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

/** url mode: template input with {{token}} chips + new-tab toggle. */
function UrlTarget({
  drill,
  emitKeys,
  onPatch,
}: {
  drill: DrillConfig | undefined;
  emitKeys: string[];
  onPatch: (partial: Partial<DrillConfig>, coalesce?: string) => void;
}) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const target = drill?.target ?? {};
  const template = target.urlTemplate ?? '';

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="wb-drill-url">{t('interactions.urlTemplate')}</Label>
        <Input
          id="wb-drill-url"
          value={template}
          onChange={(e) => onPatch({ target: { ...target, urlTemplate: e.target.value } }, 'url')}
          onBlur={() => store.endCoalesce()}
          placeholder="https://example.com/?country={{country}}"
        />
        {emitKeys.length > 0 && (
          <div className="flex flex-wrap gap-1">
            {emitKeys.map((token) => (
              <button
                key={token}
                type="button"
                className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[11px] hover:bg-secondary/70"
                title={t('interactions.insertToken')}
                onClick={() =>
                  onPatch({ target: { ...target, urlTemplate: `${template}{{${token}}}` } })
                }
              >
                {`{{${token}}}`}
              </button>
            ))}
          </div>
        )}
      </div>
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor="wb-drill-newtab" className="flex items-center gap-1">
          <ExternalLink className="h-3 w-3" /> {t('interactions.newTab')}
        </Label>
        <Switch
          id="wb-drill-newtab"
          checked={target.newTab === true}
          onCheckedChange={(newTab) => onPatch({ target: { ...target, newTab } })}
        />
      </div>
    </div>
  );
}
