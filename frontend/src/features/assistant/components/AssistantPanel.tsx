/** Settings › Assistant: what an administrator decides for everybody. */
import { type FormEvent, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Trash2, Upload } from 'lucide-react';
import { LoadFailed } from '@/features/account/LoadFailed';
import { brandApi } from '@/features/brand/api';
import { preparePicture } from '@/features/brand/prepare-picture';
import { problemOf } from '@/features/brand/problem';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import {
  LIMITED,
  type AssistantLimits,
  type AssistantSettingsPatch,
  type AssistantSettingsResult,
} from '../api';
import { useAssistantSettings, useUpdateAssistantSettings } from '../queries';
import { AccountForm } from './AccountForm';
import { AssistantIcon } from './AssistantIcon';
import { ReviewsPanel } from './ReviewsPanel';
import { UsagePanel } from './UsagePanel';

const textareaClass =
  'min-h-28 w-full rounded-md border border-input bg-background px-3 py-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

export function AssistantPanel() {
  const { t } = useTranslation('assistant');
  const query = useAssistantSettings();

  return (
    <div className="flex flex-col gap-8">
      <section className="flex flex-col gap-4">
        <Heading title={t('organization.account.title')} hint={t('organization.account.hint')} />
        <div className="rounded-lg border border-border p-4 sm:max-w-xl">
          <AccountForm owner="organization" />
        </div>
      </section>
      {query.isPending ? (
        <Skeleton className="h-64 w-full" />
      ) : query.isError ? (
        <LoadFailed retry={() => void query.refetch()} />
      ) : (
        <>
          <Face result={query.data} />
          <Instructions result={query.data} />
          <Trusted result={query.data} />
          <Limits result={query.data} />
          <UsagePanel limits={query.data.settings.limits} />
          <Reading result={query.data} />
        </>
      )}
    </div>
  );
}

function Heading({ title, hint }: { title: string; hint: string }) {
  return (
    <header>
      <h3 className="text-base font-semibold">{title}</h3>
      <p className="max-w-prose text-sm text-muted-foreground">{hint}</p>
    </header>
  );
}

/** Saves a part of the settings, and tells how it went. */
function useSave() {
  const { t } = useTranslation('assistant');
  const update = useUpdateAssistantSettings();
  const [problem, setProblem] = useState<string | null>(null);
  const save = async (patch: AssistantSettingsPatch): Promise<boolean> => {
    setProblem(null);
    try {
      await update.mutateAsync(patch);
      toast.success(t('organization.saved'));
      return true;
    } catch (error) {
      setProblem(problemOf(error, t));
      return false;
    }
  };
  return { save, problem, setProblem, isSaving: update.isPending };
}

function Problem({ text }: { text: string | null }) {
  return text === null ? null : (
    <p role="alert" className="text-sm text-destructive">
      {text}
    </p>
  );
}

function Face({ result: { settings } }: { result: AssistantSettingsResult }) {
  const { t } = useTranslation('assistant');
  const id = useId();
  const { save, problem, setProblem, isSaving } = useSave();
  const [name, setName] = useState(settings.name);
  const [sending, setSending] = useState(false);
  const picker = useRef<HTMLInputElement>(null);
  const isBusy = isSaving || sending;

  const send = async (file: File) => {
    setSending(true);
    try {
      const sent = await brandApi.sendFile(await preparePicture(file), 'picture');
      await save({ icon: sent.ulid });
    } catch (error) {
      setProblem(problemOf(error, t));
    } finally {
      setSending(false);
    }
  };

  return (
    <section className="flex flex-col gap-4">
      <Heading title={t('organization.face.title')} hint={t('organization.face.hint')} />
      <form
        className="flex flex-col gap-4 rounded-lg border border-border p-4 sm:max-w-xl"
        onSubmit={(event) => {
          event.preventDefault();
          void save({ name: name.trim() });
        }}
      >
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-name`}>{t('organization.face.name')}</Label>
          <Input
            id={`${id}-name`}
            value={name}
            maxLength={40}
            placeholder={t('title')}
            onChange={(event) => setName(event.target.value)}
          />
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <AssistantIcon face={settings.face} className="h-8 w-8" />
          <span className="text-sm">{t('organization.face.icon')}</span>
          <input
            ref={picker}
            type="file"
            hidden
            accept="image/png,image/jpeg,image/svg+xml,image/webp"
            aria-label={t('organization.face.icon')}
            onChange={(event) => {
              const file = event.target.files?.[0];
              event.target.value = '';
              if (file) void send(file);
            }}
          />
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={isBusy}
            onClick={() => picker.current?.click()}
          >
            <Upload aria-hidden className="h-4 w-4" />
            {t('organization.face.choose')}
          </Button>
          {settings.icon !== null && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={isBusy}
              aria-label={t('organization.face.removeIcon')}
              onClick={() => void save({ icon: null })}
            >
              <Trash2 aria-hidden className="h-4 w-4" />
            </Button>
          )}
        </div>
        <Problem text={problem} />
        <Button
          type="submit"
          size="sm"
          className="self-start"
          disabled={isBusy || name.trim() === settings.name}
        >
          {t('common:save')}
        </Button>
      </form>
    </section>
  );
}

function Instructions({ result }: { result: AssistantSettingsResult }) {
  const { t } = useTranslation('assistant');
  const { settings } = result;
  const { save, problem, isSaving } = useSave();
  const [team, setTeam] = useState(settings.instructions);
  const [visitors, setVisitors] = useState(settings.visitorInstructions);
  const isChanged =
    team.trim() !== settings.instructions || visitors.trim() !== settings.visitorInstructions;

  return (
    <section className="flex flex-col gap-4">
      <Heading
        title={t('organization.instructions.title')}
        hint={t('organization.instructions.hint')}
      />
      <form
        className="flex flex-col gap-4 rounded-lg border border-border p-4"
        onSubmit={(event: FormEvent) => {
          event.preventDefault();
          void save({ instructions: team.trim(), visitorInstructions: visitors.trim() });
        }}
      >
        <LongText
          label={t('organization.instructions.team')}
          hint={t('organization.instructions.teamHint')}
          value={team}
          most={result.maxInstructions}
          onChange={setTeam}
        />
        <LongText
          label={t('organization.instructions.visitors')}
          hint={t('organization.instructions.visitorsHint')}
          value={visitors}
          most={result.maxVisitorInstructions}
          onChange={setVisitors}
        />
        <Problem text={problem} />
        <Button type="submit" size="sm" className="self-start" disabled={isSaving || !isChanged}>
          {t('common:save')}
        </Button>
      </form>
    </section>
  );
}

function LongText({
  label,
  hint,
  value,
  most,
  onChange,
}: {
  label: string;
  hint: string;
  value: string;
  most: number;
  onChange: (text: string) => void;
}) {
  const id = useId();
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <textarea
        id={id}
        className={textareaClass}
        value={value}
        maxLength={most}
        aria-describedby={`${id}-hint`}
        onChange={(event) => onChange(event.target.value)}
      />
      <p
        id={`${id}-hint`}
        className="flex flex-wrap justify-between gap-x-4 text-xs text-muted-foreground"
      >
        <span>{hint}</span>
        <span className="tabular-nums">
          {value.length}/{most}
        </span>
      </p>
    </div>
  );
}

const textOf = (limits: AssistantLimits) =>
  Object.fromEntries(LIMITED.map((name) => [name, String(limits[name] ?? '')])) as Record<
    (typeof LIMITED)[number],
    string
  >;

function Limits({ result }: { result: AssistantSettingsResult }) {
  const { t, i18n } = useTranslation('assistant');
  const id = useId();
  const { settings } = result;
  const { save, problem, isSaving } = useSave();
  const [limits, setLimits] = useState(textOf(settings.limits));
  const saved = textOf(settings.limits);
  const isChanged = LIMITED.some((name) => limits[name] !== saved[name]);

  return (
    <section className="flex flex-col gap-4">
      <Heading title={t('organization.limits.title')} hint={t('organization.limits.hint')} />
      <div className="flex flex-col gap-4 rounded-lg border border-border p-4">
        <Choice
          label={t('organization.sharesKey')}
          hint={t('organization.sharesKeyHint')}
          checked={settings.sharesKey}
          disabled={isSaving}
          onChange={(sharesKey) => void save({ sharesKey })}
        />
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            void save({
              limits: Object.fromEntries(
                LIMITED.map((name) => [name, limits[name] === '' ? null : Number(limits[name])]),
              ),
            });
          }}
        >
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {LIMITED.map((name) => (
              <div key={name} className="flex flex-col gap-1.5">
                <Label htmlFor={`${id}-${name}`}>{t(`organization.limits.${name}`)}</Label>
                <Input
                  id={`${id}-${name}`}
                  type="number"
                  min={0}
                  max={1_000_000}
                  step={1}
                  inputMode="numeric"
                  placeholder={t('organization.limits.none')}
                  value={limits[name]}
                  onChange={(event) => setLimits({ ...limits, [name]: event.target.value })}
                />
              </div>
            ))}
          </div>
          <div className="flex flex-col gap-1 text-xs text-muted-foreground">
            <p>{t('organization.limits.groupsHint')}</p>
            {!result.visitorsMayAsk ? (
              <p>{t('organization.limits.visitorsOff')}</p>
            ) : (
              result.installationMonthly > 0 && (
                <p>
                  {t('organization.limits.installation', {
                    limit: result.installationMonthly.toLocaleString(i18n.language),
                  })}
                </p>
              )
            )}
          </div>
          <Problem text={problem} />
          <Button type="submit" size="sm" className="self-start" disabled={isSaving || !isChanged}>
            {t('common:save')}
          </Button>
        </form>
      </div>
    </section>
  );
}

function Choice({
  label,
  hint,
  checked,
  disabled,
  onChange,
}: {
  label: string;
  hint: string;
  checked: boolean;
  disabled: boolean;
  onChange: (checked: boolean) => void;
}) {
  const id = useId();
  return (
    <div className="flex items-start gap-3">
      <div className="min-w-0 flex-1">
        <Label htmlFor={id}>{label}</Label>
        <p id={`${id}-hint`} className="max-w-prose text-sm text-muted-foreground">
          {hint}
        </p>
      </div>
      <Switch
        id={id}
        aria-describedby={`${id}-hint`}
        checked={checked}
        disabled={disabled}
        onCheckedChange={onChange}
      />
    </div>
  );
}

function Trusted({ result: { settings } }: { result: AssistantSettingsResult }) {
  const { t } = useTranslation('assistant');
  const { save, problem, isSaving } = useSave();

  return (
    <section className="flex flex-col gap-4">
      <Heading title={t('organization.verified.title')} hint={t('organization.verified.hint')} />
      <div className="rounded-lg border border-border p-4">
        <Choice
          label={t('organization.verified.only')}
          hint={t('organization.verified.onlyHint')}
          checked={settings.onlyVerified}
          disabled={isSaving}
          onChange={(onlyVerified) => void save({ onlyVerified })}
        />
        <Problem text={problem} />
      </div>
    </section>
  );
}

function Reading({ result: { settings } }: { result: AssistantSettingsResult }) {
  const { t } = useTranslation('assistant');
  const { save, problem, isSaving } = useSave();

  return (
    <section className="flex flex-col gap-4">
      <Heading title={t('reviews.title')} hint={t('reviews.hint')} />
      <div className="rounded-lg border border-border p-4">
        <Choice
          label={t('reviews.readable')}
          hint={t('reviews.readableHint')}
          checked={settings.readable}
          disabled={isSaving}
          onChange={(readable) => void save({ readable })}
        />
        <Problem text={problem} />
      </div>
      {settings.readableSince !== null && (
        <ReviewsPanel key={settings.readableSince} since={settings.readableSince} />
      )}
    </section>
  );
}
