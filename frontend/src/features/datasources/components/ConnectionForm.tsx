/**
 * Create/edit connection form (RHF + zod).
 *
 * - Engine segmented control drives the conditional fields: sqlite shows only
 *   the file path; mysql/pgsql/sqlsrv/clickhouse show host/port/credentials and
 *   the SSH tunnel accordion, sqlsrv adds its two TLS switches and clickhouse and trino
 *   their `secure` (https) switch. Switching engine re-seeds the port with the
 *   engine default when the user hasn't customized it — and so does toggling
 *   `secure`, whose whole effect on the connection is 8123 → 8443.
 * - The SSH accordion IS the mode toggle: open = mode 'ssh', closed = 'direct'.
 * - Secret fields on edit: when a secret is stored (hasPassword/hasSshKey) a
 *   "saved" placeholder is shown and leaving the field blank keeps the
 *   current value — the payload simply omits the key (backend semantics).
 * - Read-only defaults ON with an explanatory hint.
 */
import { zodResolver } from '@hookform/resolvers/zod';
import { useEffect, useMemo, useState } from 'react';
import { useForm, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { CustomerField } from '@/features/customers/CustomerField';
import { ApiError } from '@/lib/http';
import { cn } from '@/lib/cn';
import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from '@/shared/ui/accordion';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/shared/ui/form';
import { Input } from '@/shared/ui/input';
import { Switch } from '@/shared/ui/switch';
import { toast } from '@/shared/ui/sonner';
import { useCreateDatasource, useTryConnection, useUpdateDatasource } from '../queries';
import { TestOutcome } from './TestConnectionPanel';
import { CloudFields } from './CloudFields';
import { ConnectionStringField } from './ConnectionStringField';
import { EngineFields } from './EngineFields';
import { IdentityField } from './IdentityField';
import { SslFields } from './SslFields';
import { TablesFields } from './TablesFields';
import { WarehouseFields } from './WarehouseFields';
import {
  connectionFormSchema,
  defaultPortFor,
  emptyConnectionValues,
  HTTPS_PORTS,
  isDefaultPort,
  toDatasourcePayload,
  valuesFromDatasource,
  DRUID_DATABASE,
  type ConnectionFormValues,
} from '../schemas';
import type { ReadConnection } from '../lib/connection-string';
import {
  DATA_SOURCE_ENGINES,
  hasSslModes,
  identitiesOf,
  isWarehouseEngine,
  sslModesOf,
  type DataSource,
  type Engine,
} from '../types';

export interface ConnectionFormProps {
  /** Present = edit mode; absent = create mode. */
  dataSource?: DataSource;
  /** The customer that a new one begins with. */
  customer?: string;
  onSaved?: (dataSource: DataSource) => void;
}

const SECRETS = ['password', 'credentials', 'sshPassword', 'sshPrivateKey'] as const;

/** The field to correct for each problem that the server finds in the certificates. */
const SSL_PROBLEMS: Record<string, 'sslMode' | 'sslCa' | 'sslCert' | 'credentials'> = {
  ssl_mode: 'sslMode',
  ssl_ca: 'sslCa',
  ssl_key_misplaced: 'sslMode',
  ssl_key_missing: 'credentials',
  ssl_key_password: 'credentials',
  ssl_pair: 'credentials',
};

const SECURE_HINTS = {
  trino: 'form.trinoOptionsHint',
  spark: 'form.sparkOptionsHint',
  druid: 'form.druidOptionsHint',
} as Partial<
  Record<Engine, 'form.trinoOptionsHint' | 'form.sparkOptionsHint' | 'form.druidOptionsHint'>
>;

export function ConnectionForm({ dataSource, customer = '', onSaved }: ConnectionFormProps) {
  const { t } = useTranslation('connections');
  const { t: tErrors } = useTranslation('errors');
  const isEdit = dataSource !== undefined;
  const [formError, setFormError] = useState<string | null>(null);
  const [customerUlid, setCustomerUlid] = useState(dataSource?.customer?.ulid ?? customer);

  const schema = useMemo(
    // On edit a blank credential means "keep the stored one", exactly like a
    // blank password — so it is only REQUIRED when nothing is stored yet.
    () =>
      connectionFormSchema(
        t,
        dataSource?.hasCredentials === true,
        dataSource?.hasPassword === true,
      ),
    [t, dataSource?.hasCredentials, dataSource?.hasPassword],
  );

  const form = useForm<ConnectionFormValues>({
    resolver: zodResolver(schema),
    defaultValues: isEdit ? valuesFromDatasource(dataSource) : emptyConnectionValues(),
  });

  const createMutation = useCreateDatasource();
  const updateMutation = useUpdateDatasource(dataSource?.ulid ?? '');

  const [engine, mode, sshUseKey, password, sshPrivateKey, secure, addressType, identity] =
    useWatch({
      control: form.control,
      name: [
        'engine',
        'mode',
        'sshUseKey',
        'password',
        'sshPrivateKey',
        'secure',
        'addressType',
        'identity',
      ],
    });

  const isSqlite = engine === 'sqlite';
  const hasEncrypt = engine === 'sqlsrv' || engine === 'sybase';
  const isDruid = engine === 'druid'; // where there is only one database
  const isSrv = engine === 'mongodb' && addressType === 'srv'; // the ports are in the DNS too
  // The services of a cloud replace the whole host/credentials/SSH block.
  const isWarehouse = isWarehouseEngine(engine);
  const databaseLabel = { firebird: 'fields.firebirdPath', trino: 'fields.catalog' } as const;
  const passwordSaved = isEdit && dataSource.hasPassword && password === '';
  const sshKeySaved = isEdit && dataSource.hasSshKey && sshPrivateKey === '';

  const selectEngine = (next: Engine) => {
    const previous = form.getValues('engine');
    if (next === previous) return;
    form.setValue('engine', next, { shouldDirty: true, shouldValidate: false });
    // Re-seed the port with the engine default unless the user customized it
    // (any engine default counts as untouched — covers round-trips via sqlite).
    const port = form.getValues('port');
    // Neither of them gets a password without https.
    form.setValue('secure', next === 'trino' || next === 'druid');
    const database = form.getValues('database');
    if (next === 'druid') form.setValue('database', DRUID_DATABASE);
    else if (previous === 'druid' && database === DRUID_DATABASE) form.setValue('database', '');
    if (next !== 'sqlite' && (port === '' || isDefaultPort(port))) {
      form.setValue('port', defaultPortFor(next, form.getValues('secure')));
    }
    const entered = form.getValues('identity');
    if (entered !== '' && !identitiesOf(next).includes(entered)) form.setValue('identity', '');
    if (!sslModesOf(next).includes(form.getValues('sslMode'))) form.setValue('sslMode', 'disable');
    form.clearErrors();
  };

  // The `secure` switch only picks https, but https listens elsewhere — so the
  // port follows it under the same "don't clobber a customization" rule.
  const selectSecure = (next: boolean) => {
    form.setValue('secure', next, { shouldDirty: true });
    const port = form.getValues('port');
    if (port === '' || isDefaultPort(port)) {
      form.setValue('port', defaultPortFor(engine, next));
    }
  };

  const fill = ({ engine: next, ...read }: ReadConnection) => {
    selectEngine(next);
    form.setValue('port', read.port || defaultPortFor(next, read.secure));
    for (const [name, value] of Object.entries(read)) {
      if (name !== 'port' && value !== undefined && value !== '') {
        form.setValue(name as keyof ReadConnection, value, { shouldDirty: true });
      }
    }
  };

  const navigate = useNavigate();
  const {
    mutateAsync: tryConnection,
    reset: forgetTry,
    data: tried,
    isPending: isTrying,
  } = useTryConnection();
  useEffect(() => {
    // It was about what was typed then.
    const typing = form.watch(() => forgetTry());
    return () => typing.unsubscribe();
  }, [form, forgetTry]);

  // The server never sends a stored secret to a server it was not typed for.
  const explain = (error: unknown) => {
    const details = (error instanceof ApiError && error.details) || {};
    const missing = SECRETS.filter((field) => field in details);
    if (isEdit && missing.length > 0) {
      for (const field of missing) {
        form.setError(field, { message: t('validation.secretAgain') });
      }
      return;
    }
    const wrong = SSL_PROBLEMS[String(details.reason)];
    if (wrong) {
      form.setError(wrong, { message: t(`validation.${String(details.reason)}`) });
      return;
    }
    if (String(details.reason).startsWith('identity_')) {
      form.setError('identity', { message: t(`validation.${String(details.reason)}`) });
      return;
    }
    const code = error instanceof ApiError ? error.code : 'http.unexpected';
    setFormError(tErrors(code, { defaultValue: tErrors('http.unexpected') }));
  };

  const onTry = form.handleSubmit(async (values) => {
    setFormError(null);
    try {
      await tryConnection(toDatasourcePayload(values));
    } catch (error) {
      explain(error);
    }
  });

  const onSubmit = form.handleSubmit(async (values) => {
    setFormError(null);
    try {
      const payload = toDatasourcePayload(values);
      // Choosing it is what keeps the list from being read at another time.
      if (form.formState.dirtyFields.sync) payload.sync = values.sync ?? { kind: 'manual' };
      if (customerUlid !== (dataSource?.customer?.ulid ?? '')) {
        payload.customerUlid = customerUlid || null;
      }
      const saved = isEdit
        ? await updateMutation.mutateAsync(payload)
        : await createMutation.mutateAsync(payload);
      if (isEdit) toast.success(t('form.saved'));
      else
        toast.success(t('form.created'), {
          action: {
            label: t('browse:title'),
            onClick: () => void navigate(`/browse?datasource=${saved.ulid}`),
          },
        });
      if (isEdit) {
        // Re-seed from the server payload: secrets go back to blank ("keep
        // current") and the saved placeholders reflect the new has* booleans.
        form.reset(valuesFromDatasource(saved));
      }
      onSaved?.(saved);
    } catch (error) {
      explain(error);
    }
  });

  return (
    <Form {...form}>
      <form onSubmit={(event) => void onSubmit(event)} className="flex flex-col gap-5" noValidate>
        <FormField
          control={form.control}
          name="name"
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('fields.name')}</FormLabel>
              <FormControl>
                <Input autoFocus={!isEdit} placeholder={t('form.namePlaceholder')} {...field} />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />

        <CustomerField
          value={customerUlid}
          now={dataSource?.customer}
          isNew={!isEdit}
          disabled={form.formState.isSubmitting}
          onChange={setCustomerUlid}
        />

        <ConnectionStringField onRead={fill} />

        <FormField
          control={form.control}
          name="engine"
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('fields.engine')}</FormLabel>
              <FormControl>
                <div
                  role="radiogroup"
                  aria-label={t('fields.engine')}
                  className="grid grid-cols-2 gap-2 sm:grid-cols-4"
                >
                  {DATA_SOURCE_ENGINES.map((option) => (
                    <button
                      key={option}
                      type="button"
                      role="radio"
                      aria-checked={field.value === option}
                      onClick={() => selectEngine(option)}
                      className={cn(
                        'rounded-md border px-3 py-2 text-sm font-medium transition-colors',
                        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2',
                        field.value === option
                          ? 'border-primary bg-primary/10 text-foreground'
                          : 'border-input bg-background text-muted-foreground hover:bg-accent hover:text-accent-foreground',
                      )}
                    >
                      {t(`engines.${option}`)}
                    </button>
                  ))}
                </div>
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />

        <IdentityField form={form} />

        {isWarehouse &&
          (engine === 'athena' || engine === 'databricks' || engine === 'motherduck' ? (
            <CloudFields form={form} engine={engine} dataSource={dataSource} />
          ) : (
            <WarehouseFields form={form} dataSource={dataSource} />
          ))}

        {!isWarehouse &&
          (isSqlite ? (
            <FormField
              control={form.control}
              name="database"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('fields.sqlitePath')}</FormLabel>
                  <FormControl>
                    <Input placeholder="/data/analytics.sqlite" {...field} />
                  </FormControl>
                  <FormDescription>{t('form.sqlitePathHint')}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          ) : (
            <>
              <div className={cn('grid gap-4', !isSrv && 'grid-cols-[2fr_1fr]')}>
                <FormField
                  control={form.control}
                  name="host"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('fields.host')}</FormLabel>
                      <FormControl>
                        <Input placeholder="db.example.com" {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                {!isSrv && (
                  <FormField
                    control={form.control}
                    name="port"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('fields.port')}</FormLabel>
                        <FormControl>
                          <Input
                            inputMode="numeric"
                            placeholder={defaultPortFor(engine, secure)}
                            {...field}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}
              </div>

              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                {!isDruid && (
                  <FormField
                    control={form.control}
                    name="database"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>
                          {t(
                            engine === 'firebird' || engine === 'trino'
                              ? databaseLabel[engine]
                              : 'fields.database',
                          )}
                        </FormLabel>
                        <FormControl>
                          <Input
                            placeholder={engine === 'firebird' ? '/dados/erp.fdb' : undefined}
                            {...field}
                          />
                        </FormControl>
                        {engine === 'firebird' && (
                          <FormDescription>{t('form.firebirdPathHint')}</FormDescription>
                        )}
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}
                <FormField
                  control={form.control}
                  name="username"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('fields.username')}</FormLabel>
                      <FormControl>
                        <Input autoComplete="off" {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              {identity === '' && (
                <FormField
                  control={form.control}
                  name="password"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('fields.password')}</FormLabel>
                      <FormControl>
                        <Input
                          type="password"
                          autoComplete="new-password"
                          placeholder={passwordSaved ? t('form.secretSaved') : undefined}
                          {...field}
                        />
                      </FormControl>
                      {passwordSaved && (
                        <FormDescription>{t('form.secretKeepHint')}</FormDescription>
                      )}
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}

              <EngineFields form={form} engine={engine} />

              {hasSslModes(engine) && <SslFields form={form} dataSource={dataSource} />}

              {hasEncrypt && (
                <div className="flex flex-col gap-3 rounded-md border border-border p-3">
                  <p className="text-xs text-muted-foreground">
                    {t(engine === 'sybase' ? 'form.sybaseOptionsHint' : 'form.sqlsrvOptionsHint')}
                  </p>
                  <FormField
                    control={form.control}
                    name="encrypt"
                    render={({ field }) => (
                      <FormItem className="flex-row items-center gap-2 space-y-0">
                        <FormControl>
                          <Checkbox
                            id="sqlsrv-encrypt"
                            checked={field.value}
                            onCheckedChange={(checked) => field.onChange(checked === true)}
                          />
                        </FormControl>
                        <FormLabel htmlFor="sqlsrv-encrypt" className="font-normal">
                          {t('fields.encrypt')}
                        </FormLabel>
                      </FormItem>
                    )}
                  />
                  <FormField
                    control={form.control}
                    name="trustServerCertificate"
                    render={({ field }) => (
                      <FormItem className="flex-row items-center gap-2 space-y-0">
                        <FormControl>
                          <Checkbox
                            id="sqlsrv-trust"
                            checked={field.value}
                            onCheckedChange={(checked) => field.onChange(checked === true)}
                          />
                        </FormControl>
                        <FormLabel htmlFor="sqlsrv-trust" className="font-normal">
                          {t('fields.trustServerCertificate')}
                        </FormLabel>
                      </FormItem>
                    )}
                  />
                </div>
              )}

              {HTTPS_PORTS[engine] && (
                <div className="flex flex-col gap-3 rounded-md border border-border p-3">
                  <p className="text-xs text-muted-foreground">
                    {t(SECURE_HINTS[engine] ?? 'form.clickhouseOptionsHint')}
                  </p>
                  <FormField
                    control={form.control}
                    name="secure"
                    render={({ field }) => (
                      <FormItem className="flex-row items-center gap-2 space-y-0">
                        <FormControl>
                          <Checkbox
                            id="connection-secure"
                            checked={field.value}
                            onCheckedChange={(checked) => selectSecure(checked === true)}
                          />
                        </FormControl>
                        <FormLabel htmlFor="connection-secure" className="font-normal">
                          {t(engine === 'spark' ? 'fields.tls' : 'fields.secure')}
                        </FormLabel>
                      </FormItem>
                    )}
                  />
                </div>
              )}

              {identity === '' && (
                <Accordion
                  type="single"
                  collapsible
                  value={mode === 'ssh' ? 'ssh' : ''}
                  onValueChange={(value) =>
                    form.setValue('mode', value === 'ssh' ? 'ssh' : 'direct', { shouldDirty: true })
                  }
                  className="rounded-md border border-border px-4"
                >
                  <AccordionItem value="ssh" className="border-b-0">
                    <AccordionTrigger>
                      <span className="flex items-center gap-2">
                        {t('form.sshSection')}
                        {mode === 'ssh' && (
                          <Badge variant="secondary" className="px-1.5 py-0 text-[10px]">
                            {t('form.sshEnabled')}
                          </Badge>
                        )}
                      </span>
                    </AccordionTrigger>
                    <AccordionContent className="flex flex-col gap-4">
                      <p className="text-xs text-muted-foreground">{t('form.sshSectionHint')}</p>

                      <div className="grid grid-cols-[2fr_1fr] gap-4">
                        <FormField
                          control={form.control}
                          name="sshHost"
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>{t('fields.sshHost')}</FormLabel>
                              <FormControl>
                                <Input placeholder="bastion.example.com" {...field} />
                              </FormControl>
                              <FormMessage />
                            </FormItem>
                          )}
                        />
                        <FormField
                          control={form.control}
                          name="sshPort"
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>{t('fields.sshPort')}</FormLabel>
                              <FormControl>
                                <Input inputMode="numeric" placeholder="22" {...field} />
                              </FormControl>
                              <FormMessage />
                            </FormItem>
                          )}
                        />
                      </div>

                      <FormField
                        control={form.control}
                        name="sshUser"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t('fields.sshUser')}</FormLabel>
                            <FormControl>
                              <Input autoComplete="off" {...field} />
                            </FormControl>
                            <FormMessage />
                          </FormItem>
                        )}
                      />

                      <FormField
                        control={form.control}
                        name="sshUseKey"
                        render={({ field }) => (
                          <FormItem className="flex-row items-center justify-between gap-3 rounded-md border border-border p-3">
                            <FormLabel className="font-normal">{t('fields.sshUseKey')}</FormLabel>
                            <FormControl>
                              <Switch checked={field.value} onCheckedChange={field.onChange} />
                            </FormControl>
                          </FormItem>
                        )}
                      />

                      {sshUseKey ? (
                        <FormField
                          control={form.control}
                          name="sshPrivateKey"
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>{t('fields.sshPrivateKey')}</FormLabel>
                              <FormControl>
                                <textarea
                                  rows={4}
                                  spellCheck={false}
                                  placeholder={
                                    sshKeySaved
                                      ? t('form.sshKeySaved')
                                      : '-----BEGIN OPENSSH PRIVATE KEY-----'
                                  }
                                  className={cn(
                                    'w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-xs',
                                    'placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                                  )}
                                  {...field}
                                />
                              </FormControl>
                              {sshKeySaved && (
                                <FormDescription>{t('form.sshKeyKeepHint')}</FormDescription>
                              )}
                              <FormMessage />
                            </FormItem>
                          )}
                        />
                      ) : (
                        <FormField
                          control={form.control}
                          name="sshPassword"
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>{t('fields.sshPassword')}</FormLabel>
                              <FormControl>
                                <Input type="password" autoComplete="new-password" {...field} />
                              </FormControl>
                              <FormDescription>{t('form.secretKeepHint')}</FormDescription>
                              <FormMessage />
                            </FormItem>
                          )}
                        />
                      )}
                    </AccordionContent>
                  </AccordionItem>
                </Accordion>
              )}
            </>
          ))}

        <TablesFields form={form} />

        <FormField
          control={form.control}
          name="readOnly"
          render={({ field }) => (
            <FormItem className="flex-row items-center justify-between gap-3 rounded-md border border-border p-3">
              <div className="flex flex-col gap-1">
                <FormLabel className="font-medium">{t('fields.readOnly')}</FormLabel>
                <FormDescription>{t('form.readOnlyHint')}</FormDescription>
              </div>
              <FormControl>
                <Switch checked={field.value} onCheckedChange={field.onChange} />
              </FormControl>
            </FormItem>
          )}
        />

        {formError && (
          <p role="alert" className="text-sm font-medium text-destructive">
            {formError}
          </p>
        )}

        {tried && <TestOutcome result={tried} error={null} />}

        <div className="flex flex-wrap items-center justify-end gap-2">
          {!isEdit && (
            <Button
              type="button"
              variant="outline"
              disabled={isTrying}
              onClick={() => void onTry()}
            >
              {t(isTrying ? 'testing' : 'test')}
            </Button>
          )}
          <Button type="submit" disabled={form.formState.isSubmitting}>
            {form.formState.isSubmitting
              ? t('form.submitting')
              : isEdit
                ? t('form.submitSave')
                : t('form.submitCreate')}
          </Button>
        </div>
      </form>
    </Form>
  );
}
