import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { Label } from '@/shared/ui/label';
import type { CustomerName } from './api';
import { useCustomers } from './queries';

interface Props {
  /** The ulid, or empty for none. */
  value: string;
  /** Whose it is now. Only administrators change it, and nobody chooses an archived one. */
  now?: CustomerName | null;
  isNew: boolean;
  disabled?: boolean;
  onChange: (ulid: string) => void;
}

/** Whose a collection or a connection is. Nothing is shown to who has no customer to choose. */
export function CustomerField({ value, now, isNew, disabled, onChange }: Props) {
  const { t } = useTranslation('customers');
  const { isAdmin } = useCurrentRole();
  const id = useId();
  const customers = useCustomers(isNew || isAdmin);
  if (!isNew && !isAdmin) {
    return now ? (
      <p className="text-sm text-muted-foreground">{t('of', { name: now.name })}</p>
    ) : null;
  }
  const open = customers.data?.filter((customer) => customer.archivedAt === null) ?? [];
  const offered: CustomerName[] =
    now && !open.some((customer) => customer.ulid === now.ulid) ? [now, ...open] : open;
  if (offered.length === 0) return null;
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{t('field.label')}</Label>
      <select
        id={id}
        className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        value={value}
        disabled={disabled}
        aria-describedby={`${id}-hint`}
        onChange={(event) => onChange(event.target.value)}
      >
        <option value="">{t('field.none')}</option>
        {offered.map((customer) => (
          <option key={customer.ulid} value={customer.ulid}>
            {customer.name}
          </option>
        ))}
      </select>
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        {t(value !== '' ? 'field.hint' : now ? 'field.leaving' : 'field.noneHint')}
      </p>
    </div>
  );
}
