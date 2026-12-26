/** Segments: conditions of the model with a name, for questions and metrics to share. */
import { Pencil, Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogForm,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { identifierFrom } from '../lib/definition';
import { useModelStore } from '../model-store';
import { DATASET_CAPS, segmentSchema } from '../schemas';
import type { MetricCondition, MetricFilter, Segment } from '../types';
import { ConditionRows } from './ConditionRows';
import { DescriptionField } from './DescriptionField';

type Errors = Partial<Record<'name' | 'label' | 'filter', string>>;

/** "Cliente ativo" → "cliente_ativo". */
function nameFrom(label: string): string {
  const plain = label.trim().toLowerCase().normalize('NFD').replace(/\p{M}/gu, '');
  return plain === '' ? '' : identifierFrom(plain).slice(0, 60);
}

const isFilter = (row: MetricCondition): row is MetricFilter => 'field' in row;

function SegmentForm({ initial, onDone }: { initial: Segment | null; onDone: () => void }) {
  const { t } = useTranslation('models');
  const segments = useModelStore((state) => state.definition.segments);
  const addSegment = useModelStore((state) => state.addSegment);
  const updateSegment = useModelStore((state) => state.updateSegment);
  const [label, setLabel] = useState(initial?.label ?? '');
  // Until somebody writes one, the name is made of the label.
  const [name, setName] = useState(initial?.name ?? null);
  const [description, setDescription] = useState(initial?.description ?? '');
  const [filter, setFilter] = useState<MetricCondition[]>(
    initial?.filter ?? [{ field: '', op: '=', value: '' }],
  );
  const [errors, setErrors] = useState<Errors>({});

  const shownName = name ?? nameFrom(label);

  const submit = () => {
    const segment: Segment = {
      name: shownName.trim(),
      label: label.trim(),
      ...(description.trim() ? { description: description.trim() } : {}),
      filter: filter.filter(isFilter),
    };
    const next: Errors = {};
    const parsed = segmentSchema(t).safeParse(segment);
    for (const { path, message } of parsed.error?.issues ?? []) {
      if (path[0] === 'name' || path[0] === 'label') next[path[0]] ??= message;
      if (path[0] === 'filter')
        next.filter ??= path.length === 1 ? message : t('metricsTab.filterInvalid');
    }
    if (segments.some((other) => other.name === segment.name && other.name !== initial?.name)) {
      next.name ??= t('validation.duplicateSegment', { name: segment.name });
    }
    setErrors(next);
    if (Object.keys(next).length > 0) return;
    if (initial) updateSegment(initial.name, segment);
    else addSegment(segment);
    onDone();
  };

  const input = (key: 'label' | 'name', value: string, onChange: (value: string) => void) => (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={`segment-${key}`}>{t(`fields.${key}`)}</Label>
      <Input
        id={`segment-${key}`}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        className={key === 'name' ? 'font-mono' : undefined}
        placeholder={key === 'label' ? t('segmentsTab.labelPlaceholder') : undefined}
        aria-invalid={errors[key] !== undefined}
        aria-describedby={errors[key] ? `segment-${key}-error` : undefined}
      />
      {errors[key] && (
        <p id={`segment-${key}-error`} role="alert" className="text-xs text-destructive">
          {errors[key]}
        </p>
      )}
    </div>
  );

  return (
    <DialogForm onSubmit={submit}>
      <div className="flex flex-col gap-4">
        <div className="grid gap-4 sm:grid-cols-2">
          {input('label', label, setLabel)}
          {input('name', shownName, setName)}
        </div>
        <DescriptionField id="segment-description" value={description} onChange={setDescription} />
        <div className="flex flex-col gap-2">
          <p className="text-sm font-medium text-foreground">{t('segmentsTab.conditions')}</p>
          <p className="text-xs text-muted-foreground">{t('segmentsTab.conditionsHint')}</p>
          <ConditionRows rows={filter} onChange={setFilter} error={errors.filter} />
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('common:cancel')}
        </Button>
        <Button type="submit">
          {t(initial ? 'segmentsTab.submitSave' : 'segmentsTab.submitCreate')}
        </Button>
      </DialogFooter>
    </DialogForm>
  );
}

export function SegmentsSection() {
  const { t } = useTranslation('models');
  const segments = useModelStore((state) => state.definition.segments);
  const hasFields = useModelStore((state) => state.definition.fields.length > 0);
  const removeSegment = useModelStore((state) => state.removeSegment);
  /** `null` is a new one. */
  const [editing, setEditing] = useState<Segment | null>();

  return (
    <div className="flex flex-col gap-3">
      <p className="text-sm text-muted-foreground">
        {t(segments.length === 0 ? 'segmentsTab.empty' : 'segmentsTab.hint')}
      </p>
      <ul className="flex flex-col gap-1">
        {segments.map((segment) => (
          <li
            key={segment.name}
            className="flex flex-wrap items-center gap-3 rounded-md border border-border px-3 py-2"
          >
            <span className="font-mono text-xs text-foreground">{segment.name}</span>
            <span className="text-sm text-muted-foreground">{segment.label}</span>
            <Badge variant="outline">
              {t('metricsTab.conditions', { count: segment.filter.length })}
            </Badge>
            <span className="ml-auto flex items-center gap-1">
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('segmentsTab.edit', { name: segment.label })}
                onClick={() => setEditing(segment)}
              >
                <Pencil aria-hidden className="h-4 w-4" />
              </Button>
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('segmentsTab.remove', { name: segment.label })}
                onClick={() => removeSegment(segment.name)}
              >
                <Trash2 aria-hidden className="h-4 w-4" />
              </Button>
            </span>
          </li>
        ))}
      </ul>
      <Button
        variant="outline"
        size="sm"
        className="self-start"
        disabled={!hasFields || segments.length >= DATASET_CAPS.segments}
        onClick={() => setEditing(null)}
      >
        <Plus aria-hidden className="h-4 w-4" />
        {t('segmentsTab.add')}
      </Button>
      <Dialog
        open={editing !== undefined}
        onOpenChange={(open) => {
          if (!open) setEditing(undefined);
        }}
      >
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>
              {t(editing ? 'segmentsTab.editTitle' : 'segmentsTab.createTitle')}
            </DialogTitle>
            <DialogDescription>{t('segmentsTab.description')}</DialogDescription>
          </DialogHeader>
          {editing !== undefined && (
            <SegmentForm initial={editing} onDone={() => setEditing(undefined)} />
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}
