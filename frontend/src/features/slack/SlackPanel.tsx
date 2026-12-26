import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCopy } from '@/lib/clipboard';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import { useRemoveSlack, useSaveSlack, useSlackApp, type SlackApp } from './api';

/** Settings › Assistant, for administrators: the app of the organization in Slack. */
export function SlackPanel() {
  const { t } = useTranslation('slack');
  const query = useSlackApp();
  return (
    <section aria-labelledby="slack-title" className="flex flex-col gap-4">
      <header>
        <h3 id="slack-title" className="text-base font-semibold">
          {t('title')}
        </h3>
        <p className="max-w-3xl text-sm text-muted-foreground">{t('hint')}</p>
      </header>
      {query.isPending && <Skeleton className="h-24 w-full" />}
      {query.isError && (
        <p role="alert" className="text-sm text-destructive">
          {t('failed')}
        </p>
      )}
      {query.data &&
        (query.data.team === null ? <Connect app={query.data} /> : <Connected app={query.data} />)}
    </section>
  );
}

function useProblem(error: unknown): string | null {
  const { t } = useTranslation('slack');
  if (!error) return null;
  if (error instanceof ApiError && error.code === 'ai.slack_refused')
    return t('refused', { reason: String(error.details?.reason ?? '') });
  return t('notSaved');
}

function Connect({ app }: { app: SlackApp }) {
  const { t } = useTranslation('slack');
  const id = useId();
  const save = useSaveSlack();
  const problem = useProblem(save.error);
  const { copied, copy } = useCopy();
  const [token, setToken] = useState('');
  const [signingSecret, setSigningSecret] = useState('');

  return (
    <form
      className="flex flex-col gap-4 rounded-lg border border-border p-4 sm:max-w-xl"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate({
          token: token.trim(),
          signingSecret: signingSecret.trim(),
          inChannels: false,
        });
      }}
    >
      <ol className="flex list-decimal flex-col gap-2 pl-5 text-sm">
        <li>
          {t('steps.manifest')}{' '}
          <button type="button" className="underline" onClick={() => void copy(app.manifest)}>
            {t(copied ? 'copied' : 'copyManifest')}
          </button>
        </li>
        <li>
          {t('steps.create')}{' '}
          <a
            className="underline"
            href="https://api.slack.com/apps?new_app=1"
            target="_blank"
            rel="noreferrer"
          >
            api.slack.com/apps
          </a>
        </li>
        <li>{t('steps.install')}</li>
      </ol>
      {(
        [
          ['token', token, setToken],
          ['signingSecret', signingSecret, setSigningSecret],
        ] as const
      ).map(([name, value, change]) => (
        <div key={name} className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-${name}`}>{t(name)}</Label>
          <Input
            id={`${id}-${name}`}
            type="password"
            autoComplete="off"
            required
            value={value}
            onChange={(event) => change(event.target.value)}
          />
        </div>
      ))}
      {problem && (
        <p role="alert" className="text-sm text-destructive">
          {problem}
        </p>
      )}
      <Button type="submit" size="sm" className="self-start" disabled={save.isPending}>
        {t(save.isPending ? 'connecting' : 'connect')}
      </Button>
    </form>
  );
}

function Connected({ app }: { app: SlackApp }) {
  const { t } = useTranslation('slack');
  const id = useId();
  const save = useSaveSlack();
  const remove = useRemoveSlack();
  const problem = useProblem(save.error ?? remove.error);
  const [isAsking, setAsking] = useState(false);

  return (
    <div className="flex flex-col gap-4 rounded-lg border border-border p-4 sm:max-w-xl">
      <p className="text-sm">{t('connected', { team: app.team })}</p>
      <div className="flex items-start justify-between gap-4">
        <div>
          <Label htmlFor={`${id}-channels`}>{t('inChannels')}</Label>
          <p id={`${id}-hint`} className="text-sm text-muted-foreground">
            {t('inChannelsHint')}
          </p>
        </div>
        <Switch
          id={`${id}-channels`}
          aria-describedby={`${id}-hint`}
          checked={app.inChannels}
          disabled={save.isPending}
          onCheckedChange={(inChannels) => save.mutate({ inChannels })}
        />
      </div>
      {problem && (
        <p role="alert" className="text-sm text-destructive">
          {problem}
        </p>
      )}
      {isAsking ? (
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <p className="basis-full">{t('removeHint')}</p>
          <Button
            size="sm"
            variant="destructive"
            disabled={remove.isPending}
            onClick={() => remove.mutate(undefined)}
          >
            {t('remove')}
          </Button>
          <Button size="sm" variant="ghost" onClick={() => setAsking(false)}>
            {t('common:cancel')}
          </Button>
        </div>
      ) : (
        <Button size="sm" variant="outline" className="self-start" onClick={() => setAsking(true)}>
          {t('remove')}
        </Button>
      )}
    </div>
  );
}
