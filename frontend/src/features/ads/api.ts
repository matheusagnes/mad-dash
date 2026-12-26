import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { api, http } from '@/lib/http';

export const CHANGE_KINDS = ['pause', 'resume', 'creative'] as const;
export type ChangeKind = (typeof CHANGE_KINDS)[number];
export const CHANGE_STATUSES = [
  'draft',
  'confirmed',
  'sending',
  'done',
  'failed',
  'unknown',
] as const;
export type ChangeStatus = (typeof CHANGE_STATUSES)[number];

/** A campaign, or an ad of one. */
export interface Thing {
  level: 'campaign' | 'ad';
  id: string;
  name: string;
  campaignId: string;
  campaignName: string;
  on: boolean;
  state: string;
  /** The budget of a day, and what remains of one for all of its time. */
  daily: number;
  left: number;
  creativeId: string;
  creativeName: string;
}

export interface Creative {
  id: string;
  name: string;
  text: string;
}

export interface AdChange {
  ulid: string;
  network: string;
  /** Null when the account was taken away. */
  accountUlid: string | null;
  accountName: string;
  customer: { ulid: string; name: string } | null;
  currency: string;
  kind: ChangeKind;
  status: ChangeStatus;
  found: Thing;
  creative: Creative | null;
  why: string;
  error: string | null;
  errorReason: string | null;
  proposedBy: string | null;
  confirmedBy: string | null;
  confirmedAt: string | null;
  doneAt: string | null;
  createdAt: string | null;
}

/** A change with all that a person looks at before they confirm it. */
export interface WholeChange extends AdChange {
  readAt: string | null;
  spent: number | null;
  counted: number;
  maySpend: number;
  monthlyCap: number | null;
  digest: string;
  problems: string[];
  canConfirm: boolean;
  asking: boolean;
}

export interface AdAccount {
  ulid: string;
  network: string;
  name: string;
  currency: string;
  customer: { ulid: string; name: string } | null;
  enabled: boolean;
  monthlyCap: number | null;
  works: boolean;
}

export interface NewChange {
  accountUlid: string;
  kind: ChangeKind;
  level: Thing['level'];
  id: string;
  creativeId: string | null;
}

/** The logins that change ads, among the ones that publish, and the app that they come through. */
export const ADS_SERVICE = 'meta_ads';
export const ADS_APP = 'meta_ads_changes';

const base = '/api/v1/campaigns';
const key = ['ads'] as const;

export const useAdChanges = (status: string) =>
  useInfiniteQuery({
    queryKey: [...key, 'list', status],
    initialPageParam: 1,
    queryFn: ({ pageParam }) =>
      http<AdChange[]>(
        `${base}/changes?${new URLSearchParams({ page: String(pageParam), ...(status ? { status } : {}) })}`,
      ),
    getNextPageParam: (last, pages) =>
      pages.reduce((count, page) => count + page.data.length, 0) < Number(last.meta?.total ?? 0) &&
      last.data.length > 0
        ? pages.length + 1
        : undefined,
  });

const isMoving = ({ status, asking }: WholeChange) =>
  status === 'confirmed' || status === 'sending' || asking;

export const useAdChange = (ulid: string) =>
  useQuery({
    queryKey: [...key, 'one', ulid],
    queryFn: () => api.get<WholeChange>(`${base}/changes/${ulid}`),
    refetchInterval: ({ state }) => (state.data && isMoving(state.data) ? 5_000 : false),
  });

export const useAdAccounts = () =>
  useQuery({
    queryKey: [...key, 'accounts'],
    queryFn: () => api.get<AdAccount[]>(`${base}/accounts`),
  });

/** The network is asked, and it limits how much, so nothing is asked again by itself. */
const live = { retry: false, staleTime: 60_000 } as const;

export const useCampaigns = (account: string, campaign: string, enabled: boolean) =>
  useQuery({
    queryKey: [...key, 'campaigns', account, campaign],
    queryFn: () =>
      api.get<Thing[]>(
        `${base}/accounts/${account}/campaigns${campaign ? `?campaign=${encodeURIComponent(campaign)}` : ''}`,
      ),
    enabled,
    ...live,
  });

export const useCreatives = (account: string, enabled: boolean) =>
  useQuery({
    queryKey: [...key, 'creatives', account],
    queryFn: () => api.get<Creative[]>(`${base}/accounts/${account}/creatives`),
    enabled,
    ...live,
  });

export const useAvailableAccounts = (login: string) =>
  useQuery({
    queryKey: [...key, 'available', login],
    queryFn: () =>
      api.get<{ reference: string; name: string; currency: string; added: boolean }[]>(
        `${base}/logins/${login}/accounts`,
      ),
    ...live,
  });

function useChange<Sent, Answer>(change: (sent: Sent) => Promise<Answer>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSettled: () => client.invalidateQueries({ queryKey: key }),
  });
}

/** What decides about a change answers with it. */
function useDecision<Sent>(decide: (sent: Sent) => Promise<WholeChange>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: decide,
    onSuccess: (change) => client.setQueryData([...key, 'one', change.ulid], change),
    // Also after an error: it may say that the network is not as it was on the screen.
    onSettled: () => {
      void client.invalidateQueries({ queryKey: [...key, 'one'] });
      void client.invalidateQueries({ queryKey: [...key, 'list'] });
    },
  });
}

export const usePropose = () =>
  useDecision((body: NewChange) => api.post<WholeChange>(`${base}/changes`, body));
export const useRefresh = (ulid: string) =>
  useDecision(() => api.post<WholeChange>(`${base}/changes/${ulid}/refresh`));
export const useConfirm = (ulid: string) =>
  useDecision((digest: string) =>
    api.post<WholeChange>(`${base}/changes/${ulid}/confirm`, { digest }),
  );
export const useLook = (ulid: string) =>
  useDecision(() => api.post<WholeChange>(`${base}/changes/${ulid}/look`));
export const useResolve = (ulid: string) =>
  useDecision((isDone: boolean) =>
    api.post<WholeChange>(`${base}/changes/${ulid}/resolve`, { isDone }),
  );
export const useDiscard = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => api.delete(`${base}/changes/${ulid}`),
    onSuccess: () => client.invalidateQueries({ queryKey: [...key, 'list'] }),
  });
};

export const useAddAccount = () =>
  useChange((body: { login: string; reference: string; customerUlid: string | null }) =>
    api.post<AdAccount>(`${base}/accounts`, body),
  );
export const useChangeAccount = () =>
  useChange(({ ulid, ...body }: { ulid: string; enabled?: boolean; monthlyCap?: number | null }) =>
    api.patch<AdAccount>(`${base}/accounts/${ulid}`, body),
  );
export const useRemoveAccount = () =>
  useChange((ulid: string) => api.delete(`${base}/accounts/${ulid}`));

/** Money in the currency of the ad account, in the language of who reads. */
export function sayMoney(amount: number, currency: string, language: string): string {
  try {
    return new Intl.NumberFormat(language, { style: 'currency', currency }).format(amount);
  } catch {
    return `${amount} ${currency}`; // a code that the browser does not take for a currency
  }
}

/** Why a change was not made. The network has no words here, only codes. */
export const sayReason = (error: string, t: TFunction) =>
  t(`ads:reasons.${error}`, { defaultValue: t('ads:reasons.other') });
