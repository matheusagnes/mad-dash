import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import type { SchemaTable } from '@/features/datasources/types';
import { Checkbox } from '@/shared/ui/checkbox';
import { Label } from '@/shared/ui/label';
import { useSay } from '../lib/say';
import {
  changedOf,
  hasIndex,
  keyOf,
  marksOf,
  onlySaysNew,
  saysWhenChanged,
  type Draft,
} from '../lib/draft';
import { KeyFields } from './KeyFields';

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
  const say = useSay();
  const marks = marksOf(draft);
  const chosen = changedOf(draft);
  const why = keyOf(draft).length === 0 ? 'noKey' : 'noDate';

  return (
    <div className="flex flex-col gap-2">
      {draft.keyChoices.length > 0 && (
        <KeyFields id={`${id}-key`} draft={draft} onChange={onChange} />
      )}
      <div className="flex items-center gap-2">
        <Checkbox
          id={`${id}-only`}
          checked={chosen !== null}
          disabled={marks.length === 0}
          aria-describedby={`${id}-mode`}
          onCheckedChange={(checked) =>
            onChange({
              ...draft,
              mode: checked === true ? 'changed' : 'whole',
              changedColumn: marks.find(saysWhenChanged) ?? marks[0] ?? '',
            })
          }
        />
        <Label htmlFor={`${id}-only`}>{t('mode.only')}</Label>
      </div>
      {chosen && (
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
        {chosen ? t('mode.deleted') : t(marks.length === 0 ? `mode.${why}` : 'mode.whole')}
      </p>
      {chosen && onlySaysNew(draft, chosen) && (
        <p className="text-xs text-amber-700 dark:text-amber-400">{t('mode.created')}</p>
      )}
      {chosen && table && draft.keyChoices.length === 0 && !hasIndex(table, chosen) && (
        <p className="text-xs text-amber-700 dark:text-amber-400">
          {t('mode.noIndex', { column: chosen })}
        </p>
      )}
      {draft.charge && (
        <p className="text-xs text-muted-foreground">
          {t('charge.reads', { size: say.size(draft.charge.bytes) })}
        </p>
      )}
    </div>
  );
}
