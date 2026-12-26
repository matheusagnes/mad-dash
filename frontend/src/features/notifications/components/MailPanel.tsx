import { useId, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import {
  MAIL_ENCRYPTIONS,
  MAIL_STYLES,
  useMailSettings,
  useSaveMail,
  useTestMail,
  type MailPayload,
  type MailSettings,
} from '../mail';

/** Settings › Deliveries: from whom, through which server and to whom reports go by email. */
export function MailPanel() {
  const { t } = useTranslation('channels');
  const settings = useMailSettings();

  return (
    <section aria-labelledby="mail-title" className="flex flex-col gap-4">
      <header>
        <h2 id="mail-title" className="text-base font-semibold">
          {t('mail.title')}
        </h2>
        <p className="max-w-prose text-sm text-muted-foreground">{t('mail.hint')}</p>
      </header>
      {settings.isPending && <Skeleton className="h-48 w-full" />}
      {settings.isError && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          <p>{t('mail.loadFailed')}</p>
          <Button variant="outline" size="sm" onClick={() => void settings.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {settings.data && <MailForm key={JSON.stringify(settings.data)} saved={settings.data} />}
    </section>
  );
}

const PORTS = { starttls: 587, tls: 465, none: 25 } as const;
/** The reasons with words of their own. */
const REASONS = ['password_again', 'open_password', 'private', 'domain'];

function MailForm({ saved }: { saved: MailSettings }) {
  const { t } = useTranslation('channels');
  const id = useId();
  const save = useSaveMail();
  const test = useTestMail();
  const [senderName, setSenderName] = useState(saved.senderName ?? '');
  const [replyTo, setReplyTo] = useState(saved.replyTo ?? '');
  const [style, setStyle] = useState(saved.style);
  const [domains, setDomains] = useState(saved.domains.join(', '));
  const [own, setOwn] = useState(saved.server !== null);
  const [server, setServer] = useState(
    () =>
      saved.server ?? {
        host: '',
        port: 587,
        encryption: 'starttls' as const,
        username: '',
        hasPassword: false,
        senderAddress: '',
      },
  );
  const [password, setPassword] = useState('');
  const change = (some: Partial<typeof server>) => setServer((all) => ({ ...all, ...some }));

  const payload: MailPayload = {
    senderName: senderName.trim() || null,
    replyTo: replyTo.trim() || null,
    style,
    domains: domains.split(/[\s,;]+/).filter(Boolean),
    server: own
      ? {
          host: server.host.trim(),
          port: server.port,
          encryption: server.encryption,
          username: server.username.trim(),
          senderAddress: server.senderAddress.trim(),
          ...(password === '' ? {} : { password }),
        }
      : null,
  };
  const failure = save.error ?? test.error;
  const reason = failure instanceof ApiError ? String(failure.details?.reason ?? '') : '';
  const busy = save.isPending || test.isPending;
  const field = (name: string, label: string, input: (id: string) => ReactNode, hint?: string) => (
    <div className="flex min-w-0 flex-col gap-1.5">
      <Label htmlFor={`${id}-${name}`}>{label}</Label>
      {input(`${id}-${name}`)}
      {hint && (
        <p id={`${id}-${name}-hint`} className="text-xs text-muted-foreground">
          {hint}
        </p>
      )}
    </div>
  );

  return (
    <form
      className="flex flex-col gap-5 rounded-lg border p-4 text-sm"
      onSubmit={(event) => {
        event.preventDefault();
        if (busy) return;
        test.reset();
        save.mutate(payload, { onSuccess: () => toast.success(t('mail.saved')) });
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        {field(
          'name',
          t('mail.senderName'),
          (id) => (
            <Input
              id={id}
              aria-describedby={`${id}-hint`}
              maxLength={120}
              value={senderName}
              onChange={(event) => setSenderName(event.target.value)}
            />
          ),
          t('mail.senderNameHint'),
        )}
        {field(
          'reply',
          t('mail.replyTo'),
          (id) => (
            <Input
              id={id}
              type="email"
              aria-describedby={`${id}-hint`}
              value={replyTo}
              onChange={(event) => setReplyTo(event.target.value)}
            />
          ),
          t('mail.replyToHint'),
        )}
        {field(
          'style',
          t('mail.style'),
          (id) => (
            <NativeSelect
              id={id}
              aria-describedby={`${id}-hint`}
              value={style}
              onChange={(event) => setStyle(event.target.value as MailSettings['style'])}
            >
              {MAIL_STYLES.map((one) => (
                <option key={one} value={one}>
                  {t(`mail.styles.${one}`)}
                </option>
              ))}
            </NativeSelect>
          ),
          t(`mail.styleHints.${style}`),
        )}
        {field(
          'domains',
          t('mail.domains'),
          (id) => (
            <Input
              id={id}
              aria-describedby={`${id}-hint`}
              placeholder="example.com"
              value={domains}
              onChange={(event) => setDomains(event.target.value)}
            />
          ),
          t('mail.domainsHint'),
        )}
      </div>

      <div className="flex items-start gap-3 border-t pt-4">
        <div className="min-w-0 flex-1">
          <Label htmlFor={`${id}-own`}>{t('mail.own')}</Label>
          <p id={`${id}-own-hint`} className="text-xs text-muted-foreground">
            {t('mail.ownHint')}
          </p>
        </div>
        <Switch
          id={`${id}-own`}
          aria-describedby={`${id}-own-hint`}
          checked={own}
          onCheckedChange={setOwn}
        />
      </div>

      {own && (
        <div className="grid gap-4 sm:grid-cols-2">
          {field('host', t('mail.host'), (id) => (
            <Input
              id={id}
              required
              autoComplete="off"
              placeholder="smtp.example.com"
              value={server.host}
              onChange={(event) => change({ host: event.target.value })}
            />
          ))}
          <div className="grid grid-cols-[6rem_minmax(0,1fr)] gap-4">
            {field('port', t('mail.port'), (id) => (
              <Input
                id={id}
                required
                type="number"
                min={1}
                max={65535}
                value={server.port}
                onChange={(event) => change({ port: Number(event.target.value) })}
              />
            ))}
            {field('encryption', t('mail.encryption'), (id) => (
              <NativeSelect
                id={id}
                value={server.encryption}
                onChange={(event) => {
                  const encryption = event.target.value as keyof typeof PORTS;
                  change({ encryption, port: PORTS[encryption] });
                }}
              >
                {MAIL_ENCRYPTIONS.map((one) => (
                  <option key={one} value={one}>
                    {t(`mail.encryptions.${one}`)}
                  </option>
                ))}
              </NativeSelect>
            ))}
          </div>
          {field('username', t('mail.username'), (id) => (
            <Input
              id={id}
              autoComplete="off"
              value={server.username}
              onChange={(event) => change({ username: event.target.value })}
            />
          ))}
          {field(
            'password',
            t('mail.password'),
            (id) => (
              <Input
                id={id}
                type="password"
                autoComplete="new-password"
                aria-describedby={server.hasPassword ? `${id}-hint` : undefined}
                value={password}
                onChange={(event) => setPassword(event.target.value)}
              />
            ),
            server.hasPassword ? t('mail.passwordKept') : undefined,
          )}
          {field(
            'address',
            t('mail.address'),
            (id) => (
              <Input
                id={id}
                required
                type="email"
                aria-describedby={`${id}-hint`}
                value={server.senderAddress}
                onChange={(event) => change({ senderAddress: event.target.value })}
              />
            ),
            t('mail.addressHint'),
          )}
        </div>
      )}

      {failure !== null && (
        <p role="alert" className="font-medium text-destructive">
          {REASONS.includes(reason) ? t(`mail.reasons.${reason}`) : t('mail.invalid')}
        </p>
      )}
      {test.data && failure === null && (
        <p
          role="status"
          className={test.data.ok ? 'text-muted-foreground' : 'font-medium text-destructive'}
        >
          {test.data.ok
            ? t('mail.testOk', { to: test.data.to })
            : t('testFailed', { error: test.data.error })}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={busy}>
          {t('common:save')}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={() => {
            save.reset();
            test.mutate(payload);
          }}
        >
          {t(test.isPending ? 'testing' : 'mail.test')}
        </Button>
      </div>
    </form>
  );
}
