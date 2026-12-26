import { CalendarDays, ChevronLeft, ChevronRight, Hash, Link2, Plus, Share2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { LoadFailed } from '@/features/account/LoadFailed';
import { useCustomers } from '@/features/customers/queries';
import { useCurrentRole } from '@/features/organizations/queries';
import { PHONE, useMediaQuery } from '@/lib/use-media-query';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { Tabs, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import { POST_STATUSES, useNetworks, usePosts, useProfiles } from './api';
import { List, Month, Week, type View } from './Calendar';
import { LinksDialog } from './LinksDialog';
import { SnippetsDialog } from './SnippetsDialog';
import { addDays, addMonths, momentOf, sayDay, useZone, wallOf, weekOf, weeksOf } from './zone';

const select =
  'h-9 rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

/** /posts — what goes out in the social networks, on a calendar. Where it is stays in the address. */
export function PostsPage() {
  const { t, i18n } = useTranslation('posts');
  const { isAdmin } = useCurrentRole();
  const zone = useZone();
  const isPhone = useMediaQuery(PHONE);
  const [query, setQuery] = useSearchParams();
  const [isWriting, setIsWriting] = useState(false);
  const [isLinking, setIsLinking] = useState(false);
  const today = wallOf(new Date(), zone).slice(0, 10);
  const asked = query.get('view');
  const usual: View = isPhone ? 'list' : 'month';
  const view: View =
    asked === 'week' || asked === 'list' || (asked === 'month' && !isPhone) ? asked : usual;
  const day = /^\d{4}-\d{2}-\d{2}$/.test(query.get('day') ?? '') ? query.get('day')! : today;
  const isUndated = query.get('undated') === '1';
  const month = `${day.slice(0, 7)}-01`;
  const weeks = weeksOf(month);
  const [first, end] =
    view === 'week'
      ? [weekOf(day), addDays(weekOf(day), 7)]
      : view === 'month'
        ? [weeks[0], addDays(weeks[weeks.length - 1], 7)]
        : [month, addMonths(month, 1)];
  const filters = {
    customerUlid: query.get('customer') ?? '',
    status: query.get('status') ?? '',
    network: query.get('network') ?? '',
  };
  const posts = usePosts(
    isUndated
      ? { undated: true, ...filters }
      : { from: momentOf(`${first}T00:00`, zone), to: momentOf(`${end}T00:00`, zone), ...filters },
  );
  const profiles = useProfiles();
  const networks = useNetworks();
  const customers = (useCustomers().data ?? []).filter((one) => one.archivedAt === null);

  const go = (change: Record<string, string>) =>
    setQuery(
      (before) => {
        const next = new URLSearchParams(before);
        for (const [name, value] of Object.entries(change)) {
          if (value) next.set(name, value);
          else next.delete(name);
        }
        return next;
      },
      { replace: true },
    );
  const step = (by: number) =>
    go({ day: view === 'week' ? addDays(day, by * 7) : addMonths(month, by) });
  const title =
    view === 'week'
      ? `${sayDay(first, i18n.language, { day: 'numeric', month: 'short' })} – ${sayDay(addDays(end, -1), i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })}`
      : sayDay(month, i18n.language, { month: 'long', year: 'numeric' });
  const isFiltered = Object.values(filters).some((value) => value !== '');
  const hasNowhere = profiles.data !== undefined && !profiles.data.some((one) => one.enabled);

  return (
    <div className="relative mx-auto flex w-full max-w-6xl flex-col gap-5">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h1 className="text-xl font-semibold">{t('nav')}</h1>
          <p className="mt-1 text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" onClick={() => setIsWriting(true)}>
            <Hash aria-hidden className="h-4 w-4" />
            {t('snippets.title')}
          </Button>
          <Button variant="outline" onClick={() => setIsLinking(true)}>
            <Link2 aria-hidden className="h-4 w-4" />
            {t('links.nav')}
          </Button>
          <Button variant="outline" asChild>
            <Link to="/posts/accounts">
              <Share2 aria-hidden className="h-4 w-4" />
              {t('accounts.nav')}
            </Link>
          </Button>
          <Button asChild>
            <Link to="/posts/new">
              <Plus aria-hidden className="h-4 w-4" />
              {t('new')}
            </Link>
          </Button>
        </div>
      </header>

      {hasNowhere && (
        <p className="rounded-lg border p-4 text-sm">
          {t(isAdmin ? 'nowhereAdmin' : 'nowhere')}{' '}
          {isAdmin && (
            <Link to="/posts/accounts" className="underline">
              {t('accounts.connect')}
            </Link>
          )}
        </p>
      )}

      <div className="flex flex-wrap items-center gap-2">
        {!isUndated && (
          <div className="flex items-center gap-1">
            <Button variant="outline" size="icon" aria-label={t('before')} onClick={() => step(-1)}>
              <ChevronLeft aria-hidden className="h-4 w-4" />
            </Button>
            <Button variant="outline" size="icon" aria-label={t('after')} onClick={() => step(1)}>
              <ChevronRight aria-hidden className="h-4 w-4" />
            </Button>
            <Button variant="ghost" onClick={() => go({ day: '' })}>
              {t('today')}
            </Button>
            <p aria-live="polite" className="px-1 text-sm font-semibold first-letter:uppercase">
              {title}
            </p>
          </div>
        )}
        <Tabs
          className="ml-auto"
          value={isUndated ? 'undated' : view}
          onValueChange={(value) =>
            go(value === 'undated' ? { undated: '1' } : { undated: '', view: value })
          }
        >
          <TabsList aria-label={t('views')}>
            {!isPhone && <TabsTrigger value="month">{t('month')}</TabsTrigger>}
            <TabsTrigger value="week">{t('week')}</TabsTrigger>
            <TabsTrigger value="list">{t('list')}</TabsTrigger>
            <TabsTrigger value="undated">{t('undated')}</TabsTrigger>
          </TabsList>
        </Tabs>
      </div>

      <div className="flex flex-wrap gap-2">
        {customers.length > 0 && (
          <select
            aria-label={t('customer')}
            className={select}
            value={filters.customerUlid}
            onChange={(event) => go({ customer: event.target.value })}
          >
            <option value="">{t('anyCustomer')}</option>
            {customers.map((one) => (
              <option key={one.ulid} value={one.ulid}>
                {one.name}
              </option>
            ))}
          </select>
        )}
        <select
          aria-label={t('network')}
          className={select}
          value={filters.network}
          onChange={(event) => go({ network: event.target.value })}
        >
          <option value="">{t('anyNetwork')}</option>
          {networks.data
            ?.filter((one) => !one.library)
            .map((one) => (
              <option key={one.name} value={one.name}>
                {one.title}
              </option>
            ))}
        </select>
        <select
          aria-label={t('status')}
          className={select}
          value={filters.status}
          onChange={(event) => go({ status: event.target.value })}
        >
          <option value="">{t('anyStatus')}</option>
          {POST_STATUSES.map((status) => (
            <option key={status} value={status}>
              {t(`statuses.${status}`)}
            </option>
          ))}
        </select>
      </div>

      {posts.isPending && <Skeleton className="h-96 w-full" />}
      {posts.isError && <LoadFailed retry={() => void posts.refetch()} />}
      {posts.data !== undefined && (
        <>
          {!isUndated && view === 'month' && (
            <Month
              month={month}
              posts={posts.data}
              today={today}
              zone={zone}
              onOpen={(opened) => go({ view: 'week', day: opened })}
            />
          )}
          {!isUndated && view === 'week' && (
            <Week
              days={[0, 1, 2, 3, 4, 5, 6].map((index) => addDays(first, index))}
              posts={posts.data}
              today={today}
              zone={zone}
            />
          )}
          {(isUndated || view === 'list') && posts.data.length > 0 && (
            <List posts={posts.data} zone={zone} />
          )}
          {posts.data.length === 0 && (isUndated || view === 'list') && (
            <EmptyState
              icon={CalendarDays}
              title={t(isFiltered ? 'nothingFound' : 'empty')}
              description={t(isFiltered ? 'nothingFoundHint' : 'emptyHint')}
            />
          )}
        </>
      )}
      <p className="text-xs text-muted-foreground">
        {t('zone', { zone: zone.replace(/_/g, ' ') })}
      </p>
      {isLinking && (
        <LinksDialog posts={posts.data ?? []} zone={zone} onClose={() => setIsLinking(false)} />
      )}
      {isWriting && <SnippetsDialog onClose={() => setIsWriting(false)} />}
    </div>
  );
}
