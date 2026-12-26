import type { MetricRef } from '../api';
import { GRAINS, type Grain, type View } from './view';

export const MOST_COMPARED = 6;
export const USUAL_PERIOD = 'last-12-months-with-current';

/** What the page shows is in its address, to be sent to somebody. */
export interface Seen {
  metrics: MetricRef[];
  view: Exclude<View, null>;
  /** As `last-30-days`, or two days, or empty for all of it. */
  period: string;
}

export function readAddress(params: URLSearchParams): Seen {
  const metrics = params.getAll('m').flatMap((written) => {
    const at = written.indexOf('.');
    return at > 0 ? [{ dataset: written.slice(0, at), name: written.slice(at + 1) }] : [];
  });
  const field = params.get('by');
  const grain = params.get('grain') as Grain;
  return {
    metrics: metrics.slice(0, MOST_COMPARED),
    view: field ? { field } : { grain: GRAINS.includes(grain) ? grain : 'month' },
    period: params.get('period') ?? USUAL_PERIOD,
  };
}

export const compareHref = (ids: string[]) =>
  `/metrics/compare?${new URLSearchParams(ids.map((id) => ['m', id])).toString()}`;
