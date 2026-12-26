// Create/edit form for one notification channel.
//
// The asymmetry that shapes this component: CREDENTIALS go in and never come
// back. A URL and a signing secret therefore start EMPTY on edit, where an
// omitted field means "keep what is stored" — spelled out in the hints,
// because a blank field that silently preserves a value is otherwise
// indistinguishable from one that clears it. Recipients are not credentials,
// so an email channel prefills its addresses and edits them in place: the
// list is sent whole, and removing a chip removes that address.
//
// Field-level errors come from one domain code (`notification.channel_invalid`
// with `details.field`) rather than validation rule keys: the types have
// nothing in common, so the server names the offending key. What a chat asks for
// has its own words here, and the rest is rendered verbatim under it.
import { refusedRecipients } from '../mail';
import { Loader2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import { RecipientsInput } from './RecipientsInput';
import { seedWhatsApp, WhatsAppFields } from './WhatsAppFields';
import { useCreateChannel, useUpdateChannel, useWhatsApp } from '../queries';
import {
  CHANNEL_TYPES,
  CHAT_FIELDS,
  type ChannelConfig,
  type ChannelPayload,
  type ChannelType,
  type ChatField,
  type NotificationChannel,
  type WhatsAppDetails,
  type WhatsAppForm,
} from '../types';

const MAX_RECIPIENTS = 20;

const inputCls =
  'h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

interface Props {
  /** null = create. */
  channel: NotificationChannel | null;
  /** Receives the one-time signing secret when the server generated one. */
  onSaved: (secret: string | undefined) => void;
  onCancel: () => void;
}

interface FormState {
  type: ChannelType;
  name: string;
  recipients: string[];
  url: string;
  secret: string;
  rotateSecret: boolean;
  chat: Record<ChatField['name'], string>;
  whatsapp: WhatsAppForm;
  enabled: boolean;
}

function seed(channel: NotificationChannel | null, whatsapp: WhatsAppDetails | null): FormState {
  return {
    type: channel?.type ?? 'email',
    name: channel?.name ?? '',
    // Addresses come back from the API and are edited in place …
    recipients: channel?.recipients ?? [],
    // … credentials never do: blank means "keep the stored one".
    url: '',
    secret: '',
    rotateSecret: false,
    chat: { token: '', chat: channel?.chat ?? '', url: '' },
    whatsapp: seedWhatsApp(whatsapp),
    enabled: channel?.enabled ?? true,
  };
}

/** Only the keys the user actually filled in — see the module docblock. */
function toConfig(form: FormState, creating: boolean): ChannelConfig | null {
  const config: ChannelConfig = {};
  const fields = CHAT_FIELDS[form.type];

  if (form.type === 'email') {
    // Always authoritative: the input was prefilled with the stored list, so
    // an empty one means "you removed everyone" — which the server rejects
    // with an inline error rather than being read as "keep what you had".
    config.recipients = form.recipients;
  } else if (form.type === 'whatsapp') {
    const { token, secret, people, ...rest } = form.whatsapp;
    Object.assign(config, rest, {
      people: people.map(({ phone, name, how }) => ({ phone, name, how })),
    });
    if (token.trim() !== '') config.token = token.trim();
    if (secret.trim() !== '') config.secret = secret.trim();
  } else if (fields) {
    for (const { name, secret } of fields) {
      const typed = form.chat[name].trim();
      if (creating || !secret || typed !== '') config[name] = typed;
    }
  } else {
    if (creating || form.url.trim() !== '') config.url = form.url.trim();
    if (form.type === 'webhook') {
      if (form.secret.trim() !== '') config.secret = form.secret.trim();
      else if (form.rotateSecret) config.rotateSecret = true;
    }
  }

  return Object.keys(config).length === 0 ? null : config;
}

export function ChannelForm(props: Props) {
  const { t } = useTranslation('channels');
  const isWhatsApp = props.channel?.type === 'whatsapp';
  const details = useWhatsApp(props.channel?.ulid ?? '', isWhatsApp);

  if (isWhatsApp && details.isError) {
    return <p className="text-xs text-destructive">{t('whatsapp.setup.failed')}</p>;
  }
  if (isWhatsApp && !details.data) return <Skeleton className="h-40" />;

  return <Form {...props} whatsapp={details.data ?? null} />;
}

function Form({
  channel,
  whatsapp,
  onSaved,
  onCancel,
}: Props & { whatsapp: WhatsAppDetails | null }) {
  const { t } = useTranslation('channels');
  const [form, setForm] = useState<FormState>(() => seed(channel, whatsapp));
  const [fieldError, setFieldError] = useState<{ field: string; message: string } | null>(null);

  const createMutation = useCreateChannel();
  const updateMutation = useUpdateChannel();
  const saving = createMutation.isPending || updateMutation.isPending;
  const creating = channel === null;

  const fail = (error: unknown) => {
    if (error instanceof ApiError && error.code === 'notification.channel_invalid') {
      const field = String(error.details?.field ?? '');
      const isOfChat = CHAT_FIELDS[form.type]?.some(({ name }) => name === field) ?? false;
      setFieldError({
        field,
        message:
          refusedRecipients(error, t) ??
          (form.type === 'whatsapp'
            ? t(`whatsapp.wrong.${field}`, { defaultValue: error.message })
            : isOfChat
              ? t(`chat.${form.type}.${field}.wrong`)
              : error.message),
      });
      return;
    }
    setFieldError({ field: '', message: errorText(error, t('saveFailed')) });
  };

  const fields = CHAT_FIELDS[form.type];
  const errorFor = (field: string) =>
    fieldError !== null && fieldError.field === field ? fieldError.message : null;

  const submit = () => {
    setFieldError(null);
    const config = toConfig(form, creating);

    const done = {
      onSuccess: (saved: { secret?: string }) => onSaved(saved.secret),
      onError: fail,
    };

    if (creating) {
      const payload: ChannelPayload = {
        type: form.type,
        name: form.name.trim(),
        config: config ?? {},
        enabled: form.enabled,
      };
      createMutation.mutate(payload, done);
      return;
    }

    updateMutation.mutate(
      {
        ulid: channel.ulid,
        payload: {
          name: form.name.trim(),
          enabled: form.enabled,
          ...(config === null ? {} : { config }),
        },
      },
      done,
    );
  };

  return (
    <div className="space-y-3 rounded-lg border bg-card p-4">
      <p className="text-sm font-semibold">{creating ? t('new') : t('editTitle')}</p>

      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1">
          <Label htmlFor="channel-type" className="text-xs">
            {t('typeLabel')}
          </Label>
          <select
            id="channel-type"
            className={`${inputCls} w-full`}
            value={form.type}
            // The type is immutable once saved: flipping it would keep every
            // subscription pointed here while changing where the data goes.
            disabled={!creating}
            onChange={(e) => setForm((f) => ({ ...f, type: e.target.value as ChannelType }))}
          >
            {CHANNEL_TYPES.map((type) => (
              <option key={type} value={type}>
                {t(`type.${type}`)}
              </option>
            ))}
          </select>
          <p className="text-[10px] text-muted-foreground">{t(`typeHint.${form.type}`)}</p>
        </div>

        <div className="space-y-1">
          <Label htmlFor="channel-name" className="text-xs">
            {t('nameLabel')}
          </Label>
          <Input
            id="channel-name"
            className="h-8 text-xs"
            placeholder={t('namePlaceholder')}
            value={form.name}
            onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
          />
        </div>
      </div>

      {form.type === 'email' ? (
        <div className="space-y-1">
          <RecipientsInput
            idPrefix="channel"
            max={MAX_RECIPIENTS}
            value={form.recipients}
            onChange={(recipients) => setForm((f) => ({ ...f, recipients }))}
          />
          {errorFor('recipients') !== null && (
            <p role="alert" className="text-[10px] text-destructive">
              {errorFor('recipients')}
            </p>
          )}
        </div>
      ) : form.type === 'whatsapp' ? (
        <WhatsAppFields
          ulid={channel?.ulid ?? null}
          value={form.whatsapp}
          onChange={(value) => setForm((f) => ({ ...f, whatsapp: value }))}
          errorFor={errorFor}
        />
      ) : fields ? (
        fields.map(({ name, secret, placeholder }) => (
          <div key={name} className="space-y-1">
            <Label htmlFor={`channel-${name}`} className="text-xs">
              {t(`chat.${form.type}.${name}.label`)}
            </Label>
            <Input
              id={`channel-${name}`}
              type={secret ? 'password' : 'text'}
              autoComplete="off"
              className="h-8 font-mono text-xs"
              placeholder={placeholder}
              aria-invalid={errorFor(name) !== null}
              aria-describedby={`channel-${name}-hint`}
              value={form.chat[name]}
              onChange={(e) =>
                setForm((f) => ({ ...f, chat: { ...f.chat, [name]: e.target.value } }))
              }
            />
            <p id={`channel-${name}-hint`} className="text-[10px] text-muted-foreground">
              {t(`chat.${form.type}.${name}.hint`)}
              {secret && !creating && ` ${t('chat.keep')}`}
            </p>
            {errorFor(name) !== null && (
              <p role="alert" className="text-[10px] text-destructive">
                {errorFor(name)}
              </p>
            )}
          </div>
        ))
      ) : (
        <div className="space-y-1">
          <Label htmlFor="channel-url" className="text-xs">
            {t('urlLabel')}
          </Label>
          <Input
            id="channel-url"
            className="h-8 font-mono text-xs"
            placeholder={form.type === 'slack' ? 'https://hooks.slack.com/services/…' : 'https://…'}
            value={form.url}
            onChange={(e) => setForm((f) => ({ ...f, url: e.target.value }))}
          />
          <p className="text-[10px] text-muted-foreground">
            {form.type === 'slack' ? t('urlHintSlack') : t('urlHintWebhook')}
          </p>
          {!creating && <p className="text-[10px] text-muted-foreground">{t('urlKeep')}</p>}
          {errorFor('url') !== null && (
            <p role="alert" className="text-[10px] text-destructive">
              {errorFor('url')}
            </p>
          )}
        </div>
      )}

      {form.type === 'webhook' && (
        <div className="space-y-1">
          <Label htmlFor="channel-secret" className="text-xs">
            {t('secretLabel')}
          </Label>
          <Input
            id="channel-secret"
            className="h-8 font-mono text-xs"
            value={form.secret}
            onChange={(e) => setForm((f) => ({ ...f, secret: e.target.value }))}
          />
          <p className="text-[10px] text-muted-foreground">{t('secretHint')}</p>
          {!creating && (
            <label className="flex items-center gap-2 text-[11px]">
              <Checkbox
                id="channel-rotate"
                checked={form.rotateSecret}
                onCheckedChange={(checked) =>
                  setForm((f) => ({ ...f, rotateSecret: checked === true }))
                }
              />
              {t('secretRotate')}
            </label>
          )}
          {errorFor('secret') !== null && (
            <p role="alert" className="text-[10px] text-destructive">
              {errorFor('secret')}
            </p>
          )}
        </div>
      )}

      <label className="flex items-center gap-2 text-xs">
        <Switch
          aria-label={t('enabledLabel')}
          checked={form.enabled}
          onCheckedChange={(checked) => setForm((f) => ({ ...f, enabled: checked }))}
        />
        {t('enabledLabel')}
      </label>

      {fieldError !== null && fieldError.field === '' && (
        <p role="alert" className="text-[10px] text-destructive">
          {fieldError.message}
        </p>
      )}

      <div className="flex justify-end gap-2">
        <Button variant="outline" size="sm" onClick={onCancel}>
          {t('common:cancel')}
        </Button>
        <Button size="sm" onClick={submit} disabled={saving || form.name.trim() === ''}>
          {saving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
          {t('common:save')}
        </Button>
      </div>
    </div>
  );
}
