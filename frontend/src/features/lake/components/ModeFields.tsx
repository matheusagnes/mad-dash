import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import type { SchemaTable } from '@/features/datasources/types';
import { Checkbox } from '@/shared/ui/checkbox';
import { Label } from '@/shared/ui/label';
import {
  hasIndex,
  keyOf,
  marksOf,
  saysWhenChanged,
  saysWhenCreated,
  type Draft,
} from '../lib/draft';

/** Everything each time, or only what changed. */
export function ModeFields({
  id,
  draft,
  table,
  onChange,
}: {
  id: string;
  draft: Draft;
  table: SchemaTable | undefined;
  onChange: (draft: Draft) => void;
}) {
  const { t } = useTranslation('lake');
  const marks = marksOf(draft);
  const only = draft.mode === 'changed' && marks.length > 0;
  const chosen = marks.includes(draft.changedColumn) ? draft.changedColumn : (marks[0] ?? '');
  const why = keyOf(draft).length === 0 ? 'noKey' : 'noDate';

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center gap-2">
        <Checkbox
          id={`${id}-only`}
          checked={only}
          disabled={marks.length === 0}
          aria-describedby={`${id}-mode`}
          onCheckedChange={(checked) =>
            onChange({ ...draft, mode: checked === true ? 'changed' : 'whole' })
          }
        />
        <Label htmlFor={`${id}-only`}>{t('mode.only')}</Label>
      </div>
      {only && (
        <div className="flex max-w-xs flex-col gap-1.5">
          <Label htmlFor={`${id}-column`}>{t('mode.column')}</Label>
          <NativeSelect
            id={`${id}-column`}
            value={chosen}
            onChange={(event) => onChange({ ...draft, changedColumn: event.target.value })}
          >
            {marks.map((mark) => (
              <option key={mark} value={mark}>
                {mark}
              </option>
            ))}
          </NativeSelect>
        </div>
      )}
      <p id={`${id}-mode`} className="text-xs text-muted-foreground">
        {only ? t('mode.deleted') : t(marks.length === 0 ? `mode.${why}` : 'mode.whole')}
      </p>
      {only && saysWhenCreated(chosen) && !saysWhenChanged(chosen) && (
        <p className="text-xs text-amber-700 dark:text-amber-400">{t('mode.created')}</p>
      )}
      {only && table && !hasIndex(table, chosen) && (
        <p className="text-xs text-amber-700 dark:text-amber-400">
          {t('mode.noIndex', { column: chosen })}
        </p>
      )}
    </div>
  );
}
