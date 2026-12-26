import { Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { cn } from '@/lib/cn';
import type { PostSummary } from './api';
import { NetworkMark, shownStatusOf, StatusDot } from './Mark';
import { addDays, sayDay, sayTime, wallOf, weeksOf } from './zone';

export type View = 'month' | 'week' | 'list';

interface Props {
  posts: PostSummary[];
  /** A day of the month or of the week that is shown. */
  days: string[];
  today: string;
  zone: string;
}

const newAt = (day: string) => `/posts/new?day=${day}`;

function byDay(posts: PostSummary[], zone: string): Map<string, PostSummary[]> {
  const days = new Map<string, PostSummary[]>();
  for (const post of posts) {
    if (post.publishAt === null) continue;
    const day = wallOf(post.publishAt, zone).slice(0, 10);
    days.set(day, [...(days.get(day) ?? []), post]);
  }
  return days;
}

function Entry({ post, zone, isWide }: { post: PostSummary; zone: string; isWide?: boolean }) {
  const { i18n } = useTranslation();
  return (
    <Link
      to={`/posts/${post.ulid}`}
      className="block rounded border bg-card px-1.5 py-1 text-xs hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
    >
      <span className="flex items-center gap-1.5">
        <StatusDot status={shownStatusOf(post)} isAlone />
        <span className="tabular-nums text-muted-foreground">
          {post.publishAt && sayTime(post.publishAt, i18n.language, zone)}
        </span>
        <span className="ml-auto flex gap-0.5">
          {post.places.slice(0, isWide ? 8 : 2).map((place) => (
            <NetworkMark key={place.ulid} network={place.network} className="h-4 min-w-4" />
          ))}
        </span>
      </span>
      <span className={cn('mt-0.5 block font-medium', isWide ? 'break-words' : 'truncate')}>
        {post.title}
      </span>
      {isWide && post.customer && (
        <span className="block truncate text-muted-foreground">{post.customer.name}</span>
      )}
    </Link>
  );
}

function AddLink({ day }: { day: string }) {
  const { t, i18n } = useTranslation('posts');
  return (
    <Link
      to={newAt(day)}
      aria-label={t('newOn', { day: sayDay(day, i18n.language, { dateStyle: 'long' }) })}
      className="inline-flex h-6 w-6 items-center justify-center rounded text-muted-foreground opacity-60 hover:bg-accent hover:opacity-100 focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
    >
      <Plus aria-hidden className="h-3.5 w-3.5" />
    </Link>
  );
}

const MOST_IN_A_DAY = 4;

export function Month({
  month,
  onOpen,
  posts,
  today,
  zone,
}: Omit<Props, 'days'> & { month: string; onOpen: (day: string) => void }) {
  const { t, i18n } = useTranslation('posts');
  const weeks = weeksOf(month);
  const found = byDay(posts, zone);
  const seven = [0, 1, 2, 3, 4, 5, 6];
  return (
    <div className="overflow-x-auto rounded-lg border">
      <table className="w-full min-w-[44rem] table-fixed border-collapse">
        <caption className="sr-only">
          {sayDay(month, i18n.language, { month: 'long', year: 'numeric' })}
        </caption>
        <thead>
          <tr>
            {seven.map((index) => (
              <th
                key={index}
                scope="col"
                className="border-b px-2 py-1.5 text-left text-xs font-medium text-muted-foreground"
              >
                {sayDay(addDays(weeks[0], index), i18n.language, { weekday: 'short' })}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {weeks.map((week) => (
            <tr key={week}>
              {seven.map((index) => {
                const day = addDays(week, index);
                const own = found.get(day) ?? [];
                return (
                  <td
                    key={day}
                    className={cn(
                      'h-28 border-b border-l p-1 align-top first:border-l-0',
                      day.slice(0, 7) !== month.slice(0, 7) && 'bg-muted/40 text-muted-foreground',
                    )}
                  >
                    <div className="mb-1 flex items-center justify-between">
                      <span
                        aria-current={day === today ? 'date' : undefined}
                        className={cn(
                          'inline-flex h-6 min-w-6 items-center justify-center rounded-full px-1 text-xs tabular-nums',
                          day === today && 'bg-primary font-semibold text-primary-foreground',
                        )}
                      >
                        {Number(day.slice(8))}
                      </span>
                      {day >= today && <AddLink day={day} />}
                    </div>
                    <div className="flex flex-col gap-1">
                      {own.slice(0, MOST_IN_A_DAY).map((post) => (
                        <Entry key={post.ulid} post={post} zone={zone} />
                      ))}
                      {own.length > MOST_IN_A_DAY && (
                        <button
                          type="button"
                          className="rounded px-1 text-left text-xs underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                          onClick={() => onOpen(day)}
                        >
                          {t('more', { count: own.length - MOST_IN_A_DAY })}
                        </button>
                      )}
                    </div>
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function Week({ posts, days, today, zone }: Props) {
  const { i18n } = useTranslation();
  const found = byDay(posts, zone);
  return (
    <ol className="grid grid-cols-1 gap-2 md:grid-cols-7">
      {days.map((day) => (
        <li
          key={day}
          className={cn(
            'min-h-24 rounded-lg border p-2 md:min-h-64',
            day === today && 'border-primary',
          )}
        >
          <div className="mb-2 flex items-center justify-between gap-1">
            <h2 aria-current={day === today ? 'date' : undefined} className="text-xs font-medium">
              {sayDay(day, i18n.language, { weekday: 'short', day: 'numeric', month: 'short' })}
            </h2>
            {day >= today && <AddLink day={day} />}
          </div>
          <div className="flex flex-col gap-1">
            {(found.get(day) ?? []).map((post) => (
              <Entry key={post.ulid} post={post} zone={zone} isWide />
            ))}
          </div>
        </li>
      ))}
    </ol>
  );
}

export function List({ posts, zone }: Pick<Props, 'posts' | 'zone'>) {
  const { t, i18n } = useTranslation('posts');
  const dated = [...byDay(posts, zone).entries()].sort(([a], [b]) => a.localeCompare(b));
  const undated = posts.filter((post) => post.publishAt === null);
  const groups: [string, PostSummary[]][] = [
    ...dated,
    ...(undated.length ? [['', undated] as [string, PostSummary[]]] : []),
  ];
  return (
    <div className="flex flex-col gap-5">
      {groups.map(([day, own]) => (
        <section key={day} aria-labelledby={`day-${day}`}>
          <h2 id={`day-${day}`} className="mb-2 text-sm font-semibold first-letter:uppercase">
            {day === ''
              ? t('undated')
              : sayDay(day, i18n.language, { weekday: 'long', day: 'numeric', month: 'long' })}
          </h2>
          <ul className="divide-y divide-border rounded-lg border">
            {own.map((post) => (
              <li key={post.ulid}>
                <Link
                  to={`/posts/${post.ulid}`}
                  className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-3 hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <span className="w-14 shrink-0 text-sm tabular-nums text-muted-foreground">
                    {post.publishAt ? sayTime(post.publishAt, i18n.language, zone) : '—'}
                  </span>
                  <span className="min-w-0 flex-1 basis-40">
                    <span className="block break-words text-sm font-medium">
                      {post.title || t('untitled')}
                    </span>
                    {post.customer && (
                      <span className="block truncate text-xs text-muted-foreground">
                        {post.customer.name}
                      </span>
                    )}
                  </span>
                  <span className="flex flex-wrap gap-1">
                    {post.places.map((place) => (
                      <NetworkMark key={place.ulid} network={place.network} />
                    ))}
                  </span>
                  <StatusDot status={shownStatusOf(post)} />
                </Link>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}
