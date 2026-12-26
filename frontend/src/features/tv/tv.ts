/** What the address of the TV mode says, and how its data is kept. */
import { QueryClient } from '@tanstack/react-query';
import { ApiError } from '@/lib/http';

/** Seconds that a tab of a dashboard stays, and between two reads of its numbers. */
export const TURNS = [15, 30, 60, 120, 300] as const;
export const REFRESHES = [60, 300, 900, 1800, 3600] as const;

const MAX_DASHBOARDS = 50;

export interface TvPlan {
  dashboards: string[];
  turnS: number;
  refreshS: number;
}

function between(text: string | null, min: number, max: number, usual: number): number {
  const value = Number(text);
  return text && Number.isFinite(value) ? Math.min(max, Math.max(min, Math.round(value))) : usual;
}

export function readPlan(search: URLSearchParams): TvPlan {
  const asked = search.getAll('d').flatMap((list) => list.split(','));
  const dashboards = [...new Set(asked)].filter((ulid) => /^[0-9a-z]{26}$/i.test(ulid));
  return {
    dashboards: dashboards.slice(0, MAX_DASHBOARDS),
    turnS: between(search.get('turn'), 5, 3600, 60),
    refreshS: between(search.get('refresh'), 30, 86_400, 300),
  };
}

export function tvAddress(plan: TvPlan, theme: string): string {
  const search = new URLSearchParams({
    d: plan.dashboards.join(','),
    turn: String(plan.turnS),
    refresh: String(plan.refreshS),
  });
  if (theme) search.set('theme', theme);
  return `/tv?${search.toString().replaceAll('%2C', ',')}`;
}

/**
 * The numbers of the TV. They stay in memory for as long as it is on, so without a network it shows
 * the last ones. There is one answer for each card, so it does not grow with the hours.
 */
export function tvQueries(refreshS: number): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        gcTime: Infinity,
        staleTime: refreshS * 1000,
        refetchInterval: refreshS * 1000,
        refetchOnWindowFocus: false,
        retry: (failures, error) => {
          if (!(error instanceof ApiError)) return false;
          // The network, or a server that is starting again: it comes back.
          if ([0, 502, 503, 504].includes(error.status)) return true;
          return (error.status >= 500 || error.status === 429) && failures < 5;
        },
        retryDelay: (failures) => Math.min(30_000, 1000 * 2 ** failures),
      },
    },
  });
}
