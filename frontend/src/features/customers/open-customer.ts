/**
 * For the people of a customer: which of their customers is on the screen. The server narrows
 * the lists to it, and the studio has its logo and color.
 */
import { useQuery } from '@tanstack/react-query';
import { create } from 'zustand';
import { queryClient } from '@/app/query-client';
import { organizationsApi } from '@/features/organizations/api';
import { MEMBERSHIP_STALE_MS, organizationKeys } from '@/features/organizations/queries';
import type { Membership, OpenCustomer } from '@/features/organizations/types';
import { setCustomerGetter } from '@/lib/http';
import { seenAs } from './seen-as';

export const CUSTOMER_STORAGE_KEY = 'md.session.customer';

function kept(): string | null {
  try {
    return sessionStorage.getItem(CUSTOMER_STORAGE_KEY);
  } catch {
    return null;
  }
}

const useChosen = create<{ ulid: string | null }>()(() => ({ ulid: kept() }));

const currentOf = (membership: Membership | undefined) =>
  membership?.organizations.find((organization) => organization.current);

/** The chosen one, while it is still theirs. */
export function openCustomer(
  membership: Membership | undefined,
  chosen: string | null,
): OpenCustomer | undefined {
  const customers = currentOf(membership)?.customers ?? [];
  return customers.find((customer) => customer.ulid === chosen) ?? customers[0];
}

setCustomerGetter(
  () =>
    openCustomer(
      queryClient.getQueryData<Membership>(organizationKeys.membership()),
      useChosen.getState().ulid,
    )?.ulid ?? seenAs(),
);

export function chooseCustomer(ulid: string): void {
  useChosen.setState({ ulid });
  try {
    sessionStorage.setItem(CUSTOMER_STORAGE_KEY, ulid);
  } catch {
    /* It still works in memory. */
  }
  // What is on the screen is of the other one.
  void queryClient.resetQueries({
    predicate: (query) => query.queryKey[0] !== organizationKeys.all[0],
  });
}

/** External is for who is of a customer. Everybody else has no customer open. */
export function useOpenCustomer(): {
  /** Until it is known, a list would come with what is of every customer of the person. */
  isPending: boolean;
  external: boolean;
  customer?: OpenCustomer;
  customers: OpenCustomer[];
} {
  const membership = useQuery({
    queryKey: organizationKeys.membership(),
    queryFn: () => organizationsApi.membership(),
    staleTime: MEMBERSHIP_STALE_MS,
  });
  const chosen = useChosen((state) => state.ulid);
  const current = currentOf(membership.data);
  return {
    isPending: membership.isPending,
    external: current?.external === true,
    customer: openCustomer(membership.data, chosen),
    customers: current?.customers ?? [],
  };
}

const OPEN = ['/', '/home', '/dashboards', '/settings/account'];

/** The server has nothing else for them. */
export const isOpenToCustomers = (path: string): boolean =>
  OPEN.includes(path.replace(/(.)\/+$/, '$1')) || /^\/dashboards\/[^/]+\/?$/.test(path);
