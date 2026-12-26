/**
 * PreferencesPanel — display preferences writing into display.style and spec.limit.
 * Controls only render for viz types they apply to. What the server draws with
 * (formats, colors by rule, goals, axes) refetches the preview; the rest is instant
 * (lib/spec-hash.ts tells which is which).
 */
import { useTranslation } from 'react-i18next';
import { BRAZIL_STATES } from '@/shared/blocks/brazil-states';
import type { Block } from '@/shared/blocks/types';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { useBuilderStore } from '../../builder-store';
import { modelCompatMapping } from '../../lib/model-fields';
import { useShownColumns } from '../../lib/shown-columns';
import type { ComboRole, DisplayStyle, ResultColumn } from '../../types';
import { ReaderNotesFields } from './ReaderNotesFields';
import { OwnCodeFields } from '@/features/owncode/OwnCodeFields';
import { ColorField } from './ColorField';
import { ConditionsEditor, ScaleRange } from './ConditionsEditor';
import { ChoiceField, NumberField } from './fields';
import { GridFields } from './GridFields';
import { ColumnFormats, FormatFields } from './FormatFields';
import { GoalsEditor, GuideFields } from './GuideFields';
import { MixEditor } from './MixEditor';

const CHART_TYPES = [
  'bar',
  'bars',
  'line',
  'area',
  'donut',
  'gauge',
  'funnel',
  'combo',
  'trend',
  'stages',
  'waterfall',
  'heatmap',
  'calendar',
  'map_br',
  'radar',
  'treemap',
  'sunburst',
  'sankey',
  'boxplot',
];
const LEGEND_TYPES = ['bars', 'line', 'area', 'donut', 'pie', 'combo', 'radar'];
/** The numbers that a rule may color, and the charts whose colors say how much there is. */
const CONDITION_TYPES = ['table', 'kpis', 'trend'];
const SCALE_TYPES = ['heatmap', 'calendar', 'map_br'];
/** showValues is meaningless where the renderer draws no per-point label. */
const VALUE_LABEL_TYPES = [
  'bar',
  'bars',
  'line',
  'area',
  'donut',
  'pie',
  'gauge',
  'funnel',
  'combo',
  'waterfall',
  'heatmap',
];
/** Types whose block carries a single block-level accent. */
const ACCENT_TYPES = ['trend'];
/** Types whose block colors a LIST — per item or per series — from style.colors. */
const SERIES_COLOR_TYPES = [
  'bar',
  'bars',
  'line',
  'area',
  'donut',
  'pie',
  'funnel',
  'combo',
  'kpis',
  'stages',
  'radar',
  'treemap',
  'sunburst',
];

/** The metric column names feeding the current draft, whatever the kind. */
function useMetricNames(): string[] {
  const kind = useBuilderStore((s) => s.kind);
  const sqlMapping = useBuilderStore((s) => s.draft.mapping);
  const model = useBuilderStore((s) => s.draft.model);
  return kind === 'model' ? modelCompatMapping(model).valueCols : sqlMapping.valueCols;
}

/**
 * combo: which well each metric lands in. Roles ride in style.comboRoles
 * (see spec-map/engine/block) — the ONLY channel that works for kind=model,
 * whose spec carries no map. Defaults mirror the server's positional rule:
 * the first metric bars, the rest lines.
 *
 * A combo with an empty well cannot build, so the control refuses to move the
 * last metric out of either side.
 */
function ComboRoles() {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const style = useBuilderStore((s) => s.draft.display.style);
  const metrics = useMetricNames();
  if (metrics.length < 2) return null;

  const roles = (style.comboRoles ?? {}) as Record<string, ComboRole>;
  const roleOf = (col: string, i: number): ComboRole => roles[col] ?? (i === 0 ? 'bar' : 'line');
  const current = metrics.map(roleOf);

  const setRole = (i: number, role: ComboRole) => {
    // Keep both wells populated — the server would 422 otherwise.
    const next = current.map((r, j) => (j === i ? role : r));
    if (!next.includes('bar') || !next.includes('line')) return;
    store.patchStyle({
      comboRoles: Object.fromEntries(metrics.map((m, j) => [m, next[j]])),
    } as Partial<DisplayStyle>);
  };

  return (
    <div className="flex flex-col gap-1.5">
      <Label>{t('prefs.seriesRoles')}</Label>
      {metrics.map((col, i) => (
        <div key={col} className="flex items-center justify-between gap-2">
          <span className="truncate text-xs text-muted-foreground">{col}</span>
          <Select value={current[i]} onValueChange={(v) => setRole(i, v as ComboRole)}>
            <SelectTrigger className="h-8 w-28">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="bar">{t('prefs.roleBar')}</SelectItem>
              <SelectItem value="line">{t('prefs.roleLine')}</SelectItem>
            </SelectContent>
          </Select>
        </div>
      ))}
    </div>
  );
}

/**
 * gauge: the good/warning thresholds. Two numbers are enough to describe the
 * three bands the renderer draws — they expand into the ascending
 * style.zones[{upTo, tone}] the block contract expects.
 */
function GaugeZones() {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const style = useBuilderStore((s) => s.draft.display.style);
  const zones = Array.isArray(style.zones) ? style.zones : [];
  const warnAt = typeof zones[0]?.upTo === 'number' ? zones[0].upTo : '';
  const goodAt = typeof zones[1]?.upTo === 'number' ? zones[1].upTo : '';
  const goal = store.draft.model.goal;
  const max =
    goal && 'target' in goal ? goal.target : typeof style.max === 'number' ? style.max : 100;

  const setBand = (which: 'warn' | 'good', raw: string) => {
    const value = raw === '' ? undefined : Number(raw);
    const warn = which === 'warn' ? value : warnAt === '' ? undefined : Number(warnAt);
    const good = which === 'good' ? value : goodAt === '' ? undefined : Number(goodAt);
    if (warn === undefined && good === undefined) {
      store.patchStyle({ zones: undefined }, 'zones');
      return;
    }
    // Ascending by `upTo`: below warn is bad, up to good is warning, the rest
    // is good — the arc takes the tone of the first zone the value fits in.
    const next: DisplayStyle['zones'] = [];
    if (warn !== undefined) next.push({ upTo: warn, tone: 'neg' });
    if (good !== undefined) next.push({ upTo: good, tone: 'warn' });
    next.push({ upTo: max, tone: 'pos' });
    store.patchStyle({ zones: next }, 'zones');
  };

  return (
    <div className="flex flex-col gap-1.5">
      <Label>{t('prefs.zones')}</Label>
      <div className="grid grid-cols-2 gap-2">
        <Input
          type="number"
          aria-label={t('prefs.zoneWarn')}
          placeholder={t('prefs.zoneWarn')}
          value={warnAt}
          onChange={(e) => setBand('warn', e.target.value)}
          onBlur={() => store.endCoalesce()}
        />
        <Input
          type="number"
          aria-label={t('prefs.zoneGood')}
          placeholder={t('prefs.zoneGood')}
          value={goodAt}
          onChange={(e) => setBand('good', e.target.value)}
          onBlur={() => store.endCoalesce()}
        />
      </div>
    </div>
  );
}

/**
 * table: grouping, subtotals and alignment. All three already existed end to
 * end (engine/block → contract → DataTable) with no way to reach them; they
 * ride in `style`, never in `map`, so every one of these is Tier B — `map` is
 * part of the query hash and would refetch on a presentation toggle.
 *
 * Only NUMERIC columns are offered as totals: DataTable sums whatever it is
 * given, so a text column would quietly total to 0.
 */
function TablePrefs({ columns }: { columns: ResultColumn[] }) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const style = useBuilderStore((s) => s.draft.display.style);

  const totals = Array.isArray(style.totals)
    ? style.totals.filter((c): c is string => typeof c === 'string')
    : [];
  const numeric = columns.filter((c) => c.type === 'number');
  const groupBy = typeof style.groupBy === 'string' ? style.groupBy : '';

  if (columns.length === 0) {
    return <p className="text-xs text-muted-foreground">{t('prefs.tableNeedsPreview')}</p>;
  }

  const toggleTotal = (col: string, on: boolean) => {
    const next = on ? [...totals, col] : totals.filter((c) => c !== col);
    store.patchStyle({ totals: next.length ? next : undefined } as Partial<DisplayStyle>);
  };

  return (
    <>
      <div className="flex flex-col gap-1.5">
        <Label>{t('prefs.groupBy')}</Label>
        <Select
          value={groupBy === '' ? '__none' : groupBy}
          onValueChange={(v) =>
            store.patchStyle({ groupBy: v === '__none' ? undefined : v } as Partial<DisplayStyle>)
          }
        >
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="__none">{t('prefs.groupByNone')}</SelectItem>
            {columns.map((c) => (
              <SelectItem key={c.name} value={c.name}>
                {c.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {numeric.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <Label>{t('prefs.totals')}</Label>
          <div className="flex flex-col gap-1">
            {numeric.map((c) => (
              <label key={c.name} className="flex items-center gap-2 text-xs">
                <Checkbox
                  checked={totals.includes(c.name)}
                  onCheckedChange={(checked) => toggleTotal(c.name, checked === true)}
                  aria-label={c.name}
                />
                <span className="truncate">{c.name}</span>
              </label>
            ))}
          </div>
        </div>
      )}

      {totals.length > 0 && (
        <div className="flex items-center justify-between gap-2">
          <Label htmlFor="wb-pref-grand">{t('prefs.grandTotal')}</Label>
          <Switch
            id="wb-pref-grand"
            checked={style.grandTotal !== false}
            onCheckedChange={(checked) =>
              store.patchStyle({ grandTotal: checked ? undefined : false } as Partial<DisplayStyle>)
            }
          />
        </div>
      )}

      <div className="flex flex-col gap-1.5">
        <Label>{t('prefs.align')}</Label>
        <div className="flex flex-col gap-1">
          {columns.map((c) => {
            const align = isAlignMap(style.align) ? style.align : {};
            // No stored override → show what engine/block defaults to.
            const current = align[c.name] ?? (c.type === 'number' ? 'right' : 'left');
            return (
              <div key={c.name} className="flex items-center justify-between gap-2">
                <span className="truncate text-xs text-muted-foreground">{c.name}</span>
                <Select
                  value={current}
                  onValueChange={(v) =>
                    store.patchStyle({
                      align: { ...align, [c.name]: v as 'left' | 'right' },
                    } as Partial<DisplayStyle>)
                  }
                >
                  <SelectTrigger
                    className="h-8 w-28"
                    aria-label={t('prefs.alignOf', { col: c.name })}
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="left">{t('prefs.alignLeft')}</SelectItem>
                    <SelectItem value="right">{t('prefs.alignRight')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            );
          })}
        </div>
      </div>
    </>
  );
}

function isAlignMap(x: unknown): x is Record<string, 'left' | 'right'> {
  return (
    typeof x === 'object' &&
    x !== null &&
    !Array.isArray(x) &&
    Object.values(x).every((v) => v === 'left' || v === 'right')
  );
}

/**
 * The palette behind style.colors — one slot per item/series the block draws.
 * Slot names come from the metric wells for the multi-series types, and from
 * the previewed block's own labels for the label+value ones (a bar's slots are
 * its CATEGORIES, which no mapping knows).
 */
function SeriesColors({ preview }: { preview: Block | null }) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const style = useBuilderStore((s) => s.draft.display.style);
  const type = useBuilderStore((s) => s.draft.display.type);
  const metrics = useMetricNames();

  const slots = itemLabels(preview) ?? metrics;
  if (slots.length === 0) return null;

  const colors = Array.isArray(style.colors) ? [...style.colors] : [];
  const setColor = (i: number, color: string | undefined) => {
    const next = [...colors];
    next[i] = color as string;
    // A trailing hole is just a shorter palette; an inner one falls back to
    // the default on every side (the server filters non-strings, stableStringify and
    // the JSON round-trip in clean() prune undefined).
    while (next.length && next[next.length - 1] === undefined) next.pop();
    store.patchStyle({ colors: next.length ? next : undefined } as Partial<DisplayStyle>, 'colors');
  };

  return (
    <div className="flex flex-col gap-1.5">
      <Label>{t(type === 'kpis' ? 'prefs.itemColors' : 'prefs.seriesColors')}</Label>
      {slots.map((name, i) => (
        <div key={`${name}-${i}`} className="flex flex-col gap-1">
          <span className="truncate text-xs text-muted-foreground">{name}</span>
          <ColorField
            label={name}
            value={typeof colors[i] === 'string' ? colors[i] : undefined}
            onChange={(c) => setColor(i, c)}
            onCommit={() => store.endCoalesce()}
          />
        </div>
      ))}
    </div>
  );
}

/** Item labels of a label+value / kpis block — the palette's real slots. */
function itemLabels(block: Block | null): string[] | null {
  if (!block) return null;
  if (block.type === 'bar' || block.type === 'donut' || block.type === 'pie')
    return block.data.map((d) => d.label);
  if (block.type === 'funnel' || block.type === 'stages') return block.steps.map((s) => s.label);
  if (block.type === 'kpis') return block.items.map((i) => i.label);
  if (block.type === 'treemap' || block.type === 'sunburst') return block.nodes.map((n) => n.label);
  return null;
}

/**
 * stages: the ladder geometry plus the annotation FLAVOR of each gap.
 *
 * The gap count is (rows − 1), unknown until a preview exists — so the per-gap
 * selects render against the CURRENT previewed block, and fall back to a
 * single "all gaps" select before the first result rather than inventing a
 * row-count guess.
 */
function StagePrefs({ preview }: { preview: Block | null }) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const style = useBuilderStore((s) => s.draft.display.style);

  const steps = preview?.type === 'stages' ? preview.steps.length : 0;
  const gaps = Math.max(0, steps - 1);
  const kinds = Array.isArray(style.annotate) ? [...style.annotate] : null;
  const single = typeof style.annotate === 'string' ? style.annotate : 'ratio';
  const notes = Array.isArray(style.stageNotes) ? [...style.stageNotes] : [];

  const kindAt = (i: number) => (kinds ? (kinds[i] ?? 'off') : single);

  const setKindAt = (i: number, kind: string) => {
    const next = Array.from({ length: gaps }, (_, j) => (j === i ? kind : kindAt(j)));
    // A uniform list collapses back to the scalar form the panel started with.
    const uniform = next.every((k) => k === next[0]);
    store.patchStyle({ annotate: uniform ? next[0] : next } as Partial<DisplayStyle>);
  };

  const setNoteAt = (i: number, note: string) => {
    const next = Array.from({ length: gaps }, (_, j) => (j === i ? note : (notes[j] ?? '')));
    while (next.length && next[next.length - 1] === '') next.pop();
    store.patchStyle(
      { stageNotes: next.length ? next : undefined } as Partial<DisplayStyle>,
      'stageNotes',
    );
  };

  const kindSelect = (value: string, onChange: (v: string) => void, label: string) => (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger className="h-8 w-32" aria-label={label}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="ratio">{t('prefs.annotateRatio')}</SelectItem>
        <SelectItem value="pct">{t('prefs.annotatePct')}</SelectItem>
        <SelectItem value="delta">{t('prefs.annotateDelta')}</SelectItem>
        <SelectItem value="off">{t('prefs.annotateOff')}</SelectItem>
      </SelectContent>
    </Select>
  );

  return (
    <>
      <div className="flex flex-col gap-1.5">
        <Label>{t('prefs.widthMode')}</Label>
        <Select
          value={typeof style.widthMode === 'string' ? style.widthMode : 'ladder'}
          onValueChange={(v) =>
            store.patchStyle({ widthMode: v as 'ladder' | 'value' } as Partial<DisplayStyle>)
          }
        >
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="ladder">{t('prefs.widthLadder')}</SelectItem>
            <SelectItem value="value">{t('prefs.widthValue')}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="wb-pref-indent">{t('prefs.indentPct')}</Label>
        <Input
          id="wb-pref-indent"
          type="number"
          min={0}
          max={20}
          value={typeof style.indentPct === 'number' ? style.indentPct : ''}
          onChange={(e) =>
            store.patchStyle(
              {
                indentPct:
                  e.target.value === ''
                    ? undefined
                    : Math.max(0, Math.min(20, Number(e.target.value))),
              } as Partial<DisplayStyle>,
              'indentPct',
            )
          }
          onBlur={() => store.endCoalesce()}
          placeholder="8"
        />
      </div>

      <div className="flex flex-col gap-1.5">
        <Label>{t('prefs.annotate')}</Label>
        {gaps === 0
          ? kindSelect(
              single,
              (v) => store.patchStyle({ annotate: v } as Partial<DisplayStyle>),
              t('prefs.annotate'),
            )
          : Array.from({ length: gaps }, (_, i) => (
              <div key={i} className="flex flex-col gap-1">
                <span className="text-xs text-muted-foreground">
                  {t('prefs.gapLabel', { from: i + 1, to: i + 2 })}
                </span>
                <div className="flex items-center gap-2">
                  {kindSelect(
                    kindAt(i),
                    (v) => setKindAt(i, v),
                    t('prefs.gapLabel', { from: i + 1, to: i + 2 }),
                  )}
                  <Input
                    className="h-8"
                    value={notes[i] ?? ''}
                    maxLength={80}
                    aria-label={t('prefs.stageNote', { from: i + 1, to: i + 2 })}
                    placeholder={t('prefs.stageNotePlaceholder')}
                    onChange={(e) => setNoteAt(i, e.target.value)}
                    onBlur={() => store.endCoalesce()}
                  />
                </div>
              </div>
            ))}
      </div>

      <div className="flex items-center justify-between gap-2">
        <div className="flex flex-col">
          <Label htmlFor="wb-pref-stg-invert">{t('prefs.invert')}</Label>
          <span className="text-xs text-muted-foreground">{t('prefs.invertHint')}</span>
        </div>
        <Switch
          id="wb-pref-stg-invert"
          checked={style.invert === true}
          onCheckedChange={(checked) => store.patchStyle({ invert: checked })}
        />
      </div>
    </>
  );
}

export function PreferencesPanel({
  columns = [],
  preview = null,
}: { columns?: ResultColumn[]; preview?: Block | null } = {}) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const display = useBuilderStore((s) => s.draft.display);
  const limit = useBuilderStore((s) => s.draft.limit);
  const periodGoal = useBuilderStore((s) => (s.kind === 'model' ? s.draft.model.goal : undefined));
  const type = display.type;
  const style = display.style;
  const shown = useShownColumns(columns);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="wb-pref-title">{t('prefs.title')}</Label>
        <Input
          id="wb-pref-title"
          value={typeof style.title === 'string' ? style.title : ''}
          onChange={(e) => store.patchStyle({ title: e.target.value }, 'title')}
          onBlur={() => store.endCoalesce()}
          placeholder={t('prefs.titlePlaceholder')}
        />
      </div>

      <ReaderNotesFields />

      {CHART_TYPES.includes(type) && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="wb-pref-unit">{t('prefs.unit')}</Label>
          <Input
            id="wb-pref-unit"
            value={typeof style.unit === 'string' ? style.unit : ''}
            onChange={(e) => store.patchStyle({ unit: e.target.value }, 'unit')}
            onBlur={() => store.endCoalesce()}
            placeholder="R$, %, un…"
          />
        </div>
      )}

      <FormatFields
        label={t('prefs.format')}
        format={style.format}
        onChange={(format) => store.patchStyle({ format }, 'format')}
      />
      <ColumnFormats columns={shown} withTexts={type === 'table'} />
      {CONDITION_TYPES.includes(type) && (
        <ConditionsEditor columns={shown} hasCells={type === 'table'} />
      )}
      {type === 'kpis' && <MixEditor columns={shown} />}
      <GoalsEditor columns={shown} />
      {type === 'map_br' && (
        <ChoiceField
          label={t('region.title')}
          hint={t(style.region ? 'region.cityHint' : 'region.stateHint')}
          value={style.region ?? ''}
          onChange={(region) => store.patchStyle({ region: region || undefined })}
          options={[
            { value: '', label: t('region.states') },
            ...Object.keys(BRAZIL_STATES)
              .sort()
              .map((uf) => ({ value: uf, label: t('region.cities', { uf }) })),
          ]}
        />
      )}
      {SCALE_TYPES.includes(type) && (
        <ScaleRange value={style} onChange={(change) => store.patchStyle(change, 'scale')} />
      )}

      <details className="group border-t border-border pt-3">
        <summary className="cursor-pointer rounded py-1 text-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
          {t('prefs.advanced')}
        </summary>
        <p className="mt-1 text-xs text-muted-foreground">{t('prefs.advancedHint')}</p>
        <div className="mt-4 flex flex-col gap-4">
          {VALUE_LABEL_TYPES.includes(type) && (
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="wb-pref-values">{t('prefs.showValues')}</Label>
              <Switch
                id="wb-pref-values"
                checked={style.showValues === true}
                onCheckedChange={(checked) => store.patchStyle({ showValues: checked })}
              />
            </div>
          )}

          {LEGEND_TYPES.includes(type) && (
            <div className="flex flex-col gap-1.5">
              <Label>{t('prefs.legend')}</Label>
              <Select
                value={style.legend ?? 'auto'}
                onValueChange={(value) =>
                  store.patchStyle({ legend: value as 'auto' | 'bottom' | 'right' | 'off' })
                }
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="auto">{t('prefs.legendAuto')}</SelectItem>
                  <SelectItem value="bottom">{t('prefs.legendBottom')}</SelectItem>
                  <SelectItem value="right">{t('prefs.legendRight')}</SelectItem>
                  <SelectItem value="off">{t('prefs.legendOff')}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          )}

          {(type === 'bar' || type === 'bars') && (
            <div className="flex flex-col gap-1.5">
              <Label>{t('prefs.orientation')}</Label>
              <Select
                value={style.horizontal === true ? 'horizontal' : 'vertical'}
                onValueChange={(value) => store.patchStyle({ horizontal: value === 'horizontal' })}
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="vertical">{t('prefs.vertical')}</SelectItem>
                  <SelectItem value="horizontal">{t('prefs.horizontal')}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          )}

          {type === 'bars' && (
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="wb-pref-stacked">{t('prefs.stacked')}</Label>
              <Switch
                id="wb-pref-stacked"
                checked={style.stacked === true}
                onCheckedChange={(checked) =>
                  store.patchStyle({
                    stacked: checked,
                    // The heights of a stack only add up on an even scale.
                    ...(checked && style.axes?.scale
                      ? { axes: { ...style.axes, scale: undefined } }
                      : {}),
                  })
                }
              />
            </div>
          )}

          <GuideFields preview={preview} />

          {type === 'radar' && (
            <NumberField
              label={t('prefs.max')}
              placeholder={t('scale.auto')}
              value={style.max}
              onChange={(max) => store.patchStyle({ max }, 'max')}
              onBlur={() => store.endCoalesce()}
            />
          )}

          {type === 'gauge' && !periodGoal && (
            <div className="grid grid-cols-2 gap-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="wb-pref-min">{t('prefs.min')}</Label>
                <Input
                  id="wb-pref-min"
                  type="number"
                  value={typeof style.min === 'number' ? style.min : ''}
                  onChange={(e) =>
                    store.patchStyle(
                      { min: e.target.value === '' ? undefined : Number(e.target.value) },
                      'min',
                    )
                  }
                  onBlur={() => store.endCoalesce()}
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="wb-pref-max">{t('prefs.max')}</Label>
                <Input
                  id="wb-pref-max"
                  type="number"
                  value={typeof style.max === 'number' ? style.max : ''}
                  onChange={(e) =>
                    store.patchStyle(
                      { max: e.target.value === '' ? undefined : Number(e.target.value) },
                      'max',
                    )
                  }
                  onBlur={() => store.endCoalesce()}
                />
              </div>
            </div>
          )}

          {type === 'scatter' && (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="wb-pref-pointsize">{t('prefs.pointSize')}</Label>
              <Input
                id="wb-pref-pointsize"
                type="number"
                min={2}
                max={40}
                value={typeof style.pointSize === 'number' ? style.pointSize : ''}
                onChange={(e) =>
                  store.patchStyle(
                    { pointSize: e.target.value === '' ? undefined : Number(e.target.value) },
                    'pointSize',
                  )
                }
                onBlur={() => store.endCoalesce()}
                placeholder="8"
              />
            </div>
          )}

          {type === 'combo' && (
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="wb-pref-dualaxis">{t('prefs.dualAxis')}</Label>
              <Switch
                id="wb-pref-dualaxis"
                checked={style.dualAxis === true}
                onCheckedChange={(checked) => store.patchStyle({ dualAxis: checked })}
              />
            </div>
          )}

          {type === 'combo' && <ComboRoles />}

          {type === 'progress' && (
            <>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="wb-pref-target">{t('prefs.target')}</Label>
                <Input
                  id="wb-pref-target"
                  type="number"
                  value={typeof style.target === 'number' ? style.target : ''}
                  onChange={(e) =>
                    store.patchStyle(
                      { target: e.target.value === '' ? undefined : Number(e.target.value) },
                      'target',
                    )
                  }
                  onBlur={() => store.endCoalesce()}
                />
              </div>
              <div className="flex items-center justify-between gap-2">
                <Label htmlFor="wb-pref-showpercent">{t('prefs.showPercent')}</Label>
                <Switch
                  id="wb-pref-showpercent"
                  checked={style.showPercent === true}
                  onCheckedChange={(checked) => store.patchStyle({ showPercent: checked })}
                />
              </div>
            </>
          )}

          {(type === 'trend' || type === 'kpis') && (
            <div className="flex items-center justify-between gap-2">
              <div className="flex flex-col">
                <Label htmlFor="wb-pref-invert">{t('prefs.invert')}</Label>
                <span className="text-xs text-muted-foreground">{t('prefs.invertHint')}</span>
              </div>
              <Switch
                id="wb-pref-invert"
                checked={style.invert === true}
                onCheckedChange={(checked) => store.patchStyle({ invert: checked })}
              />
            </div>
          )}

          {type === 'trend' && (
            <>
              <div className="flex flex-col gap-1.5">
                <Label>{t('prefs.cardLayout')}</Label>
                <Select
                  value={typeof style.variant === 'string' ? style.variant : 'plain'}
                  onValueChange={(v) =>
                    store.patchStyle({
                      variant: v === 'plain' ? undefined : v,
                    } as Partial<DisplayStyle>)
                  }
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="plain">{t('prefs.layoutPlain')}</SelectItem>
                    <SelectItem value="kpi">{t('prefs.layoutKpi')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div className="flex flex-col gap-1.5">
                <Label htmlFor="wb-pref-caption">{t('prefs.caption')}</Label>
                <Input
                  id="wb-pref-caption"
                  value={typeof style.caption === 'string' ? style.caption : ''}
                  onChange={(e) =>
                    store.patchStyle({ caption: e.target.value || undefined }, 'caption')
                  }
                  onBlur={() => store.endCoalesce()}
                  placeholder={t('prefs.captionPlaceholder')}
                />
              </div>

              <div className="flex flex-col gap-1.5">
                <Label>{t('prefs.sparkline')}</Label>
                <Select
                  value={typeof style.spark === 'string' ? style.spark : 'line'}
                  onValueChange={(v) =>
                    store.patchStyle({
                      spark: v === 'line' ? undefined : (v as 'area' | 'none'),
                    } as Partial<DisplayStyle>)
                  }
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="line">{t('prefs.sparkLine')}</SelectItem>
                    <SelectItem value="area">{t('prefs.sparkArea')}</SelectItem>
                    <SelectItem value="none">{t('prefs.sparkNone')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </>
          )}

          {type === 'kpis' && (
            <>
              <div className="flex flex-col gap-1.5">
                <Label>{t('prefs.cardLayout')}</Label>
                <Select
                  value={typeof style.variant === 'string' ? style.variant : 'plain'}
                  onValueChange={(v) =>
                    store.patchStyle({
                      variant: v === 'plain' ? undefined : v,
                    } as Partial<DisplayStyle>)
                  }
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="plain">{t('prefs.layoutPlain')}</SelectItem>
                    <SelectItem value="boxed">{t('prefs.layoutBoxed')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div className="grid grid-cols-2 gap-2">
                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="wb-pref-cols">{t('prefs.columns')}</Label>
                  <Input
                    id="wb-pref-cols"
                    type="number"
                    min={1}
                    max={6}
                    value={typeof style.columns === 'number' ? style.columns : ''}
                    onChange={(e) =>
                      store.patchStyle(
                        {
                          columns:
                            e.target.value === ''
                              ? undefined
                              : Math.max(1, Math.min(6, Number(e.target.value))),
                        } as Partial<DisplayStyle>,
                        'columns',
                      )
                    }
                    onBlur={() => store.endCoalesce()}
                    placeholder={t('prefs.columnsAuto')}
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="wb-pref-empty">{t('prefs.emptyText')}</Label>
                  <Input
                    id="wb-pref-empty"
                    value={typeof style.emptyText === 'string' ? style.emptyText : ''}
                    onChange={(e) =>
                      store.patchStyle(
                        { emptyText: e.target.value || undefined } as Partial<DisplayStyle>,
                        'emptyText',
                      )
                    }
                    onBlur={() => store.endCoalesce()}
                    placeholder="—"
                  />
                </div>
              </div>
            </>
          )}

          {/* trend only: a kpis ⓘ is PER ITEM (map.items[].info), and the panel has
          no per-item editor for kpis — a block-level control would do nothing. */}
          {type === 'trend' && (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="wb-pref-info">{t('prefs.info')}</Label>
              <Input
                id="wb-pref-info"
                value={typeof style.info === 'string' ? style.info : ''}
                onChange={(e) => store.patchStyle({ info: e.target.value || undefined }, 'info')}
                onBlur={() => store.endCoalesce()}
                placeholder={t('prefs.infoPlaceholder')}
              />
            </div>
          )}

          {ACCENT_TYPES.includes(type) && (
            <div className="flex flex-col gap-1.5">
              <Label>{t('prefs.accent')}</Label>
              <ColorField
                label={t('prefs.accent')}
                value={typeof style.accent === 'string' ? style.accent : undefined}
                onChange={(c) => store.patchStyle({ accent: c } as Partial<DisplayStyle>, 'accent')}
                onCommit={() => store.endCoalesce()}
              />
            </div>
          )}

          {SERIES_COLOR_TYPES.includes(type) && <SeriesColors preview={preview} />}

          {/* The bands are fixed numbers: they would be wrong in the next period. */}
          {type === 'gauge' && !(periodGoal && 'set' in periodGoal) && <GaugeZones />}

          {type === 'stages' && <StagePrefs preview={preview} />}

          {type === 'table' && <TablePrefs columns={columns} />}
          {type === 'table' && <GridFields columns={shown} />}
          {type === 'table' && <OwnCodeFields block={preview ?? undefined} />}

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="wb-pref-limit">{t('prefs.limit')}</Label>
            <Input
              id="wb-pref-limit"
              type="number"
              min={1}
              value={limit ?? ''}
              onChange={(e) =>
                store.setLimit(e.target.value === '' ? null : Math.max(1, Number(e.target.value)))
              }
              onBlur={() => store.endCoalesce()}
              placeholder={t('prefs.limitPlaceholder')}
            />
          </div>
        </div>
      </details>
    </div>
  );
}
