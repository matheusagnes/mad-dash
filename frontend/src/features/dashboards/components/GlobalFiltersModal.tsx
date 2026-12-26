// Global filters manager (edit page): left = orderable filter list, right =
// the selected filter's form (RHF + zod: label, key, type, multiple, options
// — static tags OR a dataset field source — default, required), below = the
// BINDING MATRIX (rows = widgets in the layout, one select per row per
// filter: Auto | dataset field | declared param | Ignorar) writing the layout
// item bindings, plus "detected params" chips (declared by widgets but with
// no matching filter → one-click import).
//
// Mount ONLY while open (the edit page conditionally renders it): every query
// in here assumes the manager is actually being used.
//
// Save PATCHes {filters, layout} through the existing update mutation and
// re-seeds the editor draft so the autosave never clobbers fresh bindings.
import { zodResolver } from '@hookform/resolvers/zod';
import { ChevronDown, ChevronUp, Loader2, Plus, Trash2, X } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { HelpHint } from '@/features/help/components/HelpHint';
import { useQueries, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { cn } from '@/lib/cn';
import { datasetsApi } from '@/features/datasets/api';
import { datasetKeys, useDataset, useReadableDatasets } from '@/features/datasets/queries';
import { widgetsApi } from '@/features/widgets/api';
import { CALENDAR, type CalendarUnit } from '@/features/widgets/lib/grouping';
import { widgetKeys } from '@/features/widgets/queries';
import { OrganizationPeriodPicker } from '@/features/settings/components/OrganizationPeriodPicker';
import type { Place } from '@/shared/filters/places';
import { Button } from '@/shared/ui/button';
import { Switch } from '@/shared/ui/switch';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { useEditorStore } from '../editor-store';
import { sourcesIn } from '@/shared/layout/sources';
import { apartFromCited, withCited } from '../lib/figures';
import { changeSource, isWidgetItem } from '../lib/layout';
import { keptScenarios, ScenarioEditor } from './ScenarioEditor';
import { defaultValueOf } from '../lib/params';
import { useUpdateDashboard, useWidgetsOf } from '../queries';
import type {
  AnyLayoutItem,
  Dashboard,
  DashboardFilterDef,
  DashboardFilterType,
  LayoutBinding,
  LayoutDoc,
  WidgetParamDef,
  WidgetSummary,
} from '../types';

const KEY_REGEX = /^[A-Za-z_][A-Za-z0-9_]*$/;
const FILTER_TYPES = [
  'text',
  'number',
  'date',
  'date_range',
  'select',
  'boolean',
  'period',
  'location',
  'id',
] as const satisfies readonly DashboardFilterType[];

const PLACES = ['country', 'state', 'city', 'postal'] as const satisfies readonly Place[];
const BARS = ['top', 'side', 'floating'] as const;

const FIRST_UNITS: CalendarUnit[] = ['day', 'week', 'month'];
const unitOptions = (units: readonly CalendarUnit[]) =>
  units.map((unit) => ({ value: unit, label: unit }));

interface FormValues {
  label: string;
  key: string;
  type: DashboardFilterType;
  multiple: boolean;
  required: boolean;
  defaultValue: string;
  optionsMode: 'static' | 'dataset';
  staticOptions: Array<{ value: string; label: string }>;
  sourceDataset: string;
  sourceField: string;
  sourceLimit: number;
  /** Other filters that leave fewer options, by key, and the field that each one is about. */
  sourceBy: Record<string, string>;
  place: Place | '';
  group: string;
  /** The card that shows it. Empty is the bar. */
  shownIn: string;
  session: boolean;
}

function formFromDef(def: DashboardFilterDef): FormValues {
  return {
    label: def.label,
    key: def.key,
    type: def.type,
    multiple: def.multiple ?? false,
    required: def.required ?? false,
    defaultValue: defaultValueOf(def),
    optionsMode: def.optionsSource ? 'dataset' : 'static',
    staticOptions: def.options ?? (def.type === 'period' ? unitOptions(FIRST_UNITS) : []),
    sourceDataset: def.optionsSource?.dataset ?? '',
    sourceField: def.optionsSource?.field ?? '',
    sourceLimit: def.optionsSource?.limit ?? 100,
    sourceBy: def.optionsSource?.by ?? {},
    place: def.place ?? '',
    group: def.group ?? '',
    shownIn: def.in ?? '',
    session: def.session ?? false,
  };
}

function defFromForm(v: FormValues): DashboardFilterDef {
  const def: DashboardFilterDef = { key: v.key, label: v.label, type: v.type };
  if (['select', 'location', 'id'].includes(v.type) && v.multiple) def.multiple = true;
  if (v.type === 'location' && v.place) def.place = v.place;
  if (v.type === 'select' || v.type === 'location') {
    if (v.optionsMode === 'dataset' && v.sourceDataset && v.sourceField) {
      const by = Object.fromEntries(Object.entries(v.sourceBy).filter(([, field]) => field !== ''));
      def.optionsSource = {
        dataset: v.sourceDataset,
        field: v.sourceField,
        limit: v.sourceLimit,
        ...(Object.keys(by).length > 0 ? { by } : {}),
      };
    } else if (v.staticOptions.length > 0) {
      def.options = v.staticOptions;
    }
  }
  if (v.type === 'period') def.options = v.staticOptions;
  if (v.defaultValue !== '') def.default = v.defaultValue;
  if (v.required) def.required = true;
  if (v.group.trim() !== '') def.group = v.group.trim();
  if (v.shownIn !== '') def.in = v.shownIn;
  if (v.session) def.session = true;
  return def;
}

/** The other filters that may leave fewer options in one: not those that already wait for it. */
function possibleParents(defs: DashboardFilterDef[], key: string): DashboardFilterDef[] {
  const waits = (def: DashboardFilterDef, seen: string[]): boolean =>
    Object.keys(def.optionsSource?.by ?? {}).some((parent) => {
      if (parent === key) return true;
      const next = defs.find((one) => one.key === parent);
      return next !== undefined && !seen.includes(parent) && waits(next, [...seen, parent]);
    });
  return defs.filter((def) => def.key !== key && def.type !== 'period' && !waits(def, [def.key]));
}

/** The filters without the ones that depended on a key that changed its name, or that left. */
function rekeyed(defs: DashboardFilterDef[], from: string, to: string | null) {
  return defs.map((def) => {
    const source = def.optionsSource;
    const field = source?.by?.[from];
    if (source === undefined || field === undefined) return def;
    const by = { ...source.by };
    delete by[from];
    if (to !== null) by[to] = field;
    return { ...def, optionsSource: { ...source, by } };
  });
}

/** The beginning of a note, without the signs that style it. */
const plainNote = (text: string) =>
  text
    .replace(/[#*_>`{}]/g, '')
    .trim()
    .slice(0, 40);

/** Filter type imported from a widget-declared param. */
function typeFromParam(p: WidgetParamDef): DashboardFilterType {
  if (p.kind === 'select' || p.multiple) return 'select';
  if (p.type === 'number') return 'number';
  if (p.type === 'date' || p.type === 'date_range') return p.type;
  return 'text';
}

const bindingValue = (binding: LayoutBinding | undefined): string => {
  if (!binding) return 'auto';
  if (binding.target === 'ignore') return 'ignore';
  if (binding.target === 'field') return `field:${binding.field ?? ''}`;
  return `param:${binding.param ?? ''}`;
};

const bindingFromValue = (value: string): LayoutBinding | null => {
  if (value === 'auto') return null;
  if (value === 'ignore') return { target: 'ignore' };
  if (value.startsWith('field:')) return { target: 'field', field: value.slice(6) };
  return { target: 'param', param: value.slice(6) };
};

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  dashboard: Dashboard;
  /**
   * The whole DRAFT document (bindings are edited on a working copy of its
   * items). Text cards and tabs travel through untouched — the modal saves
   * the complete layout, so dropping them here would delete them.
   */
  doc: LayoutDoc;
}

export function GlobalFiltersModal({ open, onOpenChange, dashboard, doc }: Props) {
  const { t } = useTranslation('dash');

  const [defs, setDefs] = useState<DashboardFilterDef[]>(() =>
    dashboard.filters.map((d) => ({ ...d })),
  );
  /** With the questions of the texts, which filters change too. */
  const [workingLayout, setWorkingLayout] = useState<AnyLayoutItem[]>(() =>
    withCited(doc).map((item) =>
      isWidgetItem(item)
        ? { ...item, bindings: item.bindings ? { ...item.bindings } : undefined }
        : { ...item },
    ),
  );
  /** Every widget has a row, also the ones that share a card or are over a picture. */
  const matrixItems = useMemo(() => sourcesIn(workingLayout), [workingLayout]);
  const [scenarios, setScenarios] = useState(doc.scenarios ?? []);
  const [selectedKey, setSelectedKey] = useState<string | null>(dashboard.filters[0]?.key ?? null);
  const [optionDraft, setOptionDraft] = useState('');
  const [isManual, setIsManual] = useState(doc.manualFilters === true);
  const [bar, setBar] = useState<(typeof BARS)[number]>(doc.filterBar ?? 'top');

  const updateMutation = useUpdateDashboard(dashboard.ulid);
  const applyAllItems = useEditorStore((s) => s.applyAllItems);

  const queryClient = useQueryClient();
  const libraryQuery = useWidgetsOf(
    matrixItems.map((item) => item.widget),
    open,
  );
  const widgetsByUlid = useMemo(
    () => new Map((libraryQuery.data ?? []).map((w) => [w.ulid, w])),
    [libraryQuery.data],
  );

  // Dataset definitions for the field lists of model/pivot widget rows.
  const datasetUlids = useMemo(() => {
    const ulids = new Set<string>();
    for (const item of matrixItems) {
      const ds = widgetsByUlid.get(item.widget)?.dataset;
      if (ds) ulids.add(ds.ulid);
    }
    return [...ulids].sort();
  }, [matrixItems, widgetsByUlid]);

  const datasetQueries = useQueries({
    queries: datasetUlids.map((ulid) => ({
      queryKey: datasetKeys.detail(ulid),
      queryFn: () => datasetsApi.get(ulid),
      staleTime: 60_000,
    })),
  });
  const datasetsById = useMemo(() => {
    const map = new Map<string, { fields: Array<{ name: string; label: string }> }>();
    datasetUlids.forEach((ulid, i) => {
      const data = datasetQueries[i]?.data;
      if (data) {
        map.set(ulid, {
          fields: data.definition.fields.map((f) => ({ name: f.name, label: f.label })),
        });
      }
    });
    return map;
    // eslint-disable-next-line react-hooks/exhaustive-deps -- datasetQueries is a new array each render; data refs are stable
  }, [datasetUlids, ...datasetQueries.map((q) => q.data)]);

  // Options-source form support data.
  const datasetsListQuery = useReadableDatasets();

  const schema = useMemo(
    () =>
      z.object({
        label: z.string().trim().min(1, t('gfm.errors.labelRequired')),
        key: z
          .string()
          .regex(KEY_REGEX, t('gfm.errors.keyInvalid'))
          .refine(
            (key) => !defs.some((d) => d.key === key && d.key !== selectedKey),
            t('gfm.errors.keyTaken'),
          ),
        type: z.enum(FILTER_TYPES),
        multiple: z.boolean(),
        required: z.boolean(),
        defaultValue: z.string(),
        optionsMode: z.enum(['static', 'dataset']),
        staticOptions: z.array(z.object({ value: z.string(), label: z.string() })),
        sourceDataset: z.string(),
        sourceField: z.string(),
        sourceLimit: z.number().int().min(1).max(500),
        sourceBy: z.record(z.string(), z.string()),
        place: z.enum(['', ...PLACES]),
        group: z.string(),
        shownIn: z.string(),
        session: z.boolean(),
      }),
    [defs, selectedKey, t],
  );

  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    mode: 'onChange',
    defaultValues: dashboard.filters[0] ? formFromDef(dashboard.filters[0]) : undefined,
  });

  const watchType = form.watch('type');
  const watchDefault = form.watch('defaultValue');
  const watchOptionsMode = form.watch('optionsMode');
  const watchSourceDataset = form.watch('sourceDataset');
  const watchSourceBy = form.watch('sourceBy') ?? {};
  const watchStaticOptions = form.watch('staticOptions') ?? [];
  const sourceDatasetQuery = useDataset(watchSourceDataset || undefined);

  /** Fold the current form into the working defs/layout (renames migrate bindings). */
  const applyForm = (
    values: FormValues,
  ): { defs: DashboardFilterDef[]; layout: AnyLayoutItem[] } => {
    if (selectedKey === null) return { defs, layout: workingLayout };
    const idx = defs.findIndex((d) => d.key === selectedKey);
    if (idx < 0) return { defs, layout: workingLayout };
    const nextDef = defFromForm(values);
    let nextDefs = defs.slice();
    nextDefs[idx] = nextDef;
    let nextLayout = workingLayout;
    if (nextDef.key !== selectedKey) {
      nextDefs = rekeyed(nextDefs, selectedKey, nextDef.key);
      nextLayout = workingLayout.map((item) => {
        if (!isWidgetItem(item)) return item;
        const binding = item.bindings?.[selectedKey];
        if (!binding) return item;
        const bindings = { ...item.bindings };
        delete bindings[selectedKey];
        bindings[nextDef.key] = binding;
        return { ...item, bindings };
      });
    }
    return { defs: nextDefs, layout: nextLayout };
  };

  /** Commit the form (when valid), then continue. Invalid form blocks. */
  const commitAndThen = (
    fn: (committed: { defs: DashboardFilterDef[]; layout: AnyLayoutItem[] }) => void,
  ) => {
    if (selectedKey === null) {
      fn({ defs, layout: workingLayout });
      return;
    }
    void form.handleSubmit((values) => {
      const committed = applyForm(values as FormValues);
      setDefs(committed.defs);
      setWorkingLayout(committed.layout);
      fn(committed);
    })();
  };

  const selectFilter = (key: string) => {
    if (key === selectedKey) return;
    commitAndThen(({ defs: nextDefs }) => {
      const def = nextDefs.find((d) => d.key === key);
      if (!def) return;
      setSelectedKey(key);
      setOptionDraft('');
      form.reset(formFromDef(def));
    });
  };

  const addFilter = () => {
    commitAndThen(({ defs: nextDefs }) => {
      let n = nextDefs.length + 1;
      while (nextDefs.some((d) => d.key === `filtro_${n}`)) n += 1;
      const def: DashboardFilterDef = {
        key: `filtro_${n}`,
        label: t('gfm.newFilterLabel'),
        type: 'text',
      };
      setDefs([...nextDefs, def]);
      setSelectedKey(def.key);
      setOptionDraft('');
      form.reset(formFromDef(def));
    });
  };

  const importParam = async (found: WidgetParamDef, widget: string) => {
    // Its options and its default are in the definition, which not everybody may read.
    const spec = await queryClient
      .fetchQuery({
        queryKey: widgetKeys.detail(widget),
        queryFn: () => widgetsApi.get(widget),
        staleTime: 60_000,
      })
      .then((answer) => answer.spec)
      .catch(() => undefined);
    const param = { ...found, ...spec?.params?.find((one) => one.name === found.name) };
    commitAndThen(({ defs: nextDefs }) => {
      if (nextDefs.some((d) => d.key === param.name)) return;
      const def: DashboardFilterDef = {
        key: param.name,
        label: param.label ?? param.name,
        type: typeFromParam(param),
        ...(param.multiple ? { multiple: true } : {}),
        ...(param.options?.length
          ? { options: param.options.map((o) => ({ value: String(o), label: String(o) })) }
          : {}),
        ...(param.default !== undefined && param.default !== null
          ? { default: param.default }
          : {}),
        ...(param.required ? { required: true } : {}),
      };
      setDefs([...nextDefs, def]);
      setSelectedKey(def.key);
      setOptionDraft('');
      form.reset(formFromDef(def));
    });
  };

  const removeFilter = (key: string) => {
    const nextDefs = rekeyed(
      defs.filter((d) => d.key !== key),
      key,
      null,
    );
    // The form has its own copy, which is what will be saved.
    form.setValue(
      'sourceBy',
      Object.fromEntries(
        Object.entries(form.getValues('sourceBy') ?? {}).filter(([k]) => k !== key),
      ),
    );
    setDefs(nextDefs);
    setWorkingLayout((items) =>
      items.map((item) => {
        if (!isWidgetItem(item) || !item.bindings?.[key]) return item;
        const bindings = { ...item.bindings };
        delete bindings[key];
        return { ...item, bindings: Object.keys(bindings).length > 0 ? bindings : undefined };
      }),
    );
    if (selectedKey === key) {
      const next = nextDefs[0] ?? null;
      setSelectedKey(next?.key ?? null);
      if (next) form.reset(formFromDef(next));
    }
  };

  const moveFilter = (key: string, delta: -1 | 1) => {
    setDefs((current) => {
      const idx = current.findIndex((d) => d.key === key);
      const to = idx + delta;
      if (idx < 0 || to < 0 || to >= current.length) return current;
      const next = current.slice();
      [next[idx], next[to]] = [next[to], next[idx]];
      return next;
    });
  };

  const setBinding = (widgetUlid: string, key: string, binding: LayoutBinding | null) => {
    setWorkingLayout((items) =>
      changeSource(items, widgetUlid, (source) => {
        const bindings = { ...source.bindings };
        if (binding === null) delete bindings[key];
        else bindings[key] = binding;
        return { ...source, bindings: Object.keys(bindings).length > 0 ? bindings : undefined };
      }),
    );
  };

  // Params declared by layout widgets with no matching filter key (dedup by name).
  const detectedParams = useMemo(() => {
    const keys = new Set(defs.map((d) => d.key));
    const seen = new Map<string, { param: WidgetParamDef; widget: string }>();
    for (const item of matrixItems) {
      for (const p of widgetsByUlid.get(item.widget)?.params ?? []) {
        if (!keys.has(p.name) && !seen.has(p.name)) {
          seen.set(p.name, { param: p, widget: item.widget });
        }
      }
    }
    return [...seen.values()];
  }, [defs, matrixItems, widgetsByUlid]);

  const save = () => {
    commitAndThen(({ defs: nextDefs, layout: nextLayout }) => {
      const kept = keptScenarios(scenarios, nextDefs);
      const { items, figures } = apartFromCited(nextLayout, doc.figures);
      const shown: Pick<LayoutDoc, 'manualFilters' | 'filterBar' | 'scenarios' | 'figures'> = {
        ...(figures.length > 0 ? { figures } : {}),
        ...(isManual ? { manualFilters: true } : {}),
        ...(bar === 'top' ? {} : { filterBar: bar }),
        ...(kept.length > 0 ? { scenarios: kept } : {}),
      };
      updateMutation.mutate(
        // The WHOLE document: tabs and text cards ride along untouched, so
        // saving filters can never quietly drop them.
        {
          filters: nextDefs,
          layout: {
            tabs: doc.tabs,
            items,
            ...(doc.width ? { width: doc.width } : {}),
            ...(doc.form ? { form: doc.form } : {}),
            ...shown,
          },
        },
        {
          onSuccess: () => {
            // Re-seed the editor draft so the debounced autosave persists the
            // SAME bindings instead of overwriting them with stale ones.
            applyAllItems(items, shown);
            toast.success(t('gfm.saved'));
            onOpenChange(false);
          },
          onError: (error) => {
            toast.error(errorText(error, t('gfm.error')));
          },
        },
      );
    });
  };

  const fieldError = (name: keyof FormValues) =>
    form.formState.errors[name]?.message as string | undefined;

  const addStaticOption = () => {
    const value = optionDraft.trim();
    if (!value) return;
    const current = form.getValues('staticOptions') ?? [];
    if (current.some((o) => o.value === value)) return;
    form.setValue('staticOptions', [...current, { value, label: value }], { shouldDirty: true });
    setOptionDraft('');
  };

  const selectedDef = defs.find((d) => d.key === selectedKey) ?? null;
  const parents = selectedKey === null ? [] : possibleParents(defs, selectedKey);
  /** Cards that have room for a filter: a link and a picture are one target each. */
  const holders = doc.items.flatMap((item) => {
    if (isWidgetItem(item)) {
      return { at: item.widget, name: widgetsByUlid.get(item.widget)?.name ?? '' };
    }
    if (['link', 'image', 'page'].includes(item.variant)) return [];
    const words = plainNote(item.title ?? item.text);
    return { at: item.id, name: t('gfm.note', { text: words }) };
  });
  const groupNames = [...new Set(defs.flatMap((def) => def.group ?? []))];
  const hasOptions = watchType === 'select' || watchType === 'location';
  const inputCls =
    'h-8 w-full rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[90vh] max-w-4xl flex-col overflow-hidden">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-1.5">
            {t('gfm.title')}
            {/* "Por que este filtro não mexeu naquele card?" lives here. */}
            <HelpHint concept="filterBinding" />
          </DialogTitle>
          <DialogDescription>{t('gfm.description')}</DialogDescription>
        </DialogHeader>

        <div className="min-h-0 flex-1 overflow-y-auto pr-1">
          <div className="grid gap-4 sm:grid-cols-[220px_1fr]">
            {/* left: filter list */}
            <div className="space-y-1.5">
              {defs.map((def, i) => (
                <div
                  key={def.key}
                  className={cn(
                    'flex items-center gap-1 rounded-md border px-2 py-1.5',
                    def.key === selectedKey
                      ? 'border-primary bg-accent'
                      : 'hover:border-primary/50',
                  )}
                >
                  <button
                    type="button"
                    className="min-w-0 flex-1 text-left"
                    onClick={() => selectFilter(def.key)}
                  >
                    <span className="block truncate text-xs font-medium">{def.label}</span>
                    <span className="block truncate font-mono text-[10px] text-muted-foreground">
                      {def.key} · {t(`gfm.types.${def.type}`)}
                    </span>
                  </button>
                  <button
                    type="button"
                    aria-label={t('gfm.moveUp', { label: def.label })}
                    disabled={i === 0}
                    className="grid h-5 w-5 place-items-center rounded text-muted-foreground hover:bg-secondary disabled:opacity-30"
                    onClick={() => moveFilter(def.key, -1)}
                  >
                    <ChevronUp className="h-3 w-3" />
                  </button>
                  <button
                    type="button"
                    aria-label={t('gfm.moveDown', { label: def.label })}
                    disabled={i === defs.length - 1}
                    className="grid h-5 w-5 place-items-center rounded text-muted-foreground hover:bg-secondary disabled:opacity-30"
                    onClick={() => moveFilter(def.key, 1)}
                  >
                    <ChevronDown className="h-3 w-3" />
                  </button>
                  <button
                    type="button"
                    aria-label={t('gfm.removeFilter', { label: def.label })}
                    className="grid h-5 w-5 place-items-center rounded text-muted-foreground hover:bg-secondary hover:text-destructive"
                    onClick={() => removeFilter(def.key)}
                  >
                    <Trash2 className="h-3 w-3" />
                  </button>
                </div>
              ))}
              <Button variant="outline" size="sm" className="w-full" onClick={addFilter}>
                <Plus className="h-3.5 w-3.5" />
                {t('addFilter')}
              </Button>
            </div>

            {/* right: selected filter form */}
            <div className="min-w-0 rounded-lg border p-3">
              {!selectedDef && (
                <p className="py-8 text-center text-sm text-muted-foreground">
                  {t('gfm.emptyForm')}
                </p>
              )}
              {selectedDef && (
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="space-y-1">
                    <Label htmlFor="gfm-label" className="text-xs">
                      {t('gfm.label')}
                    </Label>
                    <Input id="gfm-label" className="h-8 text-xs" {...form.register('label')} />
                    {fieldError('label') && (
                      <p className="text-[10px] text-destructive">{fieldError('label')}</p>
                    )}
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor="gfm-key" className="text-xs">
                      {t('gfm.key')}
                    </Label>
                    <Input
                      id="gfm-key"
                      className="h-8 font-mono text-xs"
                      {...form.register('key')}
                    />
                    {fieldError('key') && (
                      <p className="text-[10px] text-destructive">{fieldError('key')}</p>
                    )}
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor="gfm-type" className="text-xs">
                      {t('gfm.type')}
                    </Label>
                    <select
                      id="gfm-type"
                      className={inputCls}
                      {...form.register('type', {
                        // "BR" is no date, and a period is no country.
                        onChange: (event: { target: { value: string } }) => {
                          form.setValue('defaultValue', '');
                          form.setValue(
                            'staticOptions',
                            event.target.value === 'period' ? unitOptions(FIRST_UNITS) : [],
                          );
                        },
                      })}
                    >
                      {FILTER_TYPES.map((type) => (
                        <option key={type} value={type}>
                          {t(`gfm.types.${type}`)}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor="gfm-default" className="text-xs">
                      {t('gfm.default')}
                    </Label>
                    {watchType === 'date' || watchType === 'date_range' ? (
                      <div>
                        <OrganizationPeriodPicker
                          label={t('gfm.default')}
                          value={watchDefault ?? ''}
                          onChange={(value) =>
                            form.setValue('defaultValue', value, { shouldDirty: true })
                          }
                          single={watchType === 'date'}
                        />
                      </div>
                    ) : watchType === 'period' ? (
                      <select
                        id="gfm-default"
                        className={inputCls}
                        {...form.register('defaultValue')}
                      >
                        <option value="">{t('filters:asSaved')}</option>
                        {watchStaticOptions.map(({ value }) => (
                          <option key={value} value={value}>
                            {t(`filters:unit_${value}`)}
                          </option>
                        ))}
                      </select>
                    ) : (
                      <Input
                        id="gfm-default"
                        className="h-8 text-xs"
                        {...form.register('defaultValue')}
                      />
                    )}
                  </div>
                  <div className="flex items-center gap-4 sm:col-span-2">
                    <label className="flex items-center gap-1.5 text-xs">
                      <input type="checkbox" {...form.register('required')} />
                      {t('gfm.required')}
                    </label>
                    {(hasOptions || watchType === 'id') && (
                      <label className="flex items-center gap-1.5 text-xs">
                        <input type="checkbox" {...form.register('multiple')} />
                        {t('gfm.multiple')}
                      </label>
                    )}
                    <label
                      className="flex items-center gap-1.5 text-xs"
                      title={t('gfm.sessionHint')}
                    >
                      <input type="checkbox" {...form.register('session')} />
                      {t('gfm.session')}
                    </label>
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor="gfm-in" className="text-xs">
                      {t('gfm.shownIn')}
                    </Label>
                    <select id="gfm-in" className={inputCls} {...form.register('shownIn')}>
                      <option value="">{t('gfm.shownInBar')}</option>
                      {holders.map(({ at, name }) => (
                        <option key={at} value={at}>
                          {name}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor="gfm-group" className="text-xs">
                      {t('gfm.group')}
                    </Label>
                    <Input
                      id="gfm-group"
                      className="h-8 text-xs"
                      list="gfm-groups"
                      maxLength={60}
                      placeholder={t('gfm.groupNone')}
                      {...form.register('group')}
                    />
                    <datalist id="gfm-groups">
                      {groupNames.map((name) => (
                        <option key={name} value={name} />
                      ))}
                    </datalist>
                  </div>
                  {watchType === 'location' && (
                    <div className="space-y-1">
                      <Label htmlFor="gfm-place" className="text-xs">
                        {t('gfm.place')}
                      </Label>
                      <select id="gfm-place" className={inputCls} {...form.register('place')}>
                        <option value="">{t('gfm.places.any')}</option>
                        {PLACES.map((place) => (
                          <option key={place} value={place}>
                            {t(`gfm.places.${place}`)}
                          </option>
                        ))}
                      </select>
                    </div>
                  )}
                  {watchType === 'id' && (
                    <p className="text-[10px] text-muted-foreground sm:col-span-2">
                      {t('gfm.idHint')}
                    </p>
                  )}

                  {watchType === 'period' && (
                    <fieldset className="space-y-1.5 rounded-md border bg-secondary/30 p-2 sm:col-span-2">
                      <legend className="px-1 text-xs font-medium">{t('gfm.units')}</legend>
                      <div className="flex flex-wrap gap-4">
                        {CALENDAR.map((unit) => {
                          const units = watchStaticOptions.map((option) => option.value);
                          const isOn = units.includes(unit);
                          return (
                            <label key={unit} className="flex items-center gap-1.5 text-xs">
                              <input
                                type="checkbox"
                                checked={isOn}
                                // One that stands alone has nothing to change into.
                                disabled={isOn && units.length === 1}
                                onChange={() => {
                                  const next = CALENDAR.filter((one) =>
                                    one === unit ? !isOn : units.includes(one),
                                  );
                                  form.setValue('staticOptions', unitOptions(next));
                                  if (watchDefault === unit) form.setValue('defaultValue', '');
                                }}
                              />
                              {t(`filters:unit_${unit}`)}
                            </label>
                          );
                        })}
                      </div>
                      <p className="text-[10px] text-muted-foreground">{t('gfm.unitsHint')}</p>
                    </fieldset>
                  )}

                  {hasOptions && (
                    <div className="space-y-2 rounded-md border bg-secondary/30 p-2 sm:col-span-2">
                      <div className="flex items-center gap-4 text-xs">
                        <span className="font-medium">{t('gfm.optionsTitle')}</span>
                        <label className="flex items-center gap-1">
                          <input type="radio" value="static" {...form.register('optionsMode')} />
                          {t('gfm.optionsStatic')}
                        </label>
                        <label className="flex items-center gap-1">
                          <input type="radio" value="dataset" {...form.register('optionsMode')} />
                          {t('gfm.optionsDataset')}
                        </label>
                      </div>

                      {watchOptionsMode === 'static' && (
                        <>
                          <div className="flex flex-wrap gap-1">
                            {watchStaticOptions.map((option) => (
                              <span
                                key={option.value}
                                className="flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-[10px] font-medium"
                              >
                                {option.label}
                                <button
                                  type="button"
                                  aria-label={t('gfm.removeOption', { value: option.value })}
                                  onClick={() =>
                                    form.setValue(
                                      'staticOptions',
                                      (form.getValues('staticOptions') ?? []).filter(
                                        (o) => o.value !== option.value,
                                      ),
                                      { shouldDirty: true },
                                    )
                                  }
                                >
                                  <X className="h-2.5 w-2.5" />
                                </button>
                              </span>
                            ))}
                          </div>
                          <div className="flex items-center gap-1">
                            <Input
                              aria-label={t('gfm.optionInput')}
                              className="h-7 text-xs"
                              placeholder={t('gfm.optionPlaceholder')}
                              value={optionDraft}
                              onChange={(e) => setOptionDraft(e.target.value)}
                              onKeyDown={(e) => {
                                if (e.key === 'Enter') {
                                  e.preventDefault();
                                  addStaticOption();
                                }
                              }}
                            />
                            <Button
                              variant="outline"
                              size="sm"
                              className="h-7"
                              onClick={addStaticOption}
                            >
                              {t('gfm.addOption')}
                            </Button>
                          </div>
                        </>
                      )}

                      {watchOptionsMode === 'dataset' && (
                        <div className="grid gap-2 sm:grid-cols-3">
                          <div className="space-y-1">
                            <Label htmlFor="gfm-source-dataset" className="text-[10px]">
                              {t('gfm.sourceDataset')}
                            </Label>
                            <select
                              id="gfm-source-dataset"
                              className={inputCls}
                              {...form.register('sourceDataset', {
                                onChange: () => {
                                  form.setValue('sourceField', '');
                                  form.setValue('sourceBy', {});
                                },
                              })}
                            >
                              <option value="">—</option>
                              {(datasetsListQuery.data ?? []).map((ds) => (
                                <option key={ds.ulid} value={ds.ulid}>
                                  {ds.name}
                                </option>
                              ))}
                            </select>
                          </div>
                          <div className="space-y-1">
                            <Label htmlFor="gfm-source-field" className="text-[10px]">
                              {t('gfm.sourceField')}
                            </Label>
                            <select
                              id="gfm-source-field"
                              className={inputCls}
                              {...form.register('sourceField')}
                            >
                              <option value="">—</option>
                              {(sourceDatasetQuery.data?.definition.fields ?? []).map((f) => (
                                <option key={f.name} value={f.name}>
                                  {f.label || f.name}
                                </option>
                              ))}
                            </select>
                          </div>
                          <div className="space-y-1">
                            <Label htmlFor="gfm-source-limit" className="text-[10px]">
                              {t('gfm.sourceLimit')}
                            </Label>
                            <Input
                              id="gfm-source-limit"
                              type="number"
                              className="h-8 text-xs"
                              {...form.register('sourceLimit', { valueAsNumber: true })}
                            />
                          </div>
                          <p className="text-[10px] text-muted-foreground sm:col-span-3">
                            {t('gfm.sourceSeen')}
                          </p>
                          {watchSourceDataset !== '' && parents.length > 0 && (
                            <fieldset className="space-y-1.5 sm:col-span-3">
                              <legend className="text-[10px] font-medium">
                                {t('gfm.byTitle')}
                              </legend>
                              <p className="text-[10px] text-muted-foreground">{t('gfm.byHint')}</p>
                              {parents.map((parent) => (
                                <label
                                  key={parent.key}
                                  className="grid grid-cols-2 items-center gap-2 text-xs"
                                >
                                  <span className="truncate">{parent.label}</span>
                                  <select
                                    className={inputCls}
                                    value={watchSourceBy[parent.key] ?? ''}
                                    onChange={(e) =>
                                      form.setValue('sourceBy', {
                                        ...watchSourceBy,
                                        [parent.key]: e.target.value,
                                      })
                                    }
                                  >
                                    <option value="">{t('gfm.byNone')}</option>
                                    {(sourceDatasetQuery.data?.definition.fields ?? []).map((f) => (
                                      <option key={f.name} value={f.name}>
                                        {f.label || f.name}
                                      </option>
                                    ))}
                                  </select>
                                </label>
                              ))}
                            </fieldset>
                          )}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              )}
            </div>
          </div>

          {defs.length > 0 && (
            <div className="mt-3 flex items-center justify-between gap-3 rounded-lg border p-3">
              <Label htmlFor="gfm-bar" className="text-xs">
                {t('gfm.bar')}
              </Label>
              <select
                id="gfm-bar"
                className={cn(inputCls, 'w-auto')}
                value={bar}
                onChange={(e) => setBar(e.target.value as typeof bar)}
              >
                {BARS.map((place) => (
                  <option key={place} value={place}>
                    {t(`gfm.bars.${place}`)}
                  </option>
                ))}
              </select>
            </div>
          )}
          {defs.length > 0 && (
            <div className="mt-3 flex items-center justify-between gap-3 rounded-lg border p-3">
              <div>
                <Label htmlFor="gfm-manual" className="text-xs">
                  {t('gfm.manual')}
                </Label>
                <p id="gfm-manual-hint" className="text-[10px] text-muted-foreground">
                  {t('gfm.manualHint')}
                </p>
              </div>
              <Switch
                id="gfm-manual"
                aria-describedby="gfm-manual-hint"
                checked={isManual}
                onCheckedChange={setIsManual}
              />
            </div>
          )}

          {defs.length > 0 && (
            <ScenarioEditor value={scenarios} defs={defs} onChange={setScenarios} />
          )}

          {/* binding matrix */}
          {matrixItems.length > 0 && defs.length > 0 && (
            <div className="mt-4">
              <p className="mb-1.5 text-xs font-medium text-muted-foreground">
                {t('gfm.matrixTitle')}
              </p>
              <div className="overflow-x-auto rounded-lg border">
                <table className="w-full text-xs">
                  <thead>
                    <tr className="border-b bg-secondary/40 text-left">
                      <th className="px-2 py-1.5 font-medium">{t('gfm.matrixWidget')}</th>
                      {defs.map((def) => (
                        <th key={def.key} className="px-2 py-1.5 font-mono font-medium">
                          {def.key}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {matrixItems.map((item) => {
                      const summary: WidgetSummary | undefined = widgetsByUlid.get(item.widget);
                      const name = summary?.name ?? `${item.widget.slice(0, 8)}…`;
                      const fields = summary?.dataset
                        ? (datasetsById.get(summary.dataset.ulid)?.fields ?? [])
                        : [];
                      const params = summary?.params ?? [];
                      return (
                        <tr key={item.widget} className="border-b last:border-b-0">
                          <td className="max-w-40 px-2 py-1.5">
                            <span className="block truncate font-medium">{name}</span>
                            <span className="block text-[10px] text-muted-foreground">
                              {summary?.kind ?? ''}
                            </span>
                          </td>
                          {defs.map((def) => (
                            <td key={def.key} className="px-2 py-1.5">
                              <select
                                aria-label={`${def.key} · ${name}`}
                                className={cn(inputCls, 'min-w-28')}
                                value={bindingValue(item.bindings?.[def.key])}
                                onChange={(e) =>
                                  setBinding(item.widget, def.key, bindingFromValue(e.target.value))
                                }
                              >
                                <option value="auto">{t('gfm.bindingAuto')}</option>
                                {fields.length > 0 && (
                                  <optgroup label={t('gfm.bindingFieldGroup')}>
                                    {fields.map((f) => (
                                      <option key={f.name} value={`field:${f.name}`}>
                                        {f.label || f.name}
                                      </option>
                                    ))}
                                  </optgroup>
                                )}
                                {params.length > 0 && (
                                  <optgroup label={t('gfm.bindingParamGroup')}>
                                    {params.map((p) => (
                                      <option key={p.name} value={`param:${p.name}`}>
                                        {p.name}
                                      </option>
                                    ))}
                                  </optgroup>
                                )}
                                <option value="ignore">{t('gfm.bindingIgnore')}</option>
                              </select>
                            </td>
                          ))}
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </div>

        <DialogFooter className="items-center border-t pt-3 sm:justify-between">
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            {detectedParams.length > 0 && (
              <>
                <span className="text-[10px] font-medium text-muted-foreground">
                  {t('gfm.detectedParams')}
                </span>
                {detectedParams.map(({ param, widget }) => (
                  <button
                    key={param.name}
                    type="button"
                    className="flex items-center gap-1 rounded-full border border-dashed px-2 py-0.5 font-mono text-[10px] font-medium text-muted-foreground hover:border-primary hover:text-primary"
                    onClick={() => void importParam(param, widget)}
                  >
                    <Plus className="h-2.5 w-2.5" />
                    {param.name}
                  </button>
                ))}
              </>
            )}
          </div>
          <div className="flex shrink-0 gap-2">
            <Button
              variant="outline"
              onClick={() => onOpenChange(false)}
              disabled={updateMutation.isPending}
            >
              {t('common:cancel')}
            </Button>
            <Button onClick={save} disabled={updateMutation.isPending}>
              {updateMutation.isPending && <Loader2 className="h-4 w-4 animate-spin" />}
              {t('common:save')}
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
