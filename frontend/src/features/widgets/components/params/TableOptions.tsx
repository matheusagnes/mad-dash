/** The tables that a parameter lets the reader choose, and the one it begins with. */
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { useBuilderSchema } from '../../queries';
import type { WidgetParam } from '../../types';

/** With more tables than these, a search helps. */
const MANY = 8;

export function TableOptions({
  param,
  dataSourceUlid,
  onChange,
}: {
  param: WidgetParam;
  dataSourceUlid: string | null;
  onChange: (patch: Partial<WidgetParam>) => void;
}) {
  const { t } = useTranslation('builder');
  const id = useId();
  const [search, setSearch] = useState('');
  const schema = useBuilderSchema(dataSourceUlid);
  const chosen = (param.options ?? []).map(String);
  const names = [
    ...new Set([...chosen, ...(schema.data?.schema.tables ?? []).map((table) => table.name)]),
  ];
  const shown = names.filter((name) => name.toLowerCase().includes(search.trim().toLowerCase()));

  const toggle = (name: string, isIn: boolean) => {
    const options = isIn ? [...chosen, name] : chosen.filter((one) => one !== name);
    const begins = options.includes(String(param.default)) ? param.default : options[0];
    onChange({ options, default: begins ?? null });
  };

  return (
    <>
      <fieldset className="flex min-w-0 flex-col gap-1.5">
        <legend className="mb-1 text-xs text-muted-foreground">{t('params.tables')}</legend>
        {names.length > MANY && (
          <Input
            type="search"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            aria-label={t('params.searchTables')}
            placeholder={t('params.searchTables')}
          />
        )}
        <div className="flex max-h-44 flex-col gap-1 overflow-y-auto">
          {shown.map((name) => (
            <label key={name} className="flex min-w-0 items-center gap-2 text-xs">
              <Checkbox
                checked={chosen.includes(name)}
                onCheckedChange={(checked) => toggle(name, checked === true)}
              />
              <span className="truncate font-mono">{name}</span>
            </label>
          ))}
        </div>
        {schema.isPending && dataSourceUlid && (
          <p role="status" className="text-xs text-muted-foreground">
            {t('params.loadingTables')}
          </p>
        )}
        {schema.isError && (
          <p role="alert" className="text-xs text-destructive">
            {t('params.tablesFailed')}
          </p>
        )}
        {chosen.length === 0 && !schema.isPending && (
          <p className="text-xs text-destructive">{t('params.noTables')}</p>
        )}
      </fieldset>
      {chosen.length > 0 && (
        <div className="flex flex-col gap-1">
          <span id={id} className="text-xs text-muted-foreground">
            {t('params.firstTable')}
          </span>
          <Select
            value={String(param.default ?? '')}
            onValueChange={(name) => onChange({ default: name })}
          >
            <SelectTrigger aria-labelledby={id}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {chosen.map((name) => (
                <SelectItem key={name} value={name}>
                  {name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}
      <p className="font-mono text-[11px] text-muted-foreground">FROM :{param.name}</p>
    </>
  );
}
