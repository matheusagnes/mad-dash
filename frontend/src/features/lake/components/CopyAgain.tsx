import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { useCurrentOrganization } from '@/features/settings/queries';
import { todayIn } from '@/shared/period/period';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { useSay } from '../lib/say';
import { useRowsIn, useStart } from '../queries';
import type { LakeTable, Period } from '../types';
import { useProblem } from './ErrorBox';

const DATES = ['DATE', 'TIMESTAMP', 'TIMESTAMP WITH TIME ZONE'];
const weekBefore = (day: string) =>
  new Date(Date.parse(day) - 7 * 86_400_000).toISOString().slice(0, 10);

/** Reads all of the rows of a table again, or only the ones of some days. */
export function CopyAgain({ table, onClose }: { table: LakeTable; onClose: () => void }) {
  const { t } = useTranslation('lake');
  const { t: tCommon } = useTranslation('common');
  const say = useSay();
  const problem = useProblem();
  const start = useStart();
  const id = useId();
  const dates = table.columns.filter(
    (column) => column.treatment === '' && !column.gone && DATES.includes(column.type),
  );
  const [some, setSome] = useState(dates.length > 0);
  const today = todayIn(useCurrentOrganization().data?.timezone);
  const [chosen, setChosen] = useState<Partial<Period>>({});
  const period: Period = {
    column: dates[0]?.name ?? '',
    from: weekBefore(today),
    to: today,
    ...chosen,
  };
  const ready = period.from !== '' && period.to !== '' && period.from <= period.to;
  const rows = useRowsIn(table.ulid, period, some && ready);

  return (
    <Dialog open onOpenChange={(open) => !open && !start.isPending && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="break-words pr-8">
            {t('again.title', { table: table.label })}
          </DialogTitle>
          <DialogDescription>{t('again.hint')}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            start.mutate(
              { ulid: table.ulid, ...(some ? { period } : { whole: true }) },
              {
                onSuccess: () => {
                  toast.success(t('again.asked'));
                  onClose();
                },
              },
            );
          }}
        >
          <fieldset className="flex flex-col gap-2 text-sm">
            <legend className="sr-only">{t('again.what')}</legend>
            {[true, false].map((one) => (
              <label key={String(one)} className="flex items-center gap-2">
                <input
                  type="radio"
                  className="h-4 w-4 accent-primary dark:[color-scheme:dark]"
                  name={`${id}-what`}
                  checked={some === one}
                  disabled={one && dates.length === 0}
                  onChange={() => setSome(one)}
                />
                {t(one ? 'again.some' : 'again.all')}
              </label>
            ))}
            {dates.length === 0 && (
              <p className="text-xs text-muted-foreground">{t('again.noDates')}</p>
            )}
          </fieldset>
          {some && (
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="flex flex-col gap-2 sm:col-span-2">
                <Label htmlFor={`${id}-column`}>{t('again.column')}</Label>
                <NativeSelect
                  id={`${id}-column`}
                  value={period.column}
                  onChange={(event) => setChosen({ ...chosen, column: event.target.value })}
                >
                  {dates.map(({ name }) => (
                    <option key={name} value={name}>
                      {name}
                    </option>
                  ))}
                </NativeSelect>
              </div>
              {(['from', 'to'] as const).map((end) => (
                <div key={end} className="flex flex-col gap-2">
                  <Label htmlFor={`${id}-${end}`}>{t(`again.${end}`)}</Label>
                  <Input
                    id={`${id}-${end}`}
                    type="date"
                    className="dark:[color-scheme:dark]"
                    required
                    min={end === 'to' ? period.from : undefined}
                    max={end === 'from' ? period.to : undefined}
                    value={period[end]}
                    onChange={(event) => setChosen({ ...chosen, [end]: event.target.value })}
                  />
                </div>
              ))}
            </div>
          )}
          <p role="status" className="text-xs text-muted-foreground">
            {some
              ? rows.isSuccess && ready && t('again.rows', { rows: say.rows(rows.data.rows) })
              : t('again.allSays', { rows: say.rows(table.rows) })}
          </p>
          {(start.isError || (some && ready && rows.isError)) && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {problem(start.error ?? rows.error)}
            </p>
          )}
          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" disabled={start.isPending} onClick={onClose}>
              {tCommon('cancel')}
            </Button>
            <Button type="submit" disabled={start.isPending || (some && !ready)}>
              {t('again.go')}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
