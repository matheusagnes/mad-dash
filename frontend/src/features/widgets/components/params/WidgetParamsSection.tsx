/**
 * WidgetParamsSection — declares spec.params. Placeholders are auto-detected
 * from the SQL client-side (lib/sql-params mirrors the backend walker), so
 * the declared-set ⊂⊃ used-set mismatch shows inline BEFORE save; a server
 * 422 widget.invalid_spec (details.missing/undeclared) maps onto the same
 * rows.
 */
import { Plus, TriangleAlert, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { OrganizationPeriodPicker } from '@/features/settings/components/OrganizationPeriodPicker';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { useBuilderStore } from '../../builder-store';
import { extractPlaceholders, paramDiff, paramNames, suggestedParams } from '../../lib/sql-params';
import { PARAM_KINDS, PARAM_TYPES, type WidgetParam } from '../../types';

export interface ParamsServerError {
  missing: string[];
  undeclared: string[];
}

export function WidgetParamsSection({
  engine,
  serverError,
}: {
  engine: string | null;
  serverError: ParamsServerError | null;
}) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const params = useBuilderStore((s) => s.draft.params);
  const sqlText = useBuilderStore((s) => s.draft.sql.text);

  const placeholders = extractPlaceholders(sqlText, engine);
  const diff = paramDiff(placeholders, params);
  const undeclared = [...new Set([...diff.undeclared, ...(serverError?.undeclared ?? [])])];
  const missing = new Set([...diff.missing, ...(serverError?.missing ?? [])]);

  const updateParam = (index: number, patch: Partial<WidgetParam>, coalesce?: string) => {
    const next = params.map((p, i) => (i === index ? { ...p, ...patch } : p));
    store.setParams(next, coalesce ? `${index}.${coalesce}` : undefined);
  };

  const addParam = (name: string, type: WidgetParam['type']) => {
    store.setParams([...params, { name, kind: 'search', type, default: null }]);
  };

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
                onClick={() => addParam(name, type)}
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

      {params.map((param, index) => {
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
                onClick={() => store.setParams(params.filter((_, i) => i !== index))}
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
            <Input
              value={param.label ?? ''}
              onChange={(e) => updateParam(index, { label: e.target.value }, 'label')}
              onBlur={() => store.endCoalesce()}
              placeholder={t('params.labelPlaceholder')}
            />
            <div className="grid grid-cols-2 gap-2">
              <Select
                value={param.kind ?? 'search'}
                onValueChange={(kind) => updateParam(index, { kind: kind as WidgetParam['kind'] })}
              >
                <SelectTrigger aria-label={t('params.kind')}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {PARAM_KINDS.map((kind) => (
                    <SelectItem key={kind} value={kind}>
                      {t(`params.kinds.${kind}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Select
                value={param.type ?? 'string'}
                onValueChange={(type) =>
                  updateParam(index, { type: type as WidgetParam['type'], default: null })
                }
              >
                <SelectTrigger aria-label={t('params.type')}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {PARAM_TYPES.map((type) => (
                    <SelectItem key={type} value={type}>
                      {t(`params.types.${type}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            {param.type === 'date' || param.type === 'date_range' ? (
              <OrganizationPeriodPicker
                label={t('params.defaultPlaceholder')}
                value={
                  param.default === null || param.default === undefined ? '' : String(param.default)
                }
                single={param.type === 'date'}
                onChange={(value) => updateParam(index, { default: value === '' ? null : value })}
              />
            ) : (
              <Input
                value={
                  param.default === null || param.default === undefined ? '' : String(param.default)
                }
                onChange={(e) =>
                  updateParam(
                    index,
                    { default: e.target.value === '' ? null : e.target.value },
                    'default',
                  )
                }
                onBlur={() => store.endCoalesce()}
                placeholder={t('params.defaultPlaceholder')}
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
                onCheckedChange={(required) => updateParam(index, { required })}
              />
            </div>
          </div>
        );
      })}

      <p className="text-[11px] leading-snug text-muted-foreground">{t('params.hint')}</p>
    </div>
  );
}
