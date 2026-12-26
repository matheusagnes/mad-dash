/** How a table goes on pages: its groups, the paper and what is at the top and at the bottom. */
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Label } from '@/shared/ui/label';
import { useBuilderStore } from '../../builder-store';
import { finalGroups } from '../../lib/model-fields';
import type { ReportBand, ReportGroup, ReportSettings, ResultColumn } from '../../types';
import { BandTexts } from './BandTexts';
import { LetterheadField } from './LetterheadField';
import { ChoiceField, NumberField, Section, SwitchField, TextField } from '../prefs/fields';

const MOST_LEVELS = 4;
const PAPERS = ['a4', 'a3', 'letter', 'legal'] as const;

export function ReportPanel({
  columns,
  onStart,
}: {
  columns: ResultColumn[];
  /** The pages are what the person wants to see now. */
  onStart: () => void;
}) {
  const { t } = useTranslation('builder');
  const isTable = useBuilderStore((s) => s.draft.display.type === 'table');
  const report = useBuilderStore((s) => s.draft.display.report);
  const setReport = useBuilderStore((s) => s.setReport);
  const flush = useBuilderStore((s) => s.endCoalesce);
  const colorId = useId();
  if (!isTable) return null;

  const change = (patch: Partial<ReportSettings>, coalesce?: string) =>
    setReport({ ...report, ...patch }, coalesce);

  return (
    <Section title={t('report.title')} isUsed={report !== undefined}>
      <SwitchField
        label={t('report.on')}
        hint={t('report.onHint')}
        value={report !== undefined}
        onChange={(on) => {
          setReport(on ? { groups: [] } : undefined);
          if (on) onStart();
        }}
      />
      {report !== undefined && (
        <>
          <Groups
            columns={columns}
            groups={report.groups ?? []}
            onChange={(groups) => change({ groups })}
          />
          <div className="grid grid-cols-2 gap-3">
            <ChoiceField
              label={t('report.paper')}
              value={report.paper ?? 'a4'}
              options={PAPERS.map((value) => ({ value, label: t(`report.papers.${value}`) }))}
              onChange={(paper) => change({ paper })}
            />
            <ChoiceField
              label={t('report.orientation')}
              value={
                report.landscape === undefined
                  ? 'auto'
                  : report.landscape
                    ? 'landscape'
                    : 'portrait'
              }
              options={(['auto', 'portrait', 'landscape'] as const).map((value) => ({
                value,
                label: t(`report.orientations.${value}`),
              }))}
              onChange={(value) =>
                change({ landscape: value === 'auto' ? undefined : value === 'landscape' })
              }
            />
            <NumberField
              label={t('report.size')}
              value={report.size}
              min={6}
              max={14}
              step={1}
              placeholder={t('report.sizeAuto')}
              onChange={(size) => change({ size }, 'size')}
              onBlur={flush}
            />
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={colorId}>{t('report.accent')}</Label>
              <div className="flex items-center gap-2">
                <input
                  id={colorId}
                  type="color"
                  className="h-9 w-12 cursor-pointer rounded border border-input bg-background p-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  value={report.accent ?? '#ffffff'}
                  onChange={(e) => change({ accent: e.target.value }, 'accent')}
                  onBlur={flush}
                />
                {report.accent !== undefined && (
                  <Button variant="ghost" size="sm" onClick={() => change({ accent: undefined })}>
                    {t('report.noAccent')}
                  </Button>
                )}
              </div>
            </div>
          </div>
          <SwitchField
            label={t('report.stripes')}
            value={report.stripes ?? false}
            onChange={(on) => change({ stripes: on || undefined })}
          />
          <LetterheadField
            value={report.letterhead}
            onChange={(letterhead) => change({ letterhead })}
          />
          <Band
            name="header"
            band={report.header}
            onChange={(header, side) => change({ header }, side && `header.${side}`)}
          />
          <Band
            name="footer"
            band={report.footer}
            onChange={(footer, side) => change({ footer }, side && `footer.${side}`)}
          />
          <SwitchField
            label={t('report.cover')}
            hint={t('report.coverHint')}
            value={report.cover !== undefined}
            onChange={(on) => change({ cover: on ? {} : undefined })}
          />
          {report.cover !== undefined && (
            <Cover
              cover={report.cover}
              onChange={(cover, field) => change({ cover }, `cover.${field}`)}
            />
          )}
        </>
      )}
    </Section>
  );
}

function Groups({
  columns,
  groups,
  onChange,
}: {
  columns: ResultColumn[];
  groups: ReportGroup[];
  onChange: (groups: ReportGroup[]) => void;
}) {
  const { t } = useTranslation('builder');
  const kind = useBuilderStore((s) => s.kind);
  const model = useBuilderStore((s) => s.draft.model);
  if (kind !== 'model') {
    return <p className="text-xs text-muted-foreground">{t('report.groupsNeedModel')}</p>;
  }

  const fields = finalGroups(model).map((field) => ({
    value: field,
    label:
      model.dimensions.find((dimension) => dimension.field === field)?.label ||
      columns.find((column) => column.name === field)?.label ||
      field,
  }));
  // A group whose field left the analysis is not saved, so it is not here either.
  const shown = groups.filter((group) => fields.some(({ value }) => value === group.col));
  const free = fields.filter(({ value }) => !shown.some((group) => group.col === value));
  const change = (at: number, patch: Partial<ReportGroup>) =>
    onChange(shown.map((group, i) => (i === at ? { ...group, ...patch } : group)));
  const move = (at: number, by: number) => {
    const next = [...shown];
    [next[at], next[at + by]] = [next[at + by], next[at]];
    onChange(next);
  };
  // The rows need a field of their own.
  const canAdd = shown.length < MOST_LEVELS && free.length > 1;

  return (
    <fieldset className="flex min-w-0 flex-col gap-2">
      <legend className="mb-1.5 text-sm font-medium">{t('report.groups')}</legend>
      <p className="text-xs text-muted-foreground">{t('report.groupsHint')}</p>
      {shown.map((group, at) => {
        const name = t('report.level', { number: at + 1 });
        return (
          <div
            key={at} // another field in the same place keeps the focus
            role="group"
            aria-label={name}
            className="flex min-w-0 flex-col gap-2 rounded-md border border-border p-2"
          >
            <ChoiceField
              label={name}
              value={group.col}
              options={fields.filter(
                ({ value }) => value === group.col || free.some((field) => field.value === value),
              )}
              onChange={(col) => change(at, { col })}
            />
            <SwitchField
              label={t('report.subtotal')}
              value={!group.noTotal}
              onChange={(on) => change(at, { noTotal: !on || undefined })}
            />
            <SwitchField
              label={t('report.break')}
              value={group.break ?? false}
              onChange={(on) => change(at, { break: on || undefined })}
            />
            <div className="flex justify-end gap-1">
              <Button
                variant="ghost"
                size="icon"
                disabled={at === 0}
                aria-label={t('report.up', { name })}
                onClick={() => move(at, -1)}
              >
                <ArrowUp aria-hidden className="h-4 w-4" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                disabled={at === shown.length - 1}
                aria-label={t('report.down', { name })}
                onClick={() => move(at, 1)}
              >
                <ArrowDown aria-hidden className="h-4 w-4" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                aria-label={t('report.remove', { name })}
                onClick={() => onChange(shown.filter((_, i) => i !== at))}
              >
                <Trash2 aria-hidden className="h-4 w-4" />
              </Button>
            </div>
          </div>
        );
      })}
      <Button
        variant="outline"
        size="sm"
        className="self-start"
        disabled={!canAdd}
        onClick={() => onChange([...shown, { col: free[0].value }])}
      >
        <Plus aria-hidden className="h-4 w-4" />
        {t('report.addLevel')}
      </Button>
      {!canAdd && shown.length < MOST_LEVELS && (
        <p className="text-xs text-muted-foreground">{t('report.needsField')}</p>
      )}
    </fieldset>
  );
}

function Band({
  name,
  band,
  onChange,
}: {
  name: 'header' | 'footer';
  band: ReportBand | undefined;
  onChange: (band: ReportBand | undefined, side?: string) => void;
}) {
  const { t } = useTranslation('builder');
  const flush = useBuilderStore((s) => s.endCoalesce);
  return (
    <>
      <SwitchField
        label={t(`report.${name}`)}
        hint={t(`report.${name}Hint`)}
        value={band !== undefined}
        onChange={(on) =>
          onChange(
            !on
              ? undefined
              : name === 'header'
                ? { left: '{title}', right: '{date}' }
                : { left: '{organization}', right: '{page} / {pages}' },
          )
        }
      />
      {band !== undefined && (
        <div className="flex flex-col gap-2 rounded-md border border-border p-2">
          <BandTexts band={band} onChange={onChange} onBlur={flush} />
          <p className="text-xs text-muted-foreground">{t('report.words')}</p>
        </div>
      )}
    </>
  );
}

function Cover({
  cover,
  onChange,
}: {
  cover: NonNullable<ReportSettings['cover']>;
  onChange: (cover: NonNullable<ReportSettings['cover']>, field: string) => void;
}) {
  const { t } = useTranslation('builder');
  const flush = useBuilderStore((s) => s.endCoalesce);
  const id = useId();
  return (
    <div className="flex flex-col gap-2 rounded-md border border-border p-2">
      <TextField
        label={t('report.coverTitle')}
        placeholder={t('report.coverTitleAuto')}
        maxLength={200}
        value={cover.title}
        onChange={(title) => onChange({ ...cover, title }, 'title')}
        onBlur={flush}
      />
      <TextField
        label={t('report.coverSubtitle')}
        maxLength={200}
        value={cover.subtitle}
        onChange={(subtitle) => onChange({ ...cover, subtitle }, 'subtitle')}
        onBlur={flush}
      />
      <Label htmlFor={id}>{t('report.coverText')}</Label>
      <textarea
        id={id}
        rows={3}
        className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        maxLength={2000}
        value={cover.text ?? ''}
        onChange={(e) => onChange({ ...cover, text: e.target.value || undefined }, 'text')}
        onBlur={flush}
      />
    </div>
  );
}
