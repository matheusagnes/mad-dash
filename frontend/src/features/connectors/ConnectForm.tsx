import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { problem, wrongFields, type Service } from './api';
import { Fields, startingValues } from './Fields';
import { Steps } from './Steps';

/** What somebody types, or agrees with, before a service is connected. */
export function ConnectForm({
  service,
  failure,
  busy,
  onSubmit,
}: {
  service: Service;
  failure: unknown;
  busy: boolean;
  onSubmit: (values: Record<string, string>) => void;
}) {
  const { t } = useTranslation('connectors');
  const [values, setValues] = useState(() => startingValues(service.fields));
  const [understood, setUnderstood] = useState(false);
  const byPage = service.app !== null;

  return (
    <form
      className="flex max-w-xl flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        onSubmit(values);
      }}
    >
      <Steps
        of={t(`how.${service.name}`, { returnObjects: true, defaultValue: [] })}
        docs={service.docs}
      />
      <Fields
        fields={service.fields}
        values={values}
        wrong={wrongFields(failure)}
        onChange={setValues}
      />
      {byPage && (
        <p className="text-sm text-muted-foreground">
          {t(
            service.takes
              ? 'loginHintTakes'
              : service.writesToo
                ? 'loginHintWrites'
                : 'loginHint',
            { service: service.title },
          )}
        </p>
      )}
      {service.writesToo && (
        <div className="flex flex-col gap-3 rounded-lg border p-4 text-sm">
          <p>{t(`writesToo.${service.category === 'ads' ? 'ads' : 'other'}`)}</p>
          <label className="flex items-center gap-2 font-medium">
            <Checkbox
              checked={understood}
              onCheckedChange={(checked) => setUnderstood(checked === true)}
            />
            {t('writesToo.understood')}
          </label>
        </div>
      )}
      {failure !== null && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {problem(failure, t)}
        </p>
      )}
      <div>
        <Button type="submit" disabled={busy || (service.writesToo && !understood)}>
          {byPage ? t('login', { service: service.title }) : t(busy ? 'connecting' : 'connect')}
        </Button>
      </div>
    </form>
  );
}
