/** Which map a card shows, and the form that sends one of the organization. */
import { Pencil, Plus } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import { BRAZIL_STATES } from '@/shared/blocks/brazil-states';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import {
  propertiesOf,
  type RegionMap,
  useCreateRegion,
  useDeleteRegion,
  useRegions,
  useRenameRegion,
} from '../../regions';
import { ChoiceField, TextField } from './fields';

const MOST_BYTES = 5 * 1024 * 1024;
const STATES = Object.keys(BRAZIL_STATES).sort();
const CELLS = [15, 25, 40, 60];

export function RegionField({
  isPoints,
  region = '',
  cells,
  onChange,
}: {
  isPoints: boolean;
  region?: string;
  cells?: number;
  onChange: (change: { region?: string; cells?: number }) => void;
}) {
  const { t } = useTranslation('builder');
  const id = useId();
  const query = useRegions();
  const [open, setOpen] = useState<'new' | 'edit' | null>(null);
  const all = query.data ?? [];
  const chosen = all.find(({ ulid }) => ulid === region);
  const isGone = region.length === 26 && query.isSuccess && !chosen;
  const hint = isPoints
    ? 'region.pointsHint'
    : region === ''
      ? 'region.stateHint'
      : region === 'world'
        ? 'region.worldHint'
        : region.endsWith('-micro')
          ? 'region.microHint'
          : region.length === 2
            ? 'region.cityHint'
            : 'region.ownHint';

  return (
    <div className="flex min-w-0 flex-col gap-2">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={id}>{t('region.title')}</Label>
        <NativeSelect
          id={id}
          className="w-full"
          aria-describedby={`${id}-hint`}
          value={region}
          onChange={(event) => onChange({ region: event.target.value || undefined })}
        >
          <option value="">{t(isPoints ? 'region.auto' : 'region.states')}</option>
          <option value="world">{t('region.world')}</option>
          <option value="BR-micro">{t('region.allMicro')}</option>
          {(all.length > 0 || isGone) && (
            <optgroup label={t('region.own')}>
              {all.map(({ ulid, name }) => (
                <option key={ulid} value={ulid}>
                  {name}
                </option>
              ))}
              {isGone && <option value={region}>{t('region.gone')}</option>}
            </optgroup>
          )}
          <optgroup label={t('region.citiesGroup')}>
            {STATES.map((uf) => (
              <option key={uf} value={uf}>
                {t('region.cities', { uf })}
              </option>
            ))}
          </optgroup>
          <optgroup label={t('region.microGroup')}>
            {STATES.map((uf) => (
              <option key={uf} value={`${uf}-micro`}>
                {t('region.micro', { uf })}
              </option>
            ))}
          </optgroup>
        </NativeSelect>
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {t(hint)}
        </p>
      </div>
      {query.isError && (
        <p role="alert" className="text-xs text-destructive">
          {t('region.failed')}{' '}
          <button type="button" className="underline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </button>
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" size="sm" onClick={() => setOpen('new')}>
          <Plus aria-hidden className="h-4 w-4" />
          {t('region.new')}
        </Button>
        {chosen && (
          <Button type="button" variant="outline" size="sm" onClick={() => setOpen('edit')}>
            <Pencil aria-hidden className="h-4 w-4" />
            {t('region.edit')}
          </Button>
        )}
      </div>
      {isPoints && (
        <ChoiceField
          label={t('region.cells')}
          hint={t('region.cellsHint')}
          value={String(cells ?? '')}
          onChange={(value) => onChange({ cells: value ? Number(value) : undefined })}
          options={[
            { value: '', label: t('region.pins') },
            ...[...new Set([...CELLS, ...(cells ? [cells] : [])])]
              .sort((a, b) => a - b)
              .map((n) => ({ value: String(n), label: t('region.across', { count: n }) })),
          ]}
        />
      )}
      <Dialog open={open !== null} onOpenChange={(isOpen) => !isOpen && setOpen(null)}>
        <DialogContent className="max-h-[90vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{t(open === 'edit' ? 'region.edit' : 'region.new')}</DialogTitle>
            <DialogDescription>
              {t(open === 'edit' ? 'region.editHint' : 'region.newHint')}
            </DialogDescription>
          </DialogHeader>
          {open === 'new' && (
            <NewRegion
              onCancel={() => setOpen(null)}
              onSaved={({ ulid }) => {
                onChange({ region: ulid });
                setOpen(null);
              }}
            />
          )}
          {open === 'edit' && chosen && (
            <EditRegion
              map={chosen}
              onCancel={() => setOpen(null)}
              onDone={(isDeleted) => {
                if (isDeleted) onChange({ region: undefined });
                setOpen(null);
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}

const REASONS = ['type', 'count', 'name', 'shape', 'projection', 'size'];

function useProblem(failed: Error | null): string | null {
  const { t } = useTranslation('builder');
  const { t: tErrors } = useTranslation('errors');
  if (!failed) return null;
  if (!(failed instanceof ApiError)) return tErrors('http.unexpected');
  const details = failed.details ?? {};
  if (details.name !== undefined) return t('region.taken');
  if (typeof details.reason === 'string' && REASONS.includes(details.reason))
    return t(`region.wrong.${details.reason}`);
  if (details.max !== undefined) return t('region.wrong.tooMany', { count: Number(details.max) });
  return errorText(failed);
}

function NewRegion({
  onSaved,
  onCancel,
}: {
  onSaved: (saved: RegionMap) => void;
  onCancel: () => void;
}) {
  const { t } = useTranslation('builder');
  const id = useId();
  const create = useCreateRegion();
  const problem = useProblem(create.error);
  const [name, setName] = useState<string>();
  const [sent, setSent] = useState<{
    file: string;
    properties: Array<{ name: string; example: string }>;
  } | null>(null);
  const [property, setProperty] = useState('');
  const [wrong, setWrong] = useState<string | null>(null);

  const choose = async (file: File | undefined) => {
    if (!file) return;
    setSent(null);
    setWrong(null);
    create.reset();
    if (file.size > MOST_BYTES) return setWrong('size');
    const content = await file.text().catch(() => '');
    const properties = propertiesOf(content);
    if (!properties) return setWrong('type');
    if (properties.length === 0) return setWrong('name');
    setSent({ file: content, properties });
    setProperty(properties[0]!.name);
    setName((now) => now || file.name.replace(/\.[^.]*$/, '').slice(0, 80));
  };
  const shown = wrong ? t(`region.wrong.${wrong}`) : problem;

  return (
    <form
      className="flex min-w-0 flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        event.stopPropagation();
        if (sent)
          create.mutate(
            { name: (name ?? '').trim(), property, file: sent.file },
            { onSuccess: onSaved },
          );
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-file`}>{t('region.file')}</Label>
        <input
          id={`${id}-file`}
          type="file"
          accept=".geojson,.json,application/geo+json,application/json"
          className="w-full text-sm"
          aria-describedby={`${id}-help`}
          onChange={(event) => void choose(event.target.files?.[0])}
        />
        <p id={`${id}-help`} className="text-xs text-muted-foreground">
          {t('region.fileHint')}
        </p>
      </div>
      {sent && (
        <>
          <ChoiceField
            label={t('region.property')}
            hint={t('region.propertyHint')}
            value={property}
            onChange={setProperty}
            options={sent.properties.map((one) => ({
              value: one.name,
              label: `${one.name} (${one.example})`,
            }))}
          />
          <TextField label={t('region.name')} maxLength={80} value={name} onChange={setName} />
        </>
      )}
      {shown && (
        <p role="alert" className="text-sm text-destructive">
          {shown}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onCancel}>
          {t('common:cancel')}
        </Button>
        <Button type="submit" disabled={!sent || !name?.trim() || create.isPending}>
          {t(create.isPending ? 'region.sending' : 'region.send')}
        </Button>
      </DialogFooter>
    </form>
  );
}

function EditRegion({
  map,
  onDone,
  onCancel,
}: {
  map: RegionMap;
  onDone: (isDeleted: boolean) => void;
  onCancel: () => void;
}) {
  const { t } = useTranslation('builder');
  const rename = useRenameRegion();
  const remove = useDeleteRegion();
  const problem = useProblem(rename.error ?? remove.error);
  const [name, setName] = useState<string | undefined>(map.name);
  const isBusy = rename.isPending || remove.isPending;

  return (
    <form
      className="flex min-w-0 flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        event.stopPropagation();
        rename.mutate(
          { ulid: map.ulid, name: (name ?? '').trim() },
          { onSuccess: () => onDone(false) },
        );
      }}
    >
      <TextField label={t('region.name')} maxLength={80} value={name} onChange={setName} />
      <p className="text-sm text-muted-foreground">{t('region.places', { count: map.places })}</p>
      {problem && (
        <p role="alert" className="text-sm text-destructive">
          {problem}
        </p>
      )}
      <DialogFooter>
        <Button
          type="button"
          variant="ghost"
          className="text-destructive sm:mr-auto"
          disabled={isBusy}
          onClick={() =>
            remove.mutate(map.ulid, {
              onSuccess: () => {
                toast.success(t('region.deleted', { name: map.name }));
                onDone(true);
              },
            })
          }
        >
          {t('common:delete')}
        </Button>
        <Button type="button" variant="ghost" onClick={onCancel}>
          {t('common:cancel')}
        </Button>
        <Button type="submit" disabled={!name?.trim() || isBusy}>
          {t('common:save')}
        </Button>
      </DialogFooter>
    </form>
  );
}
