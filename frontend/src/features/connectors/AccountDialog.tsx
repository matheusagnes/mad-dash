import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Switch } from '@/shared/ui/switch';
import { problem, useEditAccount, useServices, type Account, type AccountChange } from './api';
import { Fields, selectClass } from './Fields';
import { TableChooser } from './TableChooser';
import { titleOf } from './state';

/** What is read of an account, and how often. */
export function AccountDialog({
  account,
  reviewing = false,
  onClose,
}: {
  account: Account;
  /** It opens where the columns are chosen, for somebody to confirm them. */
  reviewing?: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation('connectors');
  const services = useServices();
  const edit = useEditAccount();
  const id = useId();
  const service = services.data?.find((one) => one.name === account.connector);
  const [name, setName] = useState(account.name);
  const [hours, setHours] = useState(account.everyHours);
  const [enabled, setEnabled] = useState(account.enabled);
  const [tables, setTables] = useState(() =>
    Object.fromEntries(account.tables.map((table) => [table.stream, table.enabled])),
  );
  const [personal, setPersonal] = useState(() =>
    Object.fromEntries(account.tables.map((table) => [table.stream, table.personal])),
  );
  const asked = account.canChange && !service?.explores ? (service?.options ?? []) : [];
  const [options, setOptions] = useState<Record<string, string>>({});
  const chosen = Object.fromEntries(
    asked.map((field) => [
      field.name,
      options[field.name] ?? String(account.options?.[field.name] ?? field.default),
    ]),
  );
  const [choosing, setChoosing] = useState(reviewing);
  const save = (change: AccountChange) =>
    edit.mutate({ ulid: account.ulid, ...change }, { onSuccess: onClose });
  const failure = edit.isError && (
    <p role="alert" className="text-sm font-medium text-destructive">
      {problem(edit.error, t)}
    </p>
  );
  const withPersonal = account.personalChoice
    ? account.tables.filter((table) => table.personalColumns.length > 0)
    : [];

  return (
    <Dialog open onOpenChange={(open) => !open && !edit.isPending && onClose()}>
      <DialogContent
        className={`max-h-[90dvh] overflow-y-auto ${choosing ? 'sm:max-w-4xl' : 'sm:max-w-xl'}`}
      >
        <DialogHeader>
          <DialogTitle>{t('settingsOf', { name: account.name })}</DialogTitle>
          <DialogDescription className="pr-8">{t('settingsHint')}</DialogDescription>
        </DialogHeader>
        {choosing && account.connection.ulid !== null ? (
          <>
            <TableChooser
              connector={account.connector}
              connection={account.connection.ulid}
              options={account.options}
              saving={edit.isPending}
              submit={t('common:save')}
              onSubmit={(options) => save({ options })}
            />
            {failure}
          </>
        ) : (
          <form
            className="flex flex-col gap-5"
            onSubmit={(event) => {
              event.preventDefault();
              save({
                name: name.trim(),
                hours,
                enabled,
                tables,
                ...(withPersonal.length > 0 ? { personal } : {}),
                // Changing them reads everything again.
                ...(Object.keys(options).length > 0 ? { options: chosen } : {}),
              });
            }}
          >
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-name`}>{t('accountName')}</Label>
              <Input
                id={`${id}-name`}
                required
                maxLength={255}
                value={name}
                onChange={(event) => setName(event.target.value)}
              />
            </div>
            <div className="flex items-center justify-between gap-3">
              <Label htmlFor={`${id}-enabled`}>{t('keepReading')}</Label>
              <Switch id={`${id}-enabled`} checked={enabled} onCheckedChange={setEnabled} />
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-hours`}>{t('rhythm')}</Label>
              <select
                id={`${id}-hours`}
                className={selectClass}
                disabled={!enabled}
                value={hours}
                onChange={(event) => setHours(Number(event.target.value))}
              >
                {(service?.rhythms ?? [account.everyHours]).map((one) => (
                  <option key={one} value={one}>
                    {t('every', { count: one })}
                  </option>
                ))}
              </select>
            </div>
            <Fields fields={asked} values={chosen} wrong={[]} onChange={setOptions} />
            {account.tables.length > 1 && (
              <fieldset className="flex flex-col gap-1">
                <legend className="mb-1 text-sm font-medium">{t('tables')}</legend>
                {account.tables.map((table) => (
                  <label
                    key={table.stream}
                    className="flex min-h-9 cursor-pointer items-center gap-3 text-sm"
                  >
                    <input
                      type="checkbox"
                      className="h-4 w-4 accent-primary"
                      checked={tables[table.stream]}
                      onChange={(event) =>
                        setTables({ ...tables, [table.stream]: event.target.checked })
                      }
                    />
                    {titleOf(table.stream, account)}
                  </label>
                ))}
              </fieldset>
            )}
            {withPersonal.length > 0 && (
              <fieldset className="flex flex-col gap-1" aria-describedby={`${id}-personal`}>
                <legend className="mb-1 text-sm font-medium">{t('personalTitle')}</legend>
                <p id={`${id}-personal`} className="mb-1 text-xs text-muted-foreground">
                  {t(account.canChange ? 'personalHint' : 'personalLocked')}
                </p>
                {withPersonal.flatMap((table) =>
                  table.personalColumns.map((column) => {
                    const on = personal[table.stream] ?? [];
                    return (
                      <label
                        key={`${table.stream}.${column}`}
                        className="flex min-h-9 cursor-pointer items-center gap-3 text-sm"
                      >
                        <input
                          type="checkbox"
                          className="h-4 w-4 accent-primary"
                          checked={on.includes(column)}
                          // Anybody who edits may stop reading it, and not begin.
                          disabled={!account.canChange && !table.personal.includes(column)}
                          onChange={(event) =>
                            setPersonal({
                              ...personal,
                              [table.stream]: event.target.checked
                                ? [...on, column]
                                : on.filter((one) => one !== column),
                            })
                          }
                        />
                        {titleOf(table.stream, account)} · {titleOf(column, account)}
                      </label>
                    );
                  }),
                )}
              </fieldset>
            )}
            {service?.explores &&
              (account.canChange && account.connection.status !== 'reconnect' ? (
                <div>
                  <Button type="button" variant="outline" onClick={() => setChoosing(true)}>
                    {t('changeTable')}
                  </Button>
                </div>
              ) : (
                <p className="text-xs text-muted-foreground">
                  {t(account.canChange ? 'reconnectFirst' : 'errors:connector.not_yours')}
                </p>
              ))}
            {failure}
            <div className="flex justify-end gap-2">
              <Button type="button" variant="outline" disabled={edit.isPending} onClick={onClose}>
                {t('common:cancel')}
              </Button>
              <Button type="submit" disabled={edit.isPending || name.trim() === ''}>
                {t('common:save')}
              </Button>
            </div>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
