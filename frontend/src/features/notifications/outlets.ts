import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';
import type { DashboardSubscription } from './types';

type Scheduled = Pick<
  DashboardSubscription,
  'scheduleKind' | 'hour' | 'weekday' | 'monthday' | 'timezone'
>;

/** Where all the rows of a card are kept at another service, always as they are now. */
export interface Outlet extends Scheduled {
  ulid: string;
  name: string;
  connector: string;
  /** The title of the service. */
  service: string;
  /** Nothing for who may not know with which account it is sent. */
  connection: { ulid: string; name: string } | null;
  /** The one of BigQuery. */
  table: string | null;
  /** Where the rows are, after the first time. */
  url: string | null;
  enabled: boolean;
  needsAccessReview: boolean;
  delivery: {
    status: string;
    startedAt: string;
    finishedAt: string | null;
    reason?: string;
  } | null;
  lastSentAt: string | null;
  rows: number | null;
  customer?: { ulid: string; name: string } | null;
}

export interface OutletPayload extends Scheduled {
  connection: string;
  name: string;
  table?: string;
  /** Makes another spreadsheet, and leaves the one from before as it is. */
  startOver?: boolean;
  enabled: boolean;
  customerUlid?: string | null;
}

const at = (widget: string) => `/api/v1/widgets/${widget}/outlets`;

export const outletsApi = {
  list: (widget: string) => api.get<Outlet[]>(at(widget)),
  create: (widget: string, payload: OutletPayload) => api.post<Outlet>(at(widget), payload),
  update: (widget: string, ulid: string, payload: Partial<OutletPayload>) =>
    api.patch<Outlet>(`${at(widget)}/${ulid}`, payload),
  send: (widget: string, ulid: string) => api.post<Outlet>(`${at(widget)}/${ulid}/send`),
  remove: (widget: string, ulid: string) => api.delete<null>(`${at(widget)}/${ulid}`),
};

const key = (widget: string) => ['outlets', widget] as const;

/** One that is on its way is looked at again after this, and the others after the second. */
const SOON = 4_000;
const LATER = 30_000;

export const useOutlets = (widget: string) =>
  useQuery({
    queryKey: key(widget),
    queryFn: () => outletsApi.list(widget),
    refetchInterval: (query) =>
      query.state.data?.some((one) => one.delivery?.status === 'started') ? SOON : LATER,
  });

function useChange<Sent, Got>(widget: string, change: (sent: Sent) => Promise<Got>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSettled: () => client.invalidateQueries({ queryKey: key(widget) }),
  });
}

export const useSaveOutlet = (widget: string) =>
  useChange(widget, ({ ulid, ...payload }: OutletPayload & { ulid: string | null }) =>
    ulid === null ? outletsApi.create(widget, payload) : outletsApi.update(widget, ulid, payload),
  );

export const useToggleOutlet = (widget: string) =>
  useChange(widget, ({ ulid, enabled }: { ulid: string; enabled: boolean }) =>
    outletsApi.update(widget, ulid, { enabled }),
  );

/** The answer comes before the rows are sent, so how it went is asked a moment later. */
export function useSendOutlet(widget: string) {
  const client = useQueryClient();
  const refresh = () => void client.invalidateQueries({ queryKey: key(widget) });
  return useMutation({
    mutationFn: (ulid: string) => outletsApi.send(widget, ulid),
    onSuccess: () => {
      refresh();
      setTimeout(refresh, SOON);
    },
  });
}

export const useRemoveOutlet = (widget: string) =>
  useChange(widget, (ulid: string) => outletsApi.remove(widget, ulid));
