import { Loader2, Plus, Trash2 } from 'lucide-react';
import { useId, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useWhatsAppTemplates } from '../queries';
import type { WhatsAppDetails, WhatsAppForm, WhatsAppPerson, WhatsAppTemplate } from '../types';

const small = 'text-[10px] text-muted-foreground';
const selectCls =
  'h-8 w-full rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

export function seedWhatsApp(details: WhatsAppDetails | null): WhatsAppForm {
  return {
    number: details?.number ?? '',
    business: details?.business ?? '',
    token: '',
    secret: '',
    template: details?.template ?? '',
    language: details?.language ?? '',
    values: details?.values ?? [],
    people: details?.people ?? [{ phone: '', name: '', how: '' }],
  };
}

interface Props {
  /** Null while the channel is new. */
  ulid: string | null;
  value: WhatsAppForm;
  onChange: (value: WhatsAppForm) => void;
  errorFor: (field: string) => string | null;
}

const keyOf = (template: Pick<WhatsAppTemplate, 'name' | 'language'>) =>
  `${template.name} ${template.language}`;

export function WhatsAppFields({ ulid, value, onChange, errorFor }: Props) {
  const { t } = useTranslation('channels');
  const id = useId();
  const templates = useWhatsAppTemplates();
  const change = (part: Partial<WhatsAppForm>) => onChange({ ...value, ...part });

  const problem = (field: string): ReactNode => {
    const message = errorFor(field);
    return (
      message !== null && (
        <p id={`${id}-${field}-error`} role="alert" className="text-[10px] text-destructive">
          {message}
        </p>
      )
    );
  };

  const text = (field: 'number' | 'business' | 'token' | 'secret', placeholder: string) => {
    const secret = field === 'token' || field === 'secret';
    return (
      <div className="space-y-1">
        <Label htmlFor={`${id}-${field}`} className="text-xs">
          {t(`whatsapp.${field}.label`)}
        </Label>
        <Input
          id={`${id}-${field}`}
          type={secret ? 'password' : 'text'}
          inputMode={secret ? undefined : 'numeric'}
          autoComplete="off"
          className="h-8 font-mono text-xs"
          placeholder={placeholder}
          aria-invalid={errorFor(field) !== null}
          aria-describedby={`${id}-${field}-hint`}
          value={value[field]}
          onChange={(e) => change({ [field]: e.target.value })}
        />
        <p id={`${id}-${field}-hint`} className={small}>
          {t(`whatsapp.${field}.hint`)}
          {secret && ulid !== null && ` ${t('chat.keep')}`}
        </p>
        {problem(field)}
      </div>
    );
  };

  const found = templates.data?.templates ?? [];
  const chosen = found.find((one) => keyOf(one) === keyOf({ ...value, name: value.template }));
  const variables = chosen?.variables ?? value.values.map((_, i) => String(i + 1));
  const fills = templates.data?.fills ?? ['title', 'numbers', 'date', 'organization', 'link'];

  const choose = (key: string) => {
    const template = found.find((one) => keyOf(one) === key);
    if (template) {
      change({
        template: template.name,
        language: template.language,
        values: template.variables.map((_, i) => fills[i % fills.length] ?? 'title'),
      });
    }
  };

  const setPerson = (index: number, part: Partial<WhatsAppPerson>) =>
    change({ people: value.people.map((one, i) => (i === index ? { ...one, ...part } : one)) });

  return (
    <div className="space-y-4">
      <p className="rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-xs">
        {t('whatsapp.cost')}
        {templates.data && ` ${t('whatsapp.limit', { count: templates.data.dailyLimit })}`}
      </p>

      <div className="grid gap-3 sm:grid-cols-2">
        {text('number', '106540352242922')}
        {text('business', '102290129340398')}
        {text('token', 'EAA…')}
        {text('secret', '••••••••')}
      </div>

      <fieldset className="space-y-2">
        <legend className="text-xs font-medium">{t('whatsapp.template.label')}</legend>
        <p className={small}>{t('whatsapp.template.hint')}</p>
        <div className="flex flex-wrap items-center gap-2">
          {found.length > 0 ? (
            <select
              aria-label={t('whatsapp.template.label')}
              className={`${selectCls} sm:w-auto sm:flex-1`}
              value={chosen ? keyOf(chosen) : ''}
              onChange={(e) => choose(e.target.value)}
            >
              <option value="" disabled>
                {t('whatsapp.template.choose')}
              </option>
              {found.map((one) => (
                <option key={keyOf(one)} value={keyOf(one)} disabled={one.problem !== ''}>
                  {one.name} ({one.language})
                  {one.problem !== '' && ` · ${t(`whatsapp.problem.${one.problem}`)}`}
                </option>
              ))}
            </select>
          ) : (
            value.template !== '' && (
              <span className="font-mono text-xs">
                {value.template} ({value.language})
              </span>
            )
          )}
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={templates.isPending}
            onClick={() =>
              templates.mutate({
                ...(ulid === null ? {} : { channel: ulid }),
                business: value.business.trim(),
                token: value.token.trim(),
              })
            }
          >
            {templates.isPending && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            {t('whatsapp.template.read')}
          </Button>
        </div>
        {templates.isError && (
          <p role="alert" className="text-[10px] text-destructive">
            {errorText(templates.error, t('whatsapp.template.failed'))}
          </p>
        )}
        {templates.isSuccess && found.length === 0 && (
          <p role="status" className={small}>
            {t('whatsapp.template.none')}
          </p>
        )}
        {problem('template')}
        {chosen && (
          <blockquote className="whitespace-pre-wrap rounded-md bg-muted p-2 text-xs">
            {chosen.body}
            {chosen.footer !== '' && (
              <span className="mt-1 block text-muted-foreground">{chosen.footer}</span>
            )}
          </blockquote>
        )}
        {variables.map((variable, i) => (
          <div key={variable} className="flex items-center gap-2">
            <Label htmlFor={`${id}-value-${i}`} className="w-28 truncate font-mono text-xs">
              {`{{${variable}}}`}
            </Label>
            <select
              id={`${id}-value-${i}`}
              className={selectCls}
              value={value.values[i] ?? ''}
              onChange={(e) =>
                change({ values: value.values.map((one, n) => (n === i ? e.target.value : one)) })
              }
            >
              {fills.map((fill) => (
                <option key={fill} value={fill}>
                  {t(`whatsapp.fill.${fill}`)}
                </option>
              ))}
            </select>
          </div>
        ))}
        {problem('values')}
      </fieldset>

      <fieldset className="space-y-2">
        <legend className="text-xs font-medium">{t('whatsapp.people.label')}</legend>
        <p className={small}>{t('whatsapp.people.hint')}</p>
        <ul className="space-y-2">
          {value.people.map((person, i) => (
            <li
              key={i}
              className="grid gap-2 rounded-md border p-2 sm:grid-cols-[1fr_1fr_1.5fr_auto]"
            >
              {(['phone', 'name', 'how'] as const).map((field) => (
                <Input
                  key={field}
                  aria-label={t(`whatsapp.people.${field}`)}
                  type={field === 'phone' ? 'tel' : 'text'}
                  autoComplete="off"
                  className="h-8 text-xs"
                  placeholder={t(`whatsapp.people.${field}Example`)}
                  value={person[field]}
                  onChange={(e) => setPerson(i, { [field]: e.target.value })}
                />
              ))}
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="justify-self-end"
                aria-label={t('whatsapp.people.remove', { who: person.name || person.phone })}
                onClick={() => change({ people: value.people.filter((_, n) => n !== i) })}
              >
                <Trash2 className="h-3.5 w-3.5" />
              </Button>
              {person.stopped && (
                <Badge variant="secondary" className="justify-self-start text-[10px]">
                  {t('whatsapp.people.stopped')}
                </Badge>
              )}
            </li>
          ))}
        </ul>
        {problem('people')}
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => change({ people: [...value.people, { phone: '', name: '', how: '' }] })}
        >
          <Plus className="h-3.5 w-3.5" /> {t('whatsapp.people.add')}
        </Button>
      </fieldset>
    </div>
  );
}
