// Embed manager (published dashboards only): mints a scoped embed JWT
// (POST /dashboards/{ulid}/embed-token with TTL, locked params, allowed
// filter keys, latest-vs-pinned) and renders the copy-paste host snippet.
// Below, the active token list with one-click revoke (DELETE
// /embed-tokens/{jti}). The user's session PAT NEVER appears in the snippet —
// hosts must mint tokens server-side. Mount only while open.
import { Copy, Download, Loader2, Plus, ShieldOff, Sparkles, Target, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ReaderChoice } from '@/features/customers/ReaderChoice';
import { useWriteTargets } from '@/features/writes/queries';
import { ApiError } from '@/lib/http';
import { errorText } from '@/lib/error-text';
import { HelpHint } from '@/features/help/components/HelpHint';
import { useMayDownload } from '@/features/downloads/api';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { embedSnippet } from '../lib/embed-snippet';
import { isTextItem, normalizeDoc } from '../lib/layout';
import {
  useCreateEmbedToken,
  useEmbedTokens,
  usePublishedCards,
  useRevokeEmbedToken,
} from '../queries';
import { CardChoice } from './CardChoice';
import {
  type Dashboard,
  EMBED_ABILITIES,
  type EmbedAbility,
  type EmbedTokenPayload,
} from '../types';

const TTL_OPTIONS = [900, 3600, 86400, 604800] as const;

interface ParamRow {
  key: string;
  value: string;
}

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  dashboard: Dashboard;
}

export function EmbedModal({ open, onOpenChange, dashboard }: Props) {
  const { t, i18n } = useTranslation('dash');
  const { t: tAi } = useTranslation('embedAssistant');

  const [ttl, setTtl] = useState<number>(3600);
  const [subject, setSubject] = useState('');
  const [paramRows, setParamRows] = useState<ParamRow[]>([]);
  const [allowed, setAllowed] = useState<Set<string>>(() => new Set());
  const [latest, setLatest] = useState(false);
  // Off by default on purpose: the embedded assistant answers on the
  // ORGANIZATION's AI key, so turning it on is a spend decision.
  const [ai, setAi] = useState(false);
  const mayDownload = useMayDownload();
  const [wantsDownloads, setDownloads] = useState(true);
  const downloads = wantsDownloads && mayDownload;
  const [goals, setGoals] = useState(false);
  const [writes, setWrites] = useState<string[]>([]);
  const targets = useWriteTargets(dashboard.layout !== undefined);
  // The layout is what is on the screen, and the server looks at what is published.
  const writable = (targets.data ?? []).filter(({ ulid }) =>
    normalizeDoc(dashboard.layout).items.some((item) => isTextItem(item) && item.write === ulid),
  );
  const [can, setCan] = useState<EmbedAbility[]>([]);
  const cards = usePublishedCards(dashboard.ulid, dashboard.publishedVersion ?? null);
  const [card, setCard] = useState<string | null>(null);
  const [customer, setCustomer] = useState('');
  const [snippet, setSnippet] = useState<string | null>(null);
  const [readsOthers, setReadsOthers] = useState<string[]>([]);

  const tokensQuery = useEmbedTokens(dashboard.ulid, open);
  const createMutation = useCreateEmbedToken(dashboard.ulid);
  const revokeMutation = useRevokeEmbedToken(dashboard.ulid);

  const setParam = (index: number, patch: Partial<ParamRow>) =>
    setParamRows((rows) => rows.map((row, i) => (i === index ? { ...row, ...patch } : row)));

  const toggleAllowed = (key: string) =>
    setAllowed((current) => {
      const next = new Set(current);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });

  const generate = () => {
    const params = Object.fromEntries(
      paramRows.filter((row) => row.key.trim() !== '').map((row) => [row.key.trim(), row.value]),
    );
    const payload: EmbedTokenPayload = {
      ttl,
      ...(card === null ? {} : { widget: card }),
      ...(customer === '' ? {} : { customerUlid: customer }),
      ...(subject.trim() ? { subject: subject.trim() } : {}),
      ...(Object.keys(params).length > 0 ? { params } : {}),
      ...(allowed.size > 0 ? { allow: [...allowed] } : {}),
      ...(latest ? { latest: true } : {}),
      ...(ai ? { ai: true } : {}),
      downloads,
      ...(goals ? { goals: true } : {}),
      ...(writes.length > 0 && card === null ? { writes } : {}),
      ...(can.length > 0 ? { can } : {}),
    };
    createMutation.mutate(payload, {
      onSuccess: ({ token, readsOthers: cards }) => {
        setReadsOthers(cards ?? []);
        const embedOrigin = import.meta.env.VITE_EMBED_ORIGIN ?? window.location.origin;
        const apiOrigin = import.meta.env.VITE_API_URL || embedOrigin;
        setSnippet(
          embedSnippet({
            embedOrigin,
            apiOrigin,
            dashboard: dashboard.ulid,
            widget: card,
            token,
          }),
        );
      },
      onError: (error) => {
        const isWriting = error instanceof ApiError && error.details?.writes !== undefined;
        toast.error(
          isWriting ? t('embedModal.writesUnavailable') : errorText(error, t('embedModal.error')),
        );
      },
    });
  };

  const copySnippet = async () => {
    if (!snippet) return;
    try {
      await navigator.clipboard.writeText(snippet);
      toast.success(t('embedModal.copied'));
    } catch {
      toast.error(t('embedModal.copyFailed'));
    }
  };

  const fmtDate = (iso: string | null) =>
    iso
      ? new Date(iso).toLocaleString(i18n.language, { dateStyle: 'short', timeStyle: 'short' })
      : '—';

  const inputCls =
    'h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[90vh] max-w-2xl flex-col overflow-hidden">
        <DialogHeader>
          <DialogTitle>{t('embedModal.title')}</DialogTitle>
          <DialogDescription>{t('embedModal.description')}</DialogDescription>
        </DialogHeader>

        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1">
          <CardChoice id="embed-card" cards={cards} value={card} onChange={setCard} />

          {dashboard.perCustomer && (
            <ReaderChoice
              id="embed-customer"
              value={customer}
              none={t('customers:reader.nobody')}
              label={t('customers:reader.for')}
              hint={t(customer ? 'customers:reader.embedHint' : 'customers:reader.nobodyHint')}
              onChange={setCustomer}
            />
          )}

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="embed-ttl" className="text-xs">
                {t('embedModal.ttl')}
              </Label>
              <select
                id="embed-ttl"
                className={`${inputCls} w-full`}
                value={ttl}
                onChange={(e) => setTtl(Number(e.target.value))}
              >
                {TTL_OPTIONS.map((seconds) => (
                  <option key={seconds} value={seconds}>
                    {t(`embedModal.ttlOptions.${seconds}`)}
                  </option>
                ))}
              </select>
            </div>
            <div className="space-y-1">
              <Label htmlFor="embed-subject" className="text-xs">
                {t('embedModal.subject')}
              </Label>
              <Input
                id="embed-subject"
                className="h-8 text-xs"
                placeholder={t('embedModal.subjectPlaceholder')}
                value={subject}
                onChange={(e) => setSubject(e.target.value)}
              />
            </div>
          </div>

          {/* locked params */}
          <div className="space-y-1.5">
            <p className="flex items-center gap-1.5 text-xs font-medium">
              {t('embedModal.lockedParams')}
              {/* Row-level security lives or dies on this distinction. */}
              <HelpHint concept="embedLockedParams" />
            </p>
            <p className="text-[10px] text-muted-foreground">{t('embedModal.lockedParamsHint')}</p>
            {paramRows.map((row, i) => (
              <div key={i} className="flex items-center gap-1.5">
                <Input
                  aria-label={t('embedModal.paramKey', { index: i + 1 })}
                  placeholder={t('embedModal.paramKeyPlaceholder')}
                  className="h-8 flex-1 font-mono text-xs"
                  value={row.key}
                  onChange={(e) => setParam(i, { key: e.target.value })}
                />
                <Input
                  aria-label={t('embedModal.paramValue', { index: i + 1 })}
                  placeholder={t('embedModal.paramValuePlaceholder')}
                  className="h-8 flex-1 text-xs"
                  value={row.value}
                  onChange={(e) => setParam(i, { value: e.target.value })}
                />
                <button
                  type="button"
                  aria-label={t('embedModal.removeParam', { index: i + 1 })}
                  className="grid h-8 w-8 place-items-center rounded-md border text-muted-foreground hover:text-destructive"
                  onClick={() => setParamRows((rows) => rows.filter((_, j) => j !== i))}
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
            ))}
            <Button
              variant="outline"
              size="sm"
              className="h-7 text-xs"
              onClick={() => setParamRows((rows) => [...rows, { key: '', value: '' }])}
            >
              <Plus className="h-3 w-3" />
              {t('embedModal.addParam')}
            </Button>
          </div>

          {/* allowed filter keys */}
          {dashboard.filters.length > 0 && (
            <div className="space-y-1.5">
              <p className="text-xs font-medium">{t('embedModal.allowedKeys')}</p>
              <p className="text-[10px] text-muted-foreground">{t('embedModal.allowedKeysHint')}</p>
              <div className="flex flex-wrap gap-2">
                {dashboard.filters.map((def) => (
                  <label
                    key={def.key}
                    className="flex items-center gap-1.5 rounded-md border px-2 py-1 text-xs"
                  >
                    <input
                      type="checkbox"
                      checked={allowed.has(def.key)}
                      onChange={() => toggleAllowed(def.key)}
                    />
                    <span className="font-mono">{def.key}</span>
                  </label>
                ))}
              </div>
            </div>
          )}

          <label className="flex items-center gap-1.5 text-xs">
            <input type="checkbox" checked={latest} onChange={(e) => setLatest(e.target.checked)} />
            {t('embedModal.latest')}
          </label>

          <div className="space-y-1.5 rounded-md border p-2.5">
            <div className="flex items-center gap-2">
              <Download aria-hidden className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
              <p className="flex-1 text-xs font-medium">{t('embedModal.downloads')}</p>
              <Switch
                aria-label={t('embedModal.downloads')}
                checked={downloads}
                disabled={!mayDownload}
                onCheckedChange={setDownloads}
              />
            </div>
            <p className="text-[10px] text-muted-foreground">
              {t(mayDownload ? 'embedModal.downloadsHint' : 'publicLink.downloadsDenied')}
            </p>
          </div>

          <div className="flex flex-col gap-1 rounded-md border bg-muted/20 p-2">
            <div className="flex items-center gap-2">
              <Target aria-hidden className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
              <p className="flex-1 text-xs font-medium">{t('publicLink.goals')}</p>
              <Switch
                aria-label={t('publicLink.goals')}
                checked={goals}
                onCheckedChange={setGoals}
              />
            </div>
            <p className="text-[10px] text-muted-foreground">{t('publicLink.goalsHint')}</p>
          </div>

          {writable.length > 0 && card === null && (
            <fieldset className="space-y-1.5 rounded-md border p-2.5">
              <legend className="px-1 text-xs font-medium">{t('embedModal.writes')}</legend>
              {writable.map(({ ulid, name }) => (
                <label key={ulid} className="flex items-center gap-1.5 text-xs">
                  <input
                    type="checkbox"
                    checked={writes.includes(ulid)}
                    onChange={() =>
                      setWrites((now) =>
                        now.includes(ulid) ? now.filter((one) => one !== ulid) : [...now, ulid],
                      )
                    }
                  />
                  {name}
                </label>
              ))}
              <p className="text-[10px] text-muted-foreground">{t('embedModal.writesHint')}</p>
              {writes.length > 0 && paramRows.every(({ key }) => key.trim() === '') && (
                <p role="alert" className="text-xs text-destructive">
                  {t('embedModal.writesEverywhere')}
                </p>
              )}
            </fieldset>
          )}
          <fieldset className="flex flex-col gap-2 rounded-md border p-2.5">
            <legend className="px-1 text-xs font-medium">{t('embedModal.can.title')}</legend>
            {EMBED_ABILITIES.map((one) => (
              <label key={one} className="flex items-start gap-2 text-xs">
                <input
                  type="checkbox"
                  className="mt-0.5"
                  checked={can.includes(one)}
                  onChange={() =>
                    setCan((now) =>
                      now.includes(one) ? now.filter((other) => other !== one) : [...now, one],
                    )
                  }
                />
                <span>
                  {t(`embedModal.can.${one}`)}
                  <span className="block text-[10px] text-muted-foreground">
                    {t(`embedModal.can.${one}Hint`)}
                  </span>
                </span>
              </label>
            ))}
          </fieldset>

          {/* Embedded assistant — a SPEND decision, hence off by default and
              stated in full: read-only, locked to this token's filters, paid
              for with the organization's AI key rather than the viewer's. */}
          <div className="space-y-1.5 rounded-md border p-2.5">
            <div className="flex items-center gap-2">
              <Sparkles aria-hidden className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
              <p className="flex-1 text-xs font-medium">{tAi('embedToken.toggle')}</p>
              <Switch aria-label={tAi('embedToken.toggle')} checked={ai} onCheckedChange={setAi} />
            </div>
            <p className="text-[10px] text-muted-foreground">{tAi('embedToken.hint')}</p>
            {ai && (
              <p className="text-[10px] font-medium text-amber-600 dark:text-amber-500">
                {tAi('embedToken.cost')}
              </p>
            )}
          </div>

          <Button onClick={generate} disabled={createMutation.isPending}>
            {createMutation.isPending && <Loader2 className="h-4 w-4 animate-spin" />}
            {t('embedModal.generate')}
          </Button>

          {snippet && readsOthers.length > 0 && (
            <p role="alert" className="rounded-md border border-amber-500/50 p-2 text-xs">
              {t('embedModal.readsOthers', {
                cards: new Intl.ListFormat(i18n.language).format(readsOthers),
              })}
            </p>
          )}
          {snippet && (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <p className="text-xs font-medium">{t('embedModal.snippetTitle')}</p>
                <Button
                  variant="outline"
                  size="sm"
                  className="h-7 text-xs"
                  onClick={() => void copySnippet()}
                >
                  <Copy className="h-3 w-3" />
                  {t('embedModal.copy')}
                </Button>
              </div>
              <textarea
                aria-label={t('embedModal.snippetTitle')}
                readOnly
                className="h-44 w-full resize-none rounded-md border bg-secondary/30 p-2 font-mono text-[10px] leading-relaxed focus-visible:outline-none"
                value={snippet}
              />
              <p className="text-[10px] text-muted-foreground">{t('embedModal.snippetHint')}</p>
            </div>
          )}

          {/* active tokens */}
          <div className="space-y-1.5">
            <p className="text-xs font-medium">{t('embedModal.tokensTitle')}</p>
            {tokensQuery.isPending && (
              <p className="text-xs text-muted-foreground">{t('common:loading')}</p>
            )}
            {tokensQuery.data && tokensQuery.data.length === 0 && (
              <p className="text-xs text-muted-foreground">{t('embedModal.tokensEmpty')}</p>
            )}
            {tokensQuery.data && tokensQuery.data.length > 0 && (
              <ul className="divide-y rounded-md border">
                {tokensQuery.data.map((token) => (
                  <li key={token.jti} className="flex items-center gap-2 px-2 py-1.5 text-xs">
                    <span className="font-mono text-muted-foreground">
                      {token.jti.slice(0, 10)}…
                    </span>
                    {token.subject && <span className="truncate">{token.subject}</span>}
                    {token.customer && (
                      <span className="max-w-40 shrink-0 truncate rounded border px-1 text-[10px] text-muted-foreground">
                        {token.customer.name}
                      </span>
                    )}
                    {token.widget && (
                      <span className="max-w-40 shrink-0 truncate rounded border px-1 text-[10px] text-muted-foreground">
                        {cards.find((one) => one.ulid === token.widget)?.name ??
                          t('cardChoice.gone')}
                      </span>
                    )}
                    {token.ai === true && (
                      <span className="shrink-0 rounded border px-1 text-[10px] text-muted-foreground">
                        {tAi('embedToken.badge')}
                      </span>
                    )}
                    {(token.can?.length ?? 0) > 0 && (
                      <span className="max-w-48 shrink-0 truncate rounded border px-1 text-[10px] text-muted-foreground">
                        {token.can?.map((one) => t(`embedModal.can.${one}`)).join(', ')}
                      </span>
                    )}
                    {token.downloads === false && (
                      <span className="shrink-0 rounded border px-1 text-[10px] text-muted-foreground">
                        {t('embedModal.noDownloads')}
                      </span>
                    )}
                    <span className="ml-auto shrink-0 text-[10px] text-muted-foreground">
                      {t('embedModal.expires', { date: fmtDate(token.expiresAt) })}
                    </span>
                    <button
                      type="button"
                      aria-label={t('embedModal.revoke', { jti: token.jti })}
                      className="grid h-6 w-6 shrink-0 place-items-center rounded text-muted-foreground hover:bg-secondary hover:text-destructive"
                      disabled={revokeMutation.isPending}
                      onClick={() =>
                        revokeMutation.mutate(token.jti, {
                          onSuccess: () => toast.success(t('embedModal.revoked')),
                        })
                      }
                    >
                      <ShieldOff className="h-3.5 w-3.5" />
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>

        <DialogFooter className="border-t pt-3">
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t('common:close')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
