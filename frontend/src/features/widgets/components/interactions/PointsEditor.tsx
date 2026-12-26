// The menu of a number: what it lists and breaks down by, and what of it is for people
// without an account.
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Checkbox } from '@/shared/ui/checkbox';
import { Label } from '@/shared/ui/label';
import { useBuilderStore } from '../../builder-store';
import type { CatalogItem } from '../../lib/model-fields';
import { OPENINGS, type PointsConfig } from '../../types';
import { FieldList } from './FieldList';

export function PointsEditor({ catalog }: { catalog: CatalogItem[] }) {
  const { t } = useTranslation('builder');
  const id = useId();
  const points = useBuilderStore((s) => s.draft.display.points) ?? {};
  const setPoints = useBuilderStore((s) => s.setPoints);
  const outside = points.outside ?? [];
  const patch = (partial: Partial<PointsConfig>) => {
    const next = { ...points, ...partial };
    for (const key of ['records', 'by', 'outside'] as const)
      if (!next[key]?.length) delete next[key];
    setPoints(Object.keys(next).length > 0 ? next : undefined);
  };
  /** A visitor gets only what is written here, and nothing that was guessed. */
  const isMissing = (opening: string) =>
    (opening === 'records' && !points.records?.length) || (opening === 'by' && !points.by?.length);

  return (
    <div className="flex flex-col gap-3 border-t pt-3">
      <p className="text-[11px] text-muted-foreground">{t('interactions.pointsHint')}</p>
      <FieldList
        label={t('interactions.byTitle')}
        hint={t('interactions.byHint')}
        catalog={catalog}
        value={points.by ?? []}
        onChange={(by) => patch({ by })}
        grouped
      />
      <FieldList
        label={t('interactions.recordsTitle')}
        hint={t('interactions.recordsHint')}
        catalog={catalog}
        value={(points.records ?? []).map((field) => ({ field }))}
        onChange={(records) => patch({ records: records.map(({ field }) => field) })}
      />
      <div className="flex flex-col gap-1.5" role="group" aria-labelledby={id}>
        <Label id={id}>{t('interactions.outsideTitle')}</Label>
        <p className="text-[11px] text-muted-foreground">{t('interactions.outsideHint')}</p>
        {OPENINGS.map((opening) => (
          <div key={opening} className="flex items-start gap-2 text-xs">
            <Checkbox
              id={`${id}-${opening}`}
              checked={outside.includes(opening)}
              onCheckedChange={(on) =>
                patch({
                  outside: OPENINGS.filter((one) =>
                    one === opening ? on === true : outside.includes(one),
                  ),
                })
              }
            />
            <label htmlFor={`${id}-${opening}`}>
              {t(`interactions.opens.${opening}`)}
              {outside.includes(opening) && isMissing(opening) && (
                <span className="block text-destructive">{t('interactions.chooseFirst')}</span>
              )}
            </label>
          </div>
        ))}
      </div>
    </div>
  );
}
