/** What each `:name` of a snippet asks of whoever uses it. */
import { useTranslation } from 'react-i18next';
import { extractPlaceholders } from '@/features/widgets/lib/sql-params';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import {
  SNIPPET_PARAM_KINDS,
  SNIPPET_VALUE_TYPES,
  type SnippetParam,
  type SnippetParamKind,
  type SnippetValueType,
} from '../types';

/** One for each `:name` of the text, as it was before when it was there. */
export function paramsOf(sql: string, before: SnippetParam[]): SnippetParam[] {
  return extractPlaceholders(sql).map(
    (name) =>
      before.find((param) => param.name === name) ?? { name, kind: 'value', type: 'string' },
  );
}

export function SnippetParams({
  params,
  onChange,
}: {
  params: SnippetParam[];
  onChange: (params: SnippetParam[]) => void;
}) {
  const { t } = useTranslation('sql');
  if (params.length === 0)
    return <p className="text-xs text-muted-foreground">{t('snippets.params.none')}</p>;
  const change = (name: string, patch: Partial<SnippetParam>) =>
    onChange(params.map((param) => (param.name === name ? { ...param, ...patch } : param)));

  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-1 text-sm font-medium">{t('snippets.params.title')}</legend>
      {params.map((param) => (
        <div
          key={param.name}
          className="grid grid-cols-2 items-center gap-2 rounded-md border border-border p-2 sm:grid-cols-[minmax(0,1fr)_repeat(3,minmax(0,1fr))]"
        >
          <span className="col-span-2 truncate font-mono text-xs font-semibold sm:col-span-1">
            :{param.name}
          </span>
          <Input
            value={param.label ?? ''}
            maxLength={100}
            onChange={(event) => change(param.name, { label: event.target.value })}
            aria-label={t('snippets.params.labelOf', { name: param.name })}
            placeholder={t('snippets.params.label')}
            className="col-span-2 sm:col-span-1"
          />
          <Select
            value={param.kind}
            onValueChange={(kind) =>
              change(param.name, {
                kind: kind as SnippetParamKind,
                type: kind === 'value' ? (param.type ?? 'string') : undefined,
              })
            }
          >
            <SelectTrigger aria-label={t('snippets.params.kindOf', { name: param.name })}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {SNIPPET_PARAM_KINDS.map((kind) => (
                <SelectItem key={kind} value={kind}>
                  {t(`snippets.params.kinds.${kind}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {param.kind === 'value' && (
            <Select
              value={param.type ?? 'string'}
              onValueChange={(type) => change(param.name, { type: type as SnippetValueType })}
            >
              <SelectTrigger aria-label={t('snippets.params.typeOf', { name: param.name })}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {SNIPPET_VALUE_TYPES.map((type) => (
                  <SelectItem key={type} value={type}>
                    {t(`snippets.params.types.${type}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        </div>
      ))}
    </fieldset>
  );
}
