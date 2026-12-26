// Fields of the model in an order, each with its period when it is a date.
import { ArrowUp, X } from 'lucide-react';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { type Bucket, bucketsFor } from '../../lib/grouping';
import type { CatalogItem } from '../../lib/model-fields';
import type { PointGroup } from '../../types';

/** As the server allows. */
const MOST = 20;

export function FieldList({
  label,
  hint,
  catalog,
  value,
  onChange,
  grouped = false,
}: {
  label: string;
  hint: string;
  catalog: CatalogItem[];
  value: PointGroup[];
  onChange: (next: PointGroup[]) => void;
  /** They are groups, and not columns. */
  grouped?: boolean;
}) {
  const { t } = useTranslation('builder');
  const id = useId();
  const fields = catalog.filter((item) => item.kind === 'field');
  const free = fields.filter((item) => !value.some((one) => one.field === item.name));
  const change = (index: number, bucket: Bucket) =>
    onChange(value.map((one, i) => (i === index ? { field: one.field, bucket } : one)));
  const up = (index: number) => {
    const next = [...value];
    next.splice(index - 1, 0, ...next.splice(index, 1));
    onChange(next);
  };

  return (
    <div className="flex flex-col gap-1.5" role="group" aria-labelledby={id}>
      <Label id={id}>{label}</Label>
      <p className="text-[11px] text-muted-foreground">{hint}</p>
      {value.length > 0 && (
        <ol className="flex flex-col gap-1">
          {value.map(({ field, bucket }, index) => {
            const item = fields.find((one) => one.name === field);
            const name = item?.label ?? field;
            const buckets = grouped ? bucketsFor(item?.type) : [];
            return (
              <li
                key={field}
                className="flex items-center gap-1 rounded-md border px-2 py-1 text-xs"
              >
                <span className="min-w-0 flex-1 truncate">{name}</span>
                {buckets.length > 0 && (
                  <select
                    aria-label={t('interactions.periodOf', { field: name })}
                    className="h-7 rounded border bg-background px-1"
                    value={bucket ?? ''}
                    onChange={(event) => change(index, event.target.value as Bucket)}
                  >
                    {buckets.map((one) => (
                      <option key={one} value={one}>
                        {t(`dimension.buckets.${one}`)}
                      </option>
                    ))}
                  </select>
                )}
                {index > 0 && (
                  <Button
                    variant="ghost"
                    size="icon"
                    className="h-7 w-7"
                    aria-label={t('interactions.moveUp', { field: name })}
                    onClick={() => up(index)}
                  >
                    <ArrowUp aria-hidden className="h-3.5 w-3.5" />
                  </Button>
                )}
                <Button
                  variant="ghost"
                  size="icon"
                  className="h-7 w-7"
                  aria-label={t('interactions.removeField', { field: name })}
                  onClick={() => onChange(value.filter((_, i) => i !== index))}
                >
                  <X aria-hidden className="h-3.5 w-3.5" />
                </Button>
              </li>
            );
          })}
        </ol>
      )}
      {free.length > 0 && value.length < MOST && (
        <Select
          value=""
          onValueChange={(name) => {
            const type = fields.find((item) => item.name === name)?.type;
            const bucket: Bucket | undefined = !grouped
              ? undefined
              : type === 'number'
                ? 'range'
                : bucketsFor(type).length > 0
                  ? 'month'
                  : undefined;
            onChange([...value, { field: name, ...(bucket ? { bucket } : {}) }]);
          }}
        >
          <SelectTrigger aria-label={t('interactions.addField', { list: label })}>
            <SelectValue placeholder={t('interactions.chooseField')} />
          </SelectTrigger>
          <SelectContent>
            {free.map((item) => (
              <SelectItem key={item.name} value={item.name}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
    </div>
  );
}
