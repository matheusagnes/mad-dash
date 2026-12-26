import { type FormEvent, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { brandApi } from '@/features/brand/api';
import { ColorField } from '@/features/brand/ColorField';
import { FileRow } from '@/features/brand/FileRow';
import { preparePicture } from '@/features/brand/prepare-picture';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { type CustomerDetail, type CustomerPayload, customersApi } from './api';
import { problemOf } from './problem';
import { useCustomerChange } from './queries';
import { Section } from './Section';

const FILES = ['logo', 'logoDark'] as const;

/** The name, the logo and the color of the customer, over the brand of the organization. */
export function CustomerLook({ customer }: { customer: CustomerDetail }) {
  const { t } = useTranslation('customers');
  const id = useId();
  const [name, setName] = useState(customer.name);
  const [accent, setAccent] = useState(customer.own.accent);
  const [sending, setSending] = useState<(typeof FILES)[number] | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const update = useCustomerChange(customer.ulid, (payload: CustomerPayload) =>
    customersApi.update(customer.ulid, payload),
  );
  const isBusy = update.isPending || sending !== null;
  const isChanged = name.trim() !== customer.name || accent !== customer.own.accent;

  const save = async (payload: CustomerPayload) => {
    setProblem(null);
    try {
      await update.mutateAsync(payload);
      toast.success(t('done.look'));
    } catch (error) {
      setProblem(problemOf(error, t));
    }
  };
  const send = async (kind: (typeof FILES)[number], file: File) => {
    setSending(kind);
    setProblem(null);
    try {
      const sent = await brandApi.sendFile(await preparePicture(file), 'picture');
      await save({ [kind]: sent.ulid });
    } catch (error) {
      setProblem(problemOf(error, t));
    } finally {
      setSending(null);
    }
  };

  return (
    <Section title={t('look.title')} hint={t('look.hint')}>
      <form
        className="flex flex-col gap-3 rounded-lg border border-border p-4"
        onSubmit={(event: FormEvent) => {
          event.preventDefault();
          void save({ name: name.trim(), accent });
        }}
      >
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-name`}>{t('name')}</Label>
          <Input
            id={`${id}-name`}
            className="sm:max-w-sm"
            required
            maxLength={100}
            value={name}
            onChange={(event) => setName(event.target.value)}
          />
        </div>
        <ColorField
          label={t('brand:accent')}
          value={accent}
          starter="#1e55e8"
          disabled={isBusy}
          onChange={setAccent}
        />
        <Button
          type="submit"
          size="sm"
          className="self-start"
          disabled={isBusy || !isChanged || name.trim() === ''}
        >
          {t('common:save')}
        </Button>
      </form>
      {problem !== null && (
        <p role="alert" className="text-sm text-destructive">
          {problem}
        </p>
      )}
      <ul className="divide-y divide-border rounded-lg border border-border">
        {FILES.map((kind) => (
          <FileRow
            key={kind}
            kind={kind}
            isSet={customer.own[kind] !== ''}
            shown={customer.own[kind] === '' ? null : customer.brand}
            isSending={sending === kind}
            isBusy={isBusy}
            onSend={(file) => void send(kind, file)}
            onRemove={() => void save({ [kind]: null })}
          />
        ))}
      </ul>
      <div className="flex items-start gap-3 rounded-lg border border-border p-4">
        <div className="min-w-0 flex-1">
          <label htmlFor={`${id}-downloads`} className="text-sm font-medium">
            {t('downloads')}
          </label>
          <p id={`${id}-downloads-hint`} className="text-sm text-muted-foreground">
            {t('downloadsHint')}
          </p>
        </div>
        <Switch
          id={`${id}-downloads`}
          aria-describedby={`${id}-downloads-hint`}
          checked={customer.downloads}
          disabled={isBusy}
          onCheckedChange={(downloads) => void save({ downloads })}
        />
      </div>
    </Section>
  );
}
