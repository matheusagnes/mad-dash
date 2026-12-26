/** The button or the table that writes in a database, and what the filters say to it. */
import { useId, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { useWriteTargets } from '@/features/writes/queries';
import { studioWriter } from '@/features/writes/api';
import { errorText } from '@/lib/error-text';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button } from '@/shared/ui/button';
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
import { MAX_TEXT_LENGTH, MAX_TEXT_TITLE } from '../lib/layout';
import type { DashboardFilterDef, TextItem } from '../types';

export type WriteFields = Pick<TextItem, 'title' | 'text' | 'write' | 'limits'>;

interface Props {
  variant: 'action' | 'records';
  item?: TextItem;
  filters: DashboardFilterDef[];
  onSave: (fields: WriteFields) => void;
  onClose: () => void;
}

const selectCls =
  'h-9 w-full rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

export function WriteCardDialog({ variant, item, filters, onSave, onClose }: Props) {
  const { t } = useTranslation('writing');
  const id = useId();
  const client = useQueryClient();
  const targets = useWriteTargets();
  const [write, setWrite] = useState(item?.write ?? '');
  const [title, setTitle] = useState(item?.title ?? '');
  const [text, setText] = useState(item?.text ?? '');
  const [limits, setLimits] = useState<Record<string, string>>(item?.limits ?? {});
  const chosen = useQuery({
    queryKey: ['writes', 'target', write],
    queryFn: () => studioWriter(client).target(write),
    enabled: write !== '',
  });
  const choices = (targets.data ?? []).filter(
    ({ kind }) => variant === 'action' || kind === 'table',
  );
  const canSave = write !== '' && (variant === 'records' || title.trim() !== '');

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!canSave) return;
    onSave({
      title: title.trim(),
      text: text.trim(),
      write,
      limits: Object.fromEntries(Object.entries(limits).filter(([, column]) => column !== '')),
    });
    onClose();
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <form className="flex flex-col gap-4" onSubmit={submit}>
          <DialogHeader>
            <DialogTitle>{t(`card.${variant}`)}</DialogTitle>
            <DialogDescription>{t('card.hint')}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-write`}>{t('card.target')}</Label>
            <select
              id={`${id}-write`}
              className={selectCls}
              value={write}
              onChange={(event) => {
                setWrite(event.target.value);
                setLimits({});
                const found = choices.find(({ ulid }) => ulid === event.target.value);
                if (found && title === '') setTitle(found.name);
              }}
            >
              <option value="">{t(targets.isPending ? 'common:loading' : 'card.pick')}</option>
              {choices.map((target) => (
                <option key={target.ulid} value={target.ulid}>
                  {target.name}
                </option>
              ))}
              {write !== '' && targets.isSuccess && !choices.some(({ ulid }) => ulid === write) && (
                <option value={write}>{t('card.unknown')}</option>
              )}
            </select>
            {targets.isError && (
              <p role="alert" className="text-sm text-destructive">
                {errorText(targets.error)}
              </p>
            )}
            {targets.isSuccess && choices.length === 0 && (
              <p className="text-xs text-muted-foreground">{t('card.none')}</p>
            )}
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-title`}>
              {t(variant === 'action' ? 'card.button' : 'card.title')}
            </Label>
            <Input
              id={`${id}-title`}
              value={title}
              maxLength={MAX_TEXT_TITLE}
              onChange={(event) => setTitle(event.target.value)}
            />
          </div>
          {variant === 'action' && (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={`${id}-text`}>{t('card.text')}</Label>
              <Input
                id={`${id}-text`}
                value={text}
                maxLength={MAX_TEXT_LENGTH}
                onChange={(event) => setText(event.target.value)}
              />
            </div>
          )}
          {filters.length > 0 && chosen.isSuccess && (
            <fieldset className="flex flex-col gap-2">
              <legend className="mb-1 text-sm font-medium">{t('card.limits')}</legend>
              <p className="text-xs text-muted-foreground">{t('card.limitsHint')}</p>
              {filters.map((filter) => (
                <div key={filter.key} className="grid items-center gap-2 sm:grid-cols-2">
                  <Label htmlFor={`${id}-limit-${filter.key}`}>{filter.label}</Label>
                  <select
                    id={`${id}-limit-${filter.key}`}
                    className={selectCls}
                    value={limits[filter.key] ?? ''}
                    onChange={(event) => setLimits({ ...limits, [filter.key]: event.target.value })}
                  >
                    <option value="">{t('card.noLimit')}</option>
                    {chosen.data.fields.map((field) => (
                      <option key={field.name} value={field.name}>
                        {field.label}
                      </option>
                    ))}
                  </select>
                </div>
              ))}
            </fieldset>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" disabled={!canSave}>
              {t('common:save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
