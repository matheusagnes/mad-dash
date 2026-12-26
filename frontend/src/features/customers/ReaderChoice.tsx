import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Label } from '@/shared/ui/label';
import { useCustomers } from './queries';

interface Props {
  id: string;
  /** The ulid, or empty for none. */
  value: string;
  /** What it means when there is none. */
  none: string;
  label?: string;
  hint?: string;
  /** Only the select, with its name for who hears it. */
  bare?: boolean;
  onChange: (ulid: string) => void;
}

/** Of which customer the numbers are, where each one has its own database. */
export function ReaderChoice({ id, value, none, label, hint, bare, onChange }: Props) {
  const { t } = useTranslation('customers');
  const customers = useCustomers();
  const open =
    customers.data?.filter(({ ulid, archivedAt }) => archivedAt === null || ulid === value) ?? [];
  const name = label ?? t('reader.label');
  const select = (
    <select
      id={id}
      aria-label={bare ? name : undefined}
      title={bare ? name : undefined}
      aria-describedby={hint ? `${id}-hint` : undefined}
      className={cn(
        'rounded-md border border-input bg-background px-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        bare ? 'h-9 max-w-52 text-sm' : 'h-8 w-full text-xs',
      )}
      value={value}
      onChange={(event) => onChange(event.target.value)}
    >
      <option value="">{none}</option>
      {open.map((customer) => (
        <option key={customer.ulid} value={customer.ulid}>
          {customer.name}
        </option>
      ))}
    </select>
  );
  if (bare) return select;
  return (
    <div className="space-y-1">
      <Label htmlFor={id} className="text-xs">
        {name}
      </Label>
      {select}
      {hint && (
        <p id={`${id}-hint`} className="text-[10px] text-muted-foreground">
          {hint}
        </p>
      )}
      {customers.isError && (
        <p role="alert" className="text-xs text-destructive">
          {t('reader.failed')}
        </p>
      )}
    </div>
  );
}
