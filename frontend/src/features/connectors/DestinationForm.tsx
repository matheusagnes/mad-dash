import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { CustomerField } from '@/features/customers/CustomerField';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useAccounts, type Adding } from './api';
import { selectClass } from './Fields';

export type Destination = Pick<
  Adding,
  'dataSourceUlid' | 'dataSourceName' | 'restricted' | 'customerUlid' | 'hours'
>;

/** Where the rows are kept, and how often they are read. */
export function DestinationForm({
  rhythms,
  suggestion,
  saving,
  onSubmit,
}: {
  rhythms: number[];
  suggestion: string;
  saving: boolean;
  onSubmit: (destination: Destination) => void;
}) {
  const { t } = useTranslation('connectors');
  const id = useId();
  const accounts = useAccounts();
  const sources = new Map(
    (accounts.data ?? [])
      .filter((account) => account.canEdit)
      .map((account) => [account.dataSource.ulid, account.dataSource.name]),
  );
  const [source, setSource] = useState('');
  const [name, setName] = useState(suggestion);
  const [customer, setCustomer] = useState('');
  const [restricted, setRestricted] = useState(false);
  const [hours, setHours] = useState(rhythms.at(-1) ?? 24);

  return (
    <form
      className="flex max-w-xl flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        onSubmit(
          source === ''
            ? {
                dataSourceName: name.trim(),
                restricted,
                hours,
                ...(customer !== '' && { customerUlid: customer }),
              }
            : { dataSourceUlid: source, hours },
        );
      }}
    >
      {sources.size > 0 && (
        <div className="flex flex-col gap-2">
          <Label htmlFor={`${id}-source`}>{t('keepIn')}</Label>
          <select
            id={`${id}-source`}
            className={selectClass}
            value={source}
            onChange={(event) => setSource(event.target.value)}
          >
            <option value="">{t('newSource')}</option>
            {[...sources].map(([ulid, title]) => (
              <option key={ulid} value={ulid}>
                {title}
              </option>
            ))}
          </select>
        </div>
      )}
      {source === '' && (
        <>
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-name`}>{t('sourceName')}</Label>
            <Input
              id={`${id}-name`}
              required
              maxLength={255}
              value={name}
              aria-describedby={`${id}-name-hint`}
              onChange={(event) => setName(event.target.value)}
            />
            <p id={`${id}-name-hint`} className="text-xs text-muted-foreground">
              {t('sourceNameHint')}
            </p>
          </div>
          <CustomerField value={customer} isNew disabled={saving} onChange={setCustomer} />
          <label className="flex min-h-11 cursor-pointer items-start gap-3 rounded-md border p-3 text-sm">
            <input
              type="checkbox"
              className="mt-1 accent-primary"
              checked={restricted}
              aria-describedby={`${id}-restricted`}
              onChange={(event) => setRestricted(event.target.checked)}
            />
            <span>
              <span className="block font-medium">{t('restricted')}</span>
              <span id={`${id}-restricted`} className="block text-xs text-muted-foreground">
                {t('restrictedHint')}
              </span>
            </span>
          </label>
        </>
      )}
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-hours`}>{t('rhythm')}</Label>
        <select
          id={`${id}-hours`}
          className={selectClass}
          value={hours}
          onChange={(event) => setHours(Number(event.target.value))}
        >
          {rhythms.map((one) => (
            <option key={one} value={one}>
              {t('every', { count: one })}
            </option>
          ))}
        </select>
      </div>
      <div>
        <Button type="submit" disabled={saving || (source === '' && name.trim() === '')}>
          {t(saving ? 'starting' : 'start')}
        </Button>
      </div>
    </form>
  );
}
