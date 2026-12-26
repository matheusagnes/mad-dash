// "Link público", in the share dialog: an address that needs no account, for the whole dashboard or
// for one of its cards. What is chosen before the link exists goes with it when it is made. After
// that, each change is saved at once and the address stays the same. Ending a link is for good.
import {
  CalendarClock,
  Check,
  Copy,
  Download,
  Eye,
  Globe2,
  KeyRound,
  Loader2,
  Sparkles,
  Target,
  Trash2,
} from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ReaderChoice } from '@/features/customers/ReaderChoice';
import { useMayDownload } from '@/features/downloads/api';
import { ApiError, errorKey } from '@/lib/http';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import {
  isLinkOf,
  usePublicLinks,
  usePublishedCards,
  useRevokePublicLink,
  useSavePublicLink,
} from '../queries';
import type { PublicLink, PublicLinkPayload } from '../types';
import { CardChoice } from './CardChoice';

/** The server asks the same. */
const SHORTEST_PASSWORD = 6;

interface Props {
  dashboardUlid: string;
  /** The published version, or null: a public link shows nothing else. */
  version: number | null;
  /** Each customer has its own numbers, so each one has its own link. */
  perCustomer?: boolean;
}

export function PublicLinkSection({ dashboardUlid, version, perCustomer }: Props) {
  const { t } = useTranslation('dash');
  const { data: links, isPending, isError, refetch } = usePublicLinks(dashboardUlid);
  const cards = usePublishedCards(dashboardUlid, version);
  const [card, setCard] = useState<string | null>(null);
  const [customer, setCustomer] = useState('');
  const ofCustomer = links?.filter((one) => (one.customer?.ulid ?? '') === customer) ?? [];
  const link = links?.find((one) => isLinkOf(one, { widget: card, customer })) ?? null;

  return (
    <div className="space-y-2 rounded-md border p-3">
      <div className="flex items-center gap-2">
        <Globe2 aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
        <p className="text-xs font-medium">{t('publicLink.title')}</p>
      </div>
      <p className="text-[10px] text-muted-foreground">{t('publicLink.hint')}</p>

      {isPending && <Skeleton className="h-8" aria-hidden />}
      {isError && (
        <div role="alert" className="flex items-center gap-2 text-xs">
          <span>{t('publicLink.loadFailed')}</span>
          <Button size="sm" variant="outline" className="h-7" onClick={() => void refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {links && (
        <>
          {(perCustomer || links.some((one) => one.customer)) && (
            <ReaderChoice
              id="public-link-customer"
              value={customer}
              none={t('customers:reader.nobody')}
              label={t('customers:reader.for')}
              hint={t(customer ? 'customers:reader.linkHint' : 'customers:reader.nobodyHint')}
              onChange={setCustomer}
            />
          )}
          {(cards.length > 0 || ofCustomer.some((one) => one.widget !== null)) && (
            <CardChoice
              id="public-link-card"
              cards={cards}
              value={card}
              onChange={setCard}
              marked={new Set(ofCustomer.map((one) => one.widget))}
            />
          )}
          <LinkPanel
            key={`${customer} ${card} ${link !== null}`}
            dashboardUlid={dashboardUlid}
            card={card}
            customer={customer}
            link={link}
            published={version !== null}
          />
        </>
      )}
    </div>
  );
}

interface PanelProps {
  dashboardUlid: string;
  card: string | null;
  customer: string;
  link: PublicLink | null;
  published: boolean;
}

function LinkPanel({ dashboardUlid, card, customer, link, published }: PanelProps) {
  const { t, i18n } = useTranslation('dash');
  const { t: tErrors } = useTranslation('errors');
  const { t: tAi } = useTranslation('embedAssistant');
  const save = useSavePublicLink(dashboardUlid);
  const revoke = useRevokePublicLink(dashboardUlid);
  const mayDownload = useMayDownload();
  const [draft, setDraft] = useState({ ai: false, downloads: true, goals: false });
  const [password, setPassword] = useState('');
  const [lastDay, setLastDay] = useState(link?.lastDay ?? '');
  const [copied, setCopied] = useState(false);
  const [isEnding, setIsEnding] = useState(false);

  const busy = save.isPending || revoke.isPending;
  const ai = link ? link.ai : draft.ai;
  const downloads = link ? link.downloads !== false : draft.downloads && mayDownload;
  const goals = link ? link.goals === true : draft.goals;
  const isShort = password !== '' && password.length < SHORTEST_PASSWORD;

  const fail = (error: unknown) =>
    toast.error(
      error instanceof ApiError
        ? tErrors(errorKey(error), { defaultValue: t('publicLink.error') })
        : t('publicLink.error'),
    );
  const send = (terms: PublicLinkPayload, after?: () => void) =>
    save.mutate(
      {
        ...(card === null ? {} : { widget: card }),
        ...(customer === '' ? {} : { customerUlid: customer }),
        ...terms,
      },
      { onError: fail, onSuccess: after },
    );
  const change = (terms: { ai?: boolean; downloads?: boolean; goals?: boolean }) =>
    link ? send(terms) : setDraft((now) => ({ ...now, ...terms }));
  const create = () =>
    send({
      ai,
      downloads,
      goals,
      ...(password === '' ? {} : { password }),
      ...(lastDay === '' ? {} : { lastDay }),
    });

  const copy = async (url: string) => {
    try {
      await navigator.clipboard.writeText(url);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      toast.error(t('publicLink.copyFailed'));
    }
  };

  const terms = (
    <>
      <Term
        icon={<KeyRound aria-hidden className="h-3.5 w-3.5" />}
        title={t('publicLink.password')}
        hint={t(link?.hasPassword ? 'publicLink.passwordSet' : 'publicLink.passwordHint')}
        problem={isShort ? t('publicLink.passwordShort', { count: SHORTEST_PASSWORD }) : undefined}
      >
        <Input
          type="password"
          autoComplete="new-password"
          aria-label={t('publicLink.password')}
          className="h-8 w-40 text-xs"
          maxLength={72}
          placeholder={link?.hasPassword ? '••••••' : t('publicLink.noPassword')}
          value={password}
          onChange={(event) => setPassword(event.target.value)}
        />
        {link && password !== '' && (
          <Button
            size="sm"
            variant="outline"
            className="h-8"
            disabled={busy || isShort}
            onClick={() => send({ password }, () => setPassword(''))}
          >
            {t('common:save')}
          </Button>
        )}
        {link?.hasPassword && password === '' && (
          <Button
            size="sm"
            variant="ghost"
            className="h-8"
            disabled={busy}
            onClick={() => send({ password: null })}
          >
            {t('publicLink.passwordRemove')}
          </Button>
        )}
      </Term>
      <Term
        icon={<CalendarClock aria-hidden className="h-3.5 w-3.5" />}
        title={t('publicLink.lastDay')}
        hint={t('publicLink.lastDayHint')}
      >
        <Input
          type="date"
          aria-label={t('publicLink.lastDay')}
          className="h-8 w-40 text-xs dark:[color-scheme:dark]"
          value={lastDay}
          onChange={(event) => setLastDay(event.target.value)}
        />
        {link && lastDay !== (link.lastDay ?? '') && (
          <Button
            size="sm"
            variant="outline"
            className="h-8"
            disabled={busy}
            onClick={() => send({ lastDay: lastDay || null })}
          >
            {t('common:save')}
          </Button>
        )}
      </Term>
      <Term
        icon={<Download aria-hidden className="h-3.5 w-3.5" />}
        title={t('publicLink.downloads')}
        hint={t(mayDownload ? 'publicLink.downloadsHint' : 'publicLink.downloadsDenied')}
      >
        <Switch
          aria-label={t('publicLink.downloads')}
          checked={downloads}
          // Who may not download cannot let others, but may turn it off.
          disabled={busy || (!mayDownload && !downloads)}
          onCheckedChange={(next) => change({ downloads: next })}
        />
      </Term>
      <Term
        icon={<Target aria-hidden className="h-3.5 w-3.5" />}
        title={t('publicLink.goals')}
        hint={t('publicLink.goalsHint')}
      >
        <Switch
          aria-label={t('publicLink.goals')}
          checked={goals}
          disabled={busy}
          onCheckedChange={(next) => change({ goals: next })}
        />
      </Term>
      <Term
        icon={<Sparkles aria-hidden className="h-3.5 w-3.5" />}
        title={tAi('publicLink.toggle')}
        hint={tAi('publicLink.hint')}
        warning={ai ? tAi('publicLink.warning') : undefined}
      >
        <Switch
          aria-label={tAi('publicLink.toggle')}
          checked={ai}
          disabled={busy}
          onCheckedChange={(next) => change({ ai: next })}
        />
      </Term>
    </>
  );

  if (!link) {
    return (
      <div className="space-y-2">
        {terms}
        <div className="flex items-center gap-2">
          <Button
            size="sm"
            variant="outline"
            className="h-8"
            disabled={!published || busy || isShort}
            onClick={create}
          >
            {save.isPending && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            {t('publicLink.create')}
          </Button>
          {!published && (
            <span className="text-[10px] text-muted-foreground">
              {t('publicLink.needsPublish')}
            </span>
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-2">
      {link.closed ? (
        <div className="space-y-2">
          <p role="status" className="text-xs">
            {t(link.waits ? 'publicLink.waits' : 'publicLink.closed')}
          </p>
          {link.waits && (
            <Button size="sm" variant="outline" disabled={busy} onClick={() => send({})}>
              {t('publicLink.open')}
            </Button>
          )}
        </div>
      ) : (
        <>
          <div className="flex items-center gap-1">
            <Input
              readOnly
              aria-label={t('publicLink.urlLabel')}
              className="h-8 font-mono text-[11px]"
              value={link.url}
              onFocus={(event) => event.currentTarget.select()}
            />
            <Button
              variant="outline"
              size="sm"
              className="h-8 shrink-0"
              onClick={() => void copy(link.url)}
            >
              {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
              {copied ? t('publicLink.copied') : t('publicLink.copy')}
            </Button>
          </div>
          <p className="text-[10px] font-medium text-amber-600 dark:text-amber-500">
            {t(
              link.over
                ? 'publicLink.over'
                : link.hasPassword
                  ? 'publicLink.warningPassword'
                  : 'publicLink.warning',
            )}
          </p>
          {terms}
        </>
      )}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
          <Eye aria-hidden className="h-3.5 w-3.5" />
          {link.visits === 0 || link.lastVisitedAt === null
            ? t('publicLink.noVisits')
            : t('publicLink.visits', {
                count: link.visits,
                date: new Date(link.lastVisitedAt).toLocaleString(i18n.language, {
                  dateStyle: 'short',
                  timeStyle: 'short',
                }),
              })}
        </p>
        <Button
          variant="ghost"
          size="sm"
          className="h-7 text-destructive hover:text-destructive"
          disabled={busy}
          onClick={() => setIsEnding(true)}
        >
          <Trash2 className="h-3.5 w-3.5" />
          {t('publicLink.revoke')}
        </Button>
      </div>

      <AlertDialog open={isEnding} onOpenChange={setIsEnding}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('publicLink.revokeConfirm.title')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('publicLink.revokeConfirm.description')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() =>
                revoke.mutate(
                  { widget: card, customer },
                  {
                    onSuccess: () => toast.success(t('publicLink.revoked')),
                    onError: fail,
                  },
                )
              }
            >
              {t('publicLink.revoke')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

interface TermProps {
  icon: ReactNode;
  title: string;
  hint: string;
  warning?: string;
  problem?: string;
  children: ReactNode;
}

function Term({ icon, title, hint, warning, problem, children }: TermProps) {
  return (
    <div className="space-y-1 rounded-md border p-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="shrink-0 text-muted-foreground">{icon}</span>
        <p className="min-w-24 flex-1 text-xs font-medium">{title}</p>
        {children}
      </div>
      <p className="text-[10px] text-muted-foreground">{hint}</p>
      {warning && (
        <p className="text-[10px] font-medium text-amber-600 dark:text-amber-500">{warning}</p>
      )}
      {problem && (
        <p role="alert" className="text-[10px] font-medium text-destructive">
          {problem}
        </p>
      )}
    </div>
  );
}
