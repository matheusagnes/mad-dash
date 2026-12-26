// What a click on one column of a table does, in place of the click of the card.
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Label } from '@/shared/ui/label';
import type { CatalogItem } from '../../lib/model-fields';
import type { DrillConfig, DrillEmitEntry } from '../../types';
import { DashboardTarget, UrlTarget } from './targets';

const MODES = ['filter', 'dashboard', 'url'] as const;

export function ColumnClicks({
  catalog,
  columns,
  emit,
  drill,
  onChange,
}: {
  catalog: CatalogItem[];
  columns: string[];
  /** The values of a row that a click takes with it. */
  emit: DrillEmitEntry[];
  drill: DrillConfig | undefined;
  onChange: (next: DrillConfig | undefined, coalesce?: string) => void;
}) {
  const { t } = useTranslation('builder');
  const id = useId();
  const chosen = drill?.columns ?? {};

  const put = (name: string, next: DrillConfig | undefined, coalesce?: string) => {
    const all = { ...chosen };
    if (next) all[name] = next;
    else delete all[name];
    const isEmpty = Object.keys(all).length === 0;
    const isOff = !drill?.enabled || drill.mode === 'none';
    if (isEmpty && isOff) return onChange(undefined);
    const base: DrillConfig = isOff ? { enabled: true, mode: 'none' } : { ...drill };
    onChange(isEmpty ? { ...base, columns: undefined } : { ...base, columns: all }, coalesce);
  };

  return (
    <div className="flex flex-col gap-1.5 border-t pt-3" role="group" aria-labelledby={id}>
      <Label id={id}>{t('interactions.columnsTitle')}</Label>
      <p className="text-[11px] text-muted-foreground">{t('interactions.columnsHint')}</p>
      {columns.map((name) => {
        const click = chosen[name];
        const label = catalog.find((item) => item.name === name)?.label ?? name;
        const patch = (partial: Partial<DrillConfig>, coalesce?: string) =>
          put(name, { ...click, ...partial, enabled: true }, `${name}.${coalesce}`);
        const keys = emit.map((one) => one.from);
        return (
          <div key={name} className="flex flex-col gap-2 rounded-md border p-2">
            <div className="flex items-center gap-2 text-xs">
              <span className="min-w-0 flex-1 truncate font-medium">{label}</span>
              <select
                aria-label={t('interactions.clickOn', { column: label })}
                className="h-7 rounded border bg-background px-1"
                value={click?.mode ?? ''}
                onChange={(event) => {
                  const mode = MODES.find((one) => one === event.target.value);
                  put(name, mode && { enabled: true, emit, target: click?.target, mode });
                }}
              >
                <option value="">{t('interactions.asTheCard')}</option>
                {MODES.map((mode) => (
                  <option key={mode} value={mode}>
                    {t(`interactions.${mode}`)}
                  </option>
                ))}
              </select>
            </div>
            {click?.mode === 'dashboard' && (
              <DashboardTarget drill={click} emitKeys={keys} onPatch={patch} />
            )}
            {click?.mode === 'url' && <UrlTarget drill={click} emitKeys={keys} onPatch={patch} />}
          </div>
        );
      })}
    </div>
  );
}
