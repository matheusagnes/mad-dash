import { BadgeCheck } from 'lucide-react';
import { useDeferredValue } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { when } from '@/features/account/when';
import { useCurrentRole, useOrganizationMembers } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { GROUP_ICONS, hrefFor, subtitleFor } from './hits';
import { useFilteredSearch } from './queries';
import { SEARCH_GROUPS, type SearchFilters, type SearchGroup } from './types';

const selectClass =
  'h-11 min-w-0 rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring sm:h-9';

/** /search: everything that somebody may see, by kind, author, date, badge or words of its SQL. */
export function SearchPage() {
  const { t, i18n } = useTranslation('search');
  const { t: tErrors } = useTranslation('errors');
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const [params, setParams] = useSearchParams();
  const get = (name: string) => params.get(name) ?? '';
  const members = useOrganizationMembers();

  const filters: SearchFilters = {
    q: get('q').slice(0, 120),
    in: canEdit && get('in') === 'sql' ? 'sql' : '',
    type: SEARCH_GROUPS.find((one) => one === get('type')) ?? '',
    author: get('author'),
    from: get('from'),
    to: get('to'),
    verified: get('verified') === '1',
  };
  const settled = useDeferredValue(JSON.stringify({ ...filters, q: filters.q.trim() }));
  const asked = JSON.parse(settled) as SearchFilters;
  // Words of the SQL need the words. The rest may be looked at by the filters alone.
  const chosen = Boolean(
    asked.q || asked.type || asked.author || asked.from || asked.to || asked.verified,
  );
  const enabled = asked.in === 'sql' ? asked.q !== '' : chosen;
  const query = useFilteredSearch(asked, enabled);

  const change = (name: string, value: string) =>
    setParams(
      (current) => {
        const next = new URLSearchParams(current);
        if (value) next.set(name, value);
        else next.delete(name);
        return next;
      },
      { replace: true },
    );

  const groups = SEARCH_GROUPS.map((group: SearchGroup) => ({
    group,
    hits: query.data?.[group] ?? [],
  })).filter(({ hits }) => hits.length > 0);
  const total = groups.reduce((sum, { hits }) => sum + hits.length, 0);

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-5">
      <h1 className="text-xl font-bold">{t('title')}</h1>
      <div role="search" className="flex flex-col gap-3">
        <label className="flex flex-col gap-1 text-sm font-medium">
          {t(filters.in === 'sql' ? 'termInSQL' : 'term')}
          <Input
            type="search"
            className="h-11"
            value={filters.q}
            maxLength={120}
            onChange={(event) => change('q', event.target.value)}
          />
        </label>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          <label className="flex min-w-0 flex-col gap-1 text-sm">
            {t('type')}
            <select
              className={selectClass}
              value={filters.type}
              onChange={(event) => change('type', event.target.value)}
            >
              <option value="">{t('all')}</option>
              {SEARCH_GROUPS.map((group) => (
                <option key={group} value={group}>
                  {t(`common:palette.groups.${group}`)}
                </option>
              ))}
            </select>
          </label>
          <label className="flex min-w-0 flex-col gap-1 text-sm">
            {t('author')}
            <select
              className={selectClass}
              value={filters.author}
              onChange={(event) => change('author', event.target.value)}
            >
              <option value="">{t('anybody')}</option>
              {(members.data ?? []).map((member) => (
                <option key={member.ulid} value={member.ulid}>
                  {member.name}
                </option>
              ))}
            </select>
          </label>
          {(['from', 'to'] as const).map((name) => (
            <label key={name} className="flex min-w-0 flex-col gap-1 text-sm">
              {t(name)}
              <Input
                type="date"
                className="h-11 min-w-0 sm:h-9"
                value={filters[name]}
                onChange={(event) => change(name, event.target.value)}
              />
            </label>
          ))}
        </div>
        <div className="flex flex-wrap gap-x-6 gap-y-2 text-sm">
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              className="h-4 w-4 accent-primary"
              checked={filters.verified}
              onChange={(event) => change('verified', event.target.checked ? '1' : '')}
            />
            {t('verified')}
          </label>
          {canEdit && (
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                className="h-4 w-4 accent-primary"
                checked={filters.in === 'sql'}
                onChange={(event) => change('in', event.target.checked ? 'sql' : '')}
              />
              {t('inSQL')}
            </label>
          )}
          {chosen && (
            <Button size="sm" variant="ghost" onClick={() => setParams({}, { replace: true })}>
              {t('clear')}
            </Button>
          )}
        </div>
      </div>

      {!enabled ? (
        <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
          {t(asked.in === 'sql' ? 'startInSQL' : 'start')}
        </p>
      ) : query.isError ? (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-3 rounded-lg border p-4 text-sm"
        >
          {tErrors(query.error instanceof ApiError ? query.error.code : 'http.unexpected', {
            defaultValue: tErrors('http.unexpected'),
          })}
          <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      ) : query.isPending ? (
        <Skeleton className="h-60 w-full" />
      ) : (
        <>
          <p role="status" className="text-sm text-muted-foreground">
            {total === 0 ? t('nothing') : t('total', { count: total })}
          </p>
          {groups.map(({ group, hits }) => {
            const Icon = GROUP_ICONS[group];
            return (
              <section
                key={group}
                aria-labelledby={`found-${group}`}
                className="flex flex-col gap-2"
              >
                <h2 id={`found-${group}`} className="text-sm font-semibold">
                  {t(`common:palette.groups.${group}`)}
                </h2>
                <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
                  {hits.map((hit) => (
                    <li key={hit.ulid} className="flex items-start gap-3 px-4 py-3 text-sm">
                      <Icon aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
                      <span className="min-w-0 flex-1">
                        <Link
                          to={hrefFor(group, hit, canEdit)}
                          className="break-words font-medium hover:underline"
                        >
                          {hit.name}
                        </Link>
                        {hit.extra?.verified === true && (
                          <BadgeCheck
                            role="img"
                            aria-label={t('governance:verified.short')}
                            className="ml-1 inline h-3.5 w-3.5 text-emerald-500"
                          />
                        )}
                        <span className="block break-words text-xs text-muted-foreground">
                          {[
                            subtitleFor(group, hit, t),
                            hit.updatedAt &&
                              t('changed', { at: when(hit.updatedAt, i18n.language) }),
                          ]
                            .filter(Boolean)
                            .join(' · ')}
                        </span>
                      </span>
                    </li>
                  ))}
                </ul>
                {hits.length === 100 && (
                  <p className="text-xs text-muted-foreground">{t('first')}</p>
                )}
              </section>
            );
          })}
        </>
      )}
    </div>
  );
}
