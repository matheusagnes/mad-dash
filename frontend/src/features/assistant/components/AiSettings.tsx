/**
 * BYOK settings dialog — one row per provider (OpenRouter, MiniMax).
 *
 * Key handling is write-only by design: the server stores it encrypted and
 * only ever returns the last characters (`keySuffix`), so the input starts
 * empty and a saved key shows as `…1234`. The model picker is disabled until a
 * key exists, because the catalog endpoint proxies the provider API WITH that
 * key — hardcoding a model list in the bundle would go stale in weeks.
 *
 * OpenRouter's catalog is hundreds of entries, so its picker is the searchable
 * `command` palette; MiniMax's curated handful uses a plain select.
 */
import { Building2, Check, KeyRound, Loader2, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/shared/ui/command';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/shared/ui/select';
import {
  LLM_PROVIDERS,
  type LlmKeySummary,
  type LlmProvider,
  type OrgLlmKeySummary,
} from '../api';
import {
  useLlmKeys,
  useOrgLlmKeys,
  useProviderModels,
  useRemoveLlmKey,
  useRemoveOrgLlmKey,
  useSaveLlmKey,
  useSaveOrgLlmKey,
} from '../queries';

const PROVIDER_LABELS: Record<LlmProvider, string> = {
  openrouter: 'OpenRouter',
  minimax: 'MiniMax',
};

/** OpenRouter ships hundreds of models — that one needs a search box. */
const SEARCHABLE: Record<LlmProvider, boolean> = { openrouter: true, minimax: false };

function ModelPicker({
  provider,
  value,
  disabled,
  onChange,
}: {
  provider: LlmProvider;
  value: string | null;
  disabled: boolean;
  onChange: (model: string) => void;
}) {
  const { t } = useTranslation();
  const query = useProviderModels(provider, !disabled);
  const models = query.data ?? [];

  if (disabled) {
    return <p className="text-xs text-muted-foreground">{t('assistant:settings.modelNeedsKey')}</p>;
  }
  if (query.isPending) {
    return (
      <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <Loader2 className="h-3 w-3 animate-spin" aria-hidden />
        {t('assistant:settings.modelsLoading')}
      </p>
    );
  }
  if (query.isError) {
    const code = query.error instanceof ApiError ? query.error.code : 'ai.catalog_unavailable';
    return (
      <div className="flex items-center gap-2">
        <p className="text-xs text-destructive">{t(`errors:${code}`, { defaultValue: t('errors:ai.catalog_unavailable') })}</p>
        <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }

  if (!SEARCHABLE[provider]) {
    return (
      <Select value={value ?? undefined} onValueChange={onChange}>
        <SelectTrigger aria-label={t('assistant:settings.modelLabel')}>
          <SelectValue placeholder={t('assistant:settings.modelPlaceholder')} />
        </SelectTrigger>
        <SelectContent>
          {models.map((model) => (
            <SelectItem key={model.id} value={model.id}>
              {model.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    );
  }

  return (
    <Command className="rounded-md border border-border">
      <CommandInput placeholder={t('assistant:settings.modelSearch')} />
      <CommandList className="max-h-40">
        <CommandEmpty>{t('assistant:settings.modelsEmpty')}</CommandEmpty>
        <CommandGroup>
          {models.map((model) => (
            <CommandItem key={model.id} value={`${model.label} ${model.id}`} onSelect={() => onChange(model.id)}>
              <span className="flex-1 truncate">{model.label}</span>
              {value === model.id && <Check className="h-3.5 w-3.5" aria-hidden />}
            </CommandItem>
          ))}
        </CommandGroup>
      </CommandList>
    </Command>
  );
}

function ProviderRow({ provider, entry }: { provider: LlmProvider; entry: LlmKeySummary | undefined }) {
  const { t } = useTranslation();
  const save = useSaveLlmKey(provider);
  const remove = useRemoveLlmKey(provider);
  const [draft, setDraft] = useState('');
  const [failed, setFailed] = useState(false);

  const hasKey = entry?.hasKey === true;

  const saveKey = async () => {
    const key = draft.trim();
    if (key === '') return;
    setFailed(false);
    try {
      await save.mutateAsync({ key });
      setDraft('');
    } catch {
      setFailed(true);
    }
  };

  return (
    <section className="flex flex-col gap-2 border-b border-border pb-4 last:border-0 last:pb-0">
      <header className="flex items-center gap-2">
        <h3 className="text-sm font-semibold">{PROVIDER_LABELS[provider]}</h3>
        <span className="text-xs text-muted-foreground">
          {hasKey
            ? t('assistant:settings.keySet', { suffix: entry?.keySuffix ?? '' })
            : t('assistant:settings.keyMissing')}
        </span>
      </header>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`ai-key-${provider}`}>{t('assistant:settings.keyLabel')}</Label>
        <div className="flex items-center gap-1.5">
          <Input
            id={`ai-key-${provider}`}
            type="password"
            autoComplete="off"
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
            placeholder={t('assistant:settings.keyPlaceholder')}
          />
          <Button
            size="sm"
            onClick={() => void saveKey()}
            disabled={draft.trim() === '' || save.isPending}
          >
            {save.isPending ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <KeyRound className="h-3.5 w-3.5" />}
            {t('common:save')}
          </Button>
          {hasKey && (
            <Button
              size="sm"
              variant="outline"
              aria-label={t('assistant:settings.removeKey')}
              onClick={() => remove.mutate()}
              disabled={remove.isPending}
            >
              <Trash2 className="h-3.5 w-3.5" />
            </Button>
          )}
        </div>
        {failed && (
          <p className="text-xs text-destructive">{t('assistant:settings.keySaveFailed')}</p>
        )}
      </div>

      <div className="flex flex-col gap-1.5">
        <Label>{t('assistant:settings.modelLabel')}</Label>
        <ModelPicker
          provider={provider}
          value={entry?.defaultModel ?? null}
          disabled={!hasKey}
          onChange={(model) => save.mutate({ defaultModel: model })}
        />
        {entry?.defaultModel && (
          <p className="truncate text-[11px] text-muted-foreground">
            {t('assistant:settings.currentModel', { model: entry.defaultModel })}
          </p>
        )}
      </div>
    </section>
  );
}

/**
 * One provider row of the ORGANIZATION key. Deliberately flatter than the
 * personal row above: the model catalog endpoint proxies the PERSONAL key, so
 * the org model is typed as an id instead of picked from a list that would be
 * fetched with the wrong credentials.
 */
function OrgProviderRow({
  provider,
  entry,
}: {
  provider: LlmProvider;
  entry: OrgLlmKeySummary | undefined;
}) {
  const { t } = useTranslation();
  const save = useSaveOrgLlmKey(provider);
  const remove = useRemoveOrgLlmKey(provider);
  const [keyDraft, setKeyDraft] = useState('');
  const [modelDraft, setModelDraft] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);

  const hasKey = entry?.hasKey === true;
  const model = modelDraft ?? entry?.defaultModel ?? '';
  const modelChanged = model.trim() !== (entry?.defaultModel ?? '');
  const nothingToSave = keyDraft.trim() === '' && !modelChanged;

  const submit = async () => {
    if (nothingToSave) return;
    setFailed(false);
    try {
      await save.mutateAsync({
        ...(keyDraft.trim() !== '' ? { key: keyDraft.trim() } : {}),
        ...(modelChanged ? { defaultModel: model.trim() } : {}),
      });
      setKeyDraft('');
      setModelDraft(null);
    } catch {
      setFailed(true);
    }
  };

  return (
    <div className="flex flex-col gap-2 rounded-md border border-border p-3">
      <header className="flex items-center gap-2">
        <h4 className="text-xs font-semibold">{PROVIDER_LABELS[provider]}</h4>
        <span className="text-[11px] text-muted-foreground">
          {hasKey
            ? t('embedAssistant:orgKey.keySet', { suffix: entry?.keySuffix ?? '' })
            : t('embedAssistant:orgKey.keyMissing')}
        </span>
      </header>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`org-ai-key-${provider}`} className="text-xs">
          {t('embedAssistant:orgKey.keyLabel')}
        </Label>
        <Input
          id={`org-ai-key-${provider}`}
          type="password"
          autoComplete="off"
          className="h-8 text-xs"
          value={keyDraft}
          onChange={(event) => setKeyDraft(event.target.value)}
          placeholder={t('embedAssistant:orgKey.keyPlaceholder')}
        />
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`org-ai-model-${provider}`} className="text-xs">
          {t('embedAssistant:orgKey.modelLabel')}
        </Label>
        <Input
          id={`org-ai-model-${provider}`}
          className="h-8 font-mono text-xs"
          value={model}
          onChange={(event) => setModelDraft(event.target.value)}
          placeholder={t('embedAssistant:orgKey.modelPlaceholder')}
        />
      </div>

      <div className="flex items-center gap-1.5">
        <Button size="sm" onClick={() => void submit()} disabled={nothingToSave || save.isPending}>
          {save.isPending ? (
            <Loader2 className="h-3.5 w-3.5 animate-spin" />
          ) : (
            <KeyRound className="h-3.5 w-3.5" />
          )}
          {t('common:save')}
        </Button>
        {hasKey && (
          <Button
            size="sm"
            variant="outline"
            aria-label={t('embedAssistant:orgKey.remove', {
              provider: PROVIDER_LABELS[provider],
            })}
            onClick={() => remove.mutate()}
            disabled={remove.isPending}
          >
            <Trash2 className="h-3.5 w-3.5" />
          </Button>
        )}
      </div>

      {failed && (
        <p className="text-xs text-destructive">{t('embedAssistant:orgKey.saveFailed')}</p>
      )}
    </div>
  );
}

/**
 * The organization's key, admin-only.
 *
 * It sits BELOW the personal section because the two answer different
 * questions: the personal key pays for the chat of whoever is typing, this one
 * pays for what the organization serves to other people — the embedded
 * assistant on embeds/public links, and the scheduled AI digests. The month's
 * spend is rendered here rather than in Settings › Uso for the same reason:
 * "which key funds this" and "how much of the cap is gone" is one question.
 */
function OrgKeySection() {
  const { t } = useTranslation();
  const { isAdmin, isPending: rolePending } = useCurrentRole();
  const query = useOrgLlmKeys(isAdmin);

  // Never a security boundary — the endpoints are `org.role:admin` server-side.
  if (rolePending || !isAdmin) return null;

  const usage = query.data?.usage ?? null;
  const uncapped =
    usage !== null && (usage.embedAssistant.remaining === -1 || usage.embedAssistant.limit <= 0);

  return (
    <section className="flex flex-col gap-2 border-t border-border pt-4">
      <header className="flex items-center gap-2">
        <Building2 className="h-3.5 w-3.5 text-muted-foreground" aria-hidden />
        <h3 className="text-sm font-semibold">{t('embedAssistant:orgKey.title')}</h3>
      </header>
      <p className="text-xs text-muted-foreground">{t('embedAssistant:orgKey.description')}</p>

      {query.data?.embedAssistantEnabled === false && (
        <p className="text-xs text-amber-600 dark:text-amber-500">
          {t('embedAssistant:orgKey.disabled')}
        </p>
      )}

      {query.isPending && (
        <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <Loader2 className="h-3 w-3 animate-spin" aria-hidden />
          {t('embedAssistant:orgKey.loading')}
        </p>
      )}

      {query.isError && (
        <div className="flex items-center gap-2">
          <p className="text-xs text-destructive">{t('embedAssistant:orgKey.loadFailed')}</p>
          <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}

      {usage !== null && (
        <div className="rounded-md bg-secondary/40 p-2 text-[11px] text-muted-foreground">
          <p>{t('embedAssistant:orgKey.usagePeriod', { period: usage.period })}</p>
          <p>
            {uncapped
              ? t('embedAssistant:orgKey.usageUncapped', { used: usage.embedAssistant.used })
              : t('embedAssistant:orgKey.usage', {
                  used: usage.embedAssistant.used,
                  limit: usage.embedAssistant.limit,
                })}
          </p>
          <p>{t('embedAssistant:orgKey.usageDigest', { used: usage.digest.used })}</p>
        </div>
      )}

      {query.isSuccess &&
        LLM_PROVIDERS.map((provider) => (
          <OrgProviderRow
            key={provider}
            provider={provider}
            entry={query.data.keys.find((entry) => entry.provider === provider)}
          />
        ))}

      {query.isSuccess && query.data.keys.every((entry) => !entry.hasKey) && (
        <p className="text-[11px] text-muted-foreground">{t('embedAssistant:orgKey.empty')}</p>
      )}
    </section>
  );
}

export function AiSettings({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { t } = useTranslation();
  const keys = useLlmKeys(open);
  const entries = keys.data ?? [];

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t('assistant:settings.title')}</DialogTitle>
          <DialogDescription>{t('assistant:settings.description')}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-4">
          {LLM_PROVIDERS.map((provider) => (
            <ProviderRow
              key={provider}
              provider={provider}
              entry={entries.find((entry) => entry.provider === provider)}
            />
          ))}
          <OrgKeySection />
        </div>
      </DialogContent>
    </Dialog>
  );
}
