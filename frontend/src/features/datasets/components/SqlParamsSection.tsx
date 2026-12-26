/**
 * Declares the sql-mode definition's params. `:placeholders` are auto-
 * detected from the SQL client-side (widgets' sql-params mirrors the backend
 * walker rule for rule), so the declared-set ⊂⊃ used-set mismatch shows
 * inline BEFORE save; server 422 details.missing/undeclared (from save or
 * probe) map onto the same chips/rows. Param name is read-only — it IS the
 * placeholder; only type/default/required are editable.
 */
import { Plus, TriangleAlert, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { OrganizationPeriodPicker } from '@/features/settings/components/OrganizationPeriodPicker';
import {
  extractPlaceholders,
  paramDiff,
  paramNames,
  suggestedParams,
} from '@/features/widgets/lib/sql-params';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Switch } from '@/shared/ui/switch';
import { useModelStore } from '../model-store';
import { DATASET_PARAM_TYPES, type DatasetParamType } from '../types';
import { NativeSelect } from './NativeSelect';

export interface ParamsServerError {
  missing: string[];
  undeclared: string[];
}

export function SqlParamsSection({
  engine,
  serverError,
}: {
  engine: string | null;
  serverError: ParamsServerError | null;
}) {
  const { t } = useTranslation('models');
  const sql = useModelStore((state) => state.definition.sql);
  const params = useModelStore((state) => state.definition.params);
  const declareParam = useModelStore((state) => state.declareParam);
  const updateParam = useModelStore((state) => state.updateParam);
  const removeParam = useModelStore((state) => state.removeParam);
  const endCoalesce = useModelStore((state) => state.endCoalesce);

  const placeholders = extractPlaceholders(sql, engine);
  const diff = paramDiff(placeholders, params);
  const undeclared = [...new Set([...diff.undeclared, ...(serverError?.undeclared ?? [])])];
  const missing = new Set([...diff.missing, ...(serverError?.missing ?? [])]);

  return (
    <div className="flex flex-col gap-3">
      {undeclared.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <p className="text-xs text-muted-foreground">{t('params.detected')}</p>
          <div className="flex flex-wrap gap-1.5">
            {suggestedParams(undeclared).map(({ name, type }) => (
              <button
                key={name}
                type="button"
                onClick={() => declareParam(name, type)}
                className="flex items-center gap-1 rounded-full border border-amber-500/50 bg-amber-500/10 px-2.5 py-0.5 font-mono text-xs hover:border-amber-500"
              >
                <Plus aria-hidden className="h-3 w-3" />:{name}
              </button>
            ))}
          </div>
        </div>
      )}

      {params.length === 0 && undeclared.length === 0 && (
        <p className="text-xs text-muted-foreground">{t('params.empty')}</p>
      )}

      {params.map((param) => {
        const unused = [param.name, ...paramNames(param)].some((name) => missing.has(name));
        return (
          <div
            key={param.name}
            className={cn(
              'flex flex-col gap-2 rounded-md border border-border p-2',
              unused && 'border-destructive/60',
            )}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="font-mono text-xs font-semibold">:{param.name}</span>
              <Button
                variant="ghost"
                size="icon"
                className="h-6 w-6"
                aria-label={t('params.remove', { name: param.name })}
                onClick={() => removeParam(param.name)}
              >
                <X aria-hidden className="h-3.5 w-3.5" />
              </Button>
            </div>
            {unused && (
              <p role="alert" className="flex items-center gap-1 text-xs text-destructive">
                <TriangleAlert aria-hidden className="h-3 w-3" />
                {t('params.unused')}
              </p>
            )}
            <NativeSelect
              value={param.type}
              aria-label={t('params.typeFor', { name: param.name })}
              onChange={(event) =>
                updateParam(param.name, {
                  type: event.target.value as DatasetParamType,
                  default: undefined,
                })
              }
            >
              {DATASET_PARAM_TYPES.map((type) => (
                <option key={type} value={type}>
                  {t(`params.types.${type}`)}
                </option>
              ))}
            </NativeSelect>
            {param.type === 'date' || param.type === 'date_range' ? (
              <OrganizationPeriodPicker
                label={t('params.defaultFor', { name: param.name })}
                value={
                  param.default === null || param.default === undefined ? '' : String(param.default)
                }
                single={param.type === 'date'}
                onChange={(value) =>
                  updateParam(param.name, { default: value === '' ? undefined : value })
                }
              />
            ) : (
              <Input
                value={
                  param.default === null || param.default === undefined ? '' : String(param.default)
                }
                aria-label={t('params.defaultFor', { name: param.name })}
                placeholder={t('params.defaultPlaceholder')}
                onChange={(event) =>
                  updateParam(
                    param.name,
                    { default: event.target.value === '' ? undefined : event.target.value },
                    { coalesce: `param.default.${param.name}` },
                  )
                }
                onBlur={endCoalesce}
              />
            )}
            {param.type === 'date_range' && (
              <p className="font-mono text-[11px] text-muted-foreground">
                {paramNames(param)
                  .map((name) => `:${name}`)
                  .join('  ')}
              </p>
            )}
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs text-muted-foreground">{t('params.required')}</span>
              <Switch
                checked={param.required === true}
                aria-label={t('params.requiredFor', { name: param.name })}
                onCheckedChange={(required) => updateParam(param.name, { required })}
              />
            </div>
          </div>
        );
      })}

      <p className="text-[11px] leading-snug text-muted-foreground">{t('params.hint')}</p>
    </div>
  );
}
