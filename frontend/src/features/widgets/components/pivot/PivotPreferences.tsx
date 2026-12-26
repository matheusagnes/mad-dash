import { ReaderNotesFields } from '../prefs/ReaderNotesFields';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Switch } from '@/shared/ui/switch';
import { useBuilderStore } from '../../builder-store';
import { useShownColumns } from '../../lib/shown-columns';
import type { PivotOptions, ResultColumn } from '../../types';
import { ConditionsEditor } from '../prefs/ConditionsEditor';
import { ColumnFormats } from '../prefs/FormatFields';

const OPTIONS: Array<keyof PivotOptions> = ['rowSubtotals', 'rowTotals', 'colTotals', 'grandTotal'];
export function PivotPreferences({ columns = [] }: { columns?: ResultColumn[] }) {
  const { t } = useTranslation('builder');
  const id = useId();
  const options = useBuilderStore((s) => s.draft.pivot.options);
  const rowCount = useBuilderStore((s) => s.draft.pivot.rows.length);
  const shown = useShownColumns(columns);
  return (
    <section aria-labelledby={`${id}-title`} className="flex flex-col gap-4">
      <div>
        <h2 id={`${id}-title`} className="text-sm font-semibold">
          {t('pivot.preferences.title')}
        </h2>
        <p className="mt-1 text-xs text-muted-foreground">{t('pivot.preferences.description')}</p>
      </div>
      <ReaderNotesFields />
      <ColumnFormats columns={shown} least={1} />
      <ConditionsEditor columns={shown} hasCells />
      {OPTIONS.map((option) => (
        <div
          key={option}
          className="flex items-start justify-between gap-3 border-b border-border pb-3"
        >
          <div>
            <label htmlFor={`${id}-${option}`} className="text-sm font-medium">
              {t(`pivot.options.${option}`)}
            </label>
            <p id={`${id}-${option}-hint`} className="mt-1 text-xs text-muted-foreground">
              {t(`pivot.preferences.${option}`)}
            </p>
            {option === 'rowSubtotals' && rowCount < 2 && (
              <p className="mt-1 text-xs text-muted-foreground">
                {t('pivot.preferences.subtotalsNeedRows')}
              </p>
            )}
          </div>
          <Switch
            id={`${id}-${option}`}
            checked={options[option]}
            aria-describedby={`${id}-${option}-hint`}
            onCheckedChange={(value) => useBuilderStore.getState().setPivotOption(option, value)}
          />
        </div>
      ))}
    </section>
  );
}
