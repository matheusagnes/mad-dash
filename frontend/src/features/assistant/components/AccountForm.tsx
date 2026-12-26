/**
 * The accounts at the providers of models, of a person or of the organization: which one is in
 * use, its key, where it is, its models, and what they can do.
 *
 * The key goes in and never comes back: a saved one shows as its last characters.
 */
import { CheckCircle2, Loader2, Trash2, TriangleAlert } from 'lucide-react';
import { type FormEvent, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import {
  assistantApi,
  type AccountOwner,
  type LlmAccount,
  type LlmAccountChange,
  type LlmProvider,
  type LlmTrial,
} from '../api';
import { useAccounts, useProviderModels, useRemoveAccount, useSaveAccount } from '../queries';

export const PROVIDER_LABELS: Record<LlmProvider, string> = {
  openrouter: 'OpenRouter',
  anthropic: 'Anthropic',
  openai: 'OpenAI',
  gemini: 'Google Gemini',
  azure: 'Azure OpenAI',
  bedrock: 'Amazon Bedrock',
  minimax: 'MiniMax',
  compatible: '',
};

const selectClass =
  'h-10 w-full rounded-md border border-input bg-background px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

export function AccountForm({ owner, enabled = true }: { owner: AccountOwner; enabled?: boolean }) {
  const { t } = useTranslation('assistant');
  const id = useId();
  const accounts = useAccounts(owner, enabled);
  const [picked, setPicked] = useState<LlmProvider | null>(null);

  if (accounts.isPending) return <Skeleton className="h-48 w-full" />;
  if (accounts.isError) {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
        {t('account.loadFailed')}
        <Button variant="outline" size="sm" onClick={() => void accounts.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  const nameOf = (provider: LlmProvider) =>
    PROVIDER_LABELS[provider] || t('account.compatible');
  const shown =
    accounts.data.find((account) => account.provider === picked) ??
    accounts.data.find((account) => account.inUse) ??
    accounts.data[0];
  if (shown === undefined) return null;

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-provider`}>{t('account.provider')}</Label>
        <select
          id={`${id}-provider`}
          className={selectClass}
          value={shown.provider}
          onChange={(event) => setPicked(event.target.value as LlmProvider)}
        >
          {accounts.data.map((account) => (
            <option key={account.provider} value={account.provider}>
              {nameOf(account.provider)}
              {account.inUse
                ? ` (${t('account.inUse')})`
                : account.ready
                  ? ` (${t('account.saved')})`
                  : ''}
            </option>
          ))}
        </select>
      </div>
      <Account
        key={shown.provider}
        owner={owner}
        account={shown}
        name={nameOf(shown.provider)}
      />
    </div>
  );
}

function Account({
  owner,
  account,
  name,
}: {
  owner: AccountOwner;
  account: LlmAccount;
  name: string;
}) {
  const { t } = useTranslation('assistant');
  const id = useId();
  const save = useSaveAccount(owner, account.provider);
  const remove = useRemoveAccount(owner, account.provider);
  const [key, setKey] = useState('');
  const [place, setPlace] = useState(account.place);
  const [model, setModel] = useState(account.defaultModel ?? '');
  const [small, setSmall] = useState(account.smallModel ?? '');
  const [trials, setTrials] = useState<LlmTrial[] | null>(null);
  const [testing, setTesting] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  // The list needs the key of the person, so the organization types the name.
  const lists = owner === 'person' && account.listsModels && account.ready;
  const models = useProviderModels(account.provider, lists);

  const change: LlmAccountChange = {
    ...(key.trim() !== '' ? { key: key.trim() } : {}),
    ...(account.asks !== '' && place.trim() !== account.place ? { place: place.trim() } : {}),
    ...(model.trim() !== (account.defaultModel ?? '') ? { defaultModel: model.trim() } : {}),
    ...(small.trim() !== (account.smallModel ?? '') ? { smallModel: small.trim() } : {}),
  };
  const isChanged = Object.keys(change).length > 0;
  const isBusy = save.isPending || remove.isPending || testing;
  const exists = account.hasKey || account.place !== '' || account.defaultModel !== null;
  const losesKey = account.hasKey && change.place !== undefined && change.key === undefined;

  const attempt = async (work: () => Promise<unknown>) => {
    setProblem(null);
    try {
      await work();
    } catch (error) {
      setProblem(problemOf(error, account, t));
    }
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!isChanged || isBusy) return;
    setTrials(null);
    void attempt(async () => {
      await save.mutateAsync(change);
      setKey('');
    });
  };
  const test = async () => {
    setTesting(true);
    setTrials(null);
    await attempt(async () => setTrials(await assistantApi.testAccount(owner, account.provider)));
    setTesting(false);
  };

  return (
    <form className="flex flex-col gap-4" aria-label={name} onSubmit={submit}>
      {account.asks !== '' && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-place`}>{t(`account.place.${account.asks}.label`)}</Label>
          <Input
            id={`${id}-place`}
            value={place}
            maxLength={300}
            autoComplete="off"
            aria-describedby={`${id}-place-hint`}
            placeholder={
              account.asks === 'region'
                ? 'us-east-1'
                : account.provider === 'azure'
                  ? 'https://example.openai.azure.com'
                  : 'https://models.example.com/v1'
            }
            onChange={(event) => setPlace(event.target.value)}
          />
          <p id={`${id}-place-hint`} className="text-xs text-muted-foreground">
            {t(losesKey ? 'account.place.losesKey' : `account.place.${account.asks}.hint`)}
          </p>
        </div>
      )}

      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-key`}>
          {t(account.keyless ? 'account.optionalKey' : 'account.key')}
        </Label>
        <Input
          id={`${id}-key`}
          type="password"
          autoComplete="off"
          value={key}
          maxLength={400}
          placeholder={
            account.hasKey
              ? t('account.keySet', { suffix: account.keySuffix })
              : t('account.keyPlaceholder')
          }
          onChange={(event) => setKey(event.target.value)}
        />
      </div>

      <ModelField
        id={`${id}-model`}
        label={t('account.model')}
        hint={t(account.provider === 'azure' ? 'account.deploymentHint' : 'account.modelHint')}
        value={model}
        onChange={setModel}
        options={models.data}
      />
      <ModelField
        id={`${id}-small`}
        label={t('account.smallModel')}
        hint={t('account.smallModelHint')}
        value={small}
        onChange={setSmall}
        options={models.data}
      />
      {models.isError && (
        <p className="text-xs text-muted-foreground">{t('account.modelsFailed')}</p>
      )}

      {problem !== null && (
        <p role="alert" className="text-sm text-destructive">
          {problem}
        </p>
      )}

      <div className="flex flex-wrap gap-2">
        <Button type="submit" size="sm" disabled={!isChanged || isBusy}>
          {save.isPending && <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden />}
          {t('common:save')}
        </Button>
        {account.ready && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={isBusy || isChanged}
            onClick={() => void test()}
          >
            {testing && <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden />}
            {t(testing ? 'account.testing' : 'account.test')}
          </Button>
        )}
        {account.ready && !account.inUse && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={isBusy}
            onClick={() => void attempt(() => save.mutateAsync({ use: true }))}
          >
            {t('account.use')}
          </Button>
        )}
        {exists && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            aria-label={t('account.remove', { provider: name })}
            disabled={isBusy}
            onClick={() =>
              void attempt(async () => {
                await remove.mutateAsync();
                setTrials(null);
                setPlace('');
                setModel('');
                setSmall('');
              })
            }
          >
            <Trash2 className="h-3.5 w-3.5" aria-hidden />
          </Button>
        )}
      </div>

      <ul aria-live="polite" className="flex flex-col gap-2 text-sm">
        {trials?.map((trial) => <TrialResult key={trial.model} trial={trial} />)}
      </ul>
    </form>
  );
}

function ModelField({
  id,
  label,
  hint,
  value,
  onChange,
  options = [],
}: {
  id: string;
  label: string;
  hint: string;
  value: string;
  onChange: (model: string) => void;
  options?: { id: string; label: string }[];
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        list={`${id}-options`}
        value={value}
        maxLength={200}
        autoComplete="off"
        spellCheck={false}
        aria-describedby={`${id}-hint`}
        onChange={(event) => onChange(event.target.value)}
      />
      <datalist id={`${id}-options`}>
        {options.map((option) => (
          <option key={option.id} value={option.id}>
            {option.label}
          </option>
        ))}
      </datalist>
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        {hint}
      </p>
    </div>
  );
}

function TrialResult({ trial }: { trial: LlmTrial }) {
  const { t } = useTranslation('assistant');
  const good = trial.answers && trial.tools;
  const Icon = good ? CheckCircle2 : TriangleAlert;
  return (
    <li className="flex items-start gap-2">
      <Icon
        aria-hidden
        className={
          good
            ? 'mt-0.5 h-4 w-4 shrink-0 text-[var(--pos)]'
            : 'mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-500'
        }
      />
      <span className="min-w-0 break-words">
        {trial.model !== '' && <span className="font-medium">{trial.model}: </span>}
        {trial.answers
          ? t(trial.tools ? 'account.trial.good' : 'account.trial.noTools')
          : t(`account.problems.${trial.problem ?? 'unavailable'}`, {
              defaultValue: t('account.problems.unavailable'),
            })}
      </span>
    </li>
  );
}

type Say = (key: string, options?: Record<string, unknown>) => string;

function problemOf(error: unknown, account: LlmAccount, t: Say): string {
  if (error instanceof ApiError) {
    const place = error.details?.place;
    if (Array.isArray(place)) {
      const reason = place.find((one) => one === 'private' || one === 'insecure');
      return reason !== undefined
        ? t(`account.place.${reason}`)
        : t(`account.place.${account.asks || 'address'}.wrong`);
    }
    if (Array.isArray(error.details?.key)) return t('account.keyWrong');
    if (error.code === 'auth.forbidden') return t('account.place.forbidden');
    if (error.code === 'rate_limit.exceeded') return t('account.problems.too_many_requests');
  }
  return t('account.saveFailed');
}
