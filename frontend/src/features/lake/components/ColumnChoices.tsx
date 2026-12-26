import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { Badge } from '@/shared/ui/badge';
import { Label } from '@/shared/ui/label';
import { treatmentOf, treatmentsFor, type Draft } from '../lib/draft';
import type { LakeColumn, Personal, Treatment } from '../types';

const PERSONAL: Personal[] = [
  'document',
  'card',
  'email',
  'phone',
  'address',
  'birth',
  'health',
  'secret',
];

/** What to do with each column. The ones that say something about a person come first. */
export function ColumnChoices({
  id,
  draft,
  isAdmin,
  onChange,
}: {
  id: string;
  draft: Draft;
  isAdmin: boolean;
  onChange: (draft: Draft) => void;
}) {
  const { t } = useTranslation('lake');
  const change = (name: string, edited: Partial<LakeColumn>) =>
    onChange({
      ...draft,
      columns: draft.columns.map((column) =>
        column.name === name ? { ...column, ...edited } : column,
      ),
    });
  const looked = (column: LakeColumn) => column.personal !== '' || draft.notes[column.name];
  const columns = [
    ...draft.columns.filter(looked),
    ...draft.columns.filter((column) => !looked(column)),
  ];

  return (
    <div className="flex flex-col gap-3">
      <p className="text-xs text-muted-foreground">{t('columns.hint')}</p>
      <ul className="flex flex-col divide-y divide-border rounded-md border border-border">
        {columns.map((column) => {
          const treatment = treatmentOf(column);
          const allowed = column.gone
            ? [treatment, 'leave_out' as const]
            : treatmentsFor(column.personal, isAdmin);
          const notes = draft.notes[column.name] ?? [];
          const key = `${id}-${column.name}`;
          return (
            <li key={column.name} className="flex flex-col gap-2 p-3">
              <div className="flex flex-wrap items-center gap-2">
                <span id={`${key}-name`} className="min-w-0 break-all text-sm font-medium">
                  {column.name}
                </span>
                {column.personal !== '' && (
                  <Badge variant="outline" className="text-amber-700 dark:text-amber-400">
                    {t('columns.personalBadge')}
                  </Badge>
                )}
                {draft.key.includes(column.name) && (
                  <Badge variant="secondary">{t('columns.key')}</Badge>
                )}
                {column.gone && <Badge variant="outline">{t('columns.gone')}</Badge>}
              </div>
              <div className="grid gap-2 sm:grid-cols-2">
                <div className="flex flex-col gap-1">
                  <Label htmlFor={`${key}-what`} className="text-xs text-muted-foreground">
                    {t('columns.treatment')}
                  </Label>
                  <NativeSelect
                    id={`${key}-what`}
                    aria-describedby={`${key}-name ${key}-says`}
                    value={treatment}
                    onChange={(event) => {
                      const chosen = event.target.value as Treatment;
                      change(column.name, { treatment: chosen === 'keep' ? '' : chosen });
                    }}
                  >
                    {(['keep', 'mask', 'code', 'leave_out'] as const).map((one) => (
                      <option
                        key={one}
                        value={one}
                        disabled={!allowed.includes(one) && one !== treatment}
                      >
                        {t(`treatments.${one}`)}
                      </option>
                    ))}
                  </NativeSelect>
                </div>
                <div className="flex flex-col gap-1">
                  <Label htmlFor={`${key}-who`} className="text-xs text-muted-foreground">
                    {t('columns.personal')}
                  </Label>
                  <NativeSelect
                    id={`${key}-who`}
                    aria-describedby={`${key}-name`}
                    disabled={column.gone}
                    value={column.personal}
                    onChange={(event) => {
                      const personal = event.target.value as Personal | '';
                      const may = treatmentsFor(personal, isAdmin).includes(treatment);
                      change(
                        column.name,
                        may ? { personal } : { personal, treatment: 'leave_out' },
                      );
                    }}
                  >
                    <option value="">{t('personal.none')}</option>
                    {PERSONAL.map((one) => (
                      <option key={one} value={one}>
                        {t(`personal.${one}`)}
                      </option>
                    ))}
                  </NativeSelect>
                </div>
              </div>
              <p id={`${key}-says`} className="text-xs text-muted-foreground">
                {t(`treatmentHints.${treatment}`)}
                {column.personal !== '' && !isAdmin && ` ${t('columns.askAdmin')}`}
              </p>
              {notes.map((note) => (
                <p key={note} className="text-xs text-amber-700 dark:text-amber-400">
                  {t(`notes.${note}`)}
                </p>
              ))}
            </li>
          );
        })}
      </ul>
      {draft.left.length > 0 && (
        <p className="text-xs text-muted-foreground">
          {t('columns.left', { columns: draft.left.join(', ') })}
        </p>
      )}
    </div>
  );
}
