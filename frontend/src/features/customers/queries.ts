import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useSessionStore } from '@/features/auth/session-store';
import { useCurrentRole } from '@/features/organizations/queries';
import { type CustomerDetail, type CustomerPayload, customersApi } from './api';
import { useOpenCustomer } from './open-customer';

export const customerKeys = {
  all: ['customers'] as const,
  list: () => [...customerKeys.all, 'list'] as const,
  detail: (ulid: string) => [...customerKeys.all, 'detail', ulid] as const,
};

export function useCustomers(enabled = true) {
  // The demonstration has none, and refuses the question.
  const demo = useSessionStore((state) => state.user?.demo);
  return useQuery({
    queryKey: customerKeys.list(),
    queryFn: () => customersApi.list(),
    enabled: enabled && !demo,
    staleTime: 60_000,
  });
}

export const useCustomer = (ulid: string) =>
  useQuery({ queryKey: customerKeys.detail(ulid), queryFn: () => customersApi.show(ulid) });

/** Whether there is a page of customers: administrators make them, others may work for one. */
export function useHasCustomers(): boolean {
  const { role, isAdmin } = useCurrentRole();
  const { external } = useOpenCustomer();
  const list = useCustomers(role !== null && !isAdmin && !external);
  return isAdmin || (list.data?.length ?? 0) > 0;
}

export function useCreateCustomer() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (payload: CustomerPayload) => customersApi.create(payload),
    onSuccess: (customer) => {
      client.setQueryData(customerKeys.detail(customer.ulid), customer);
      void client.invalidateQueries({ queryKey: customerKeys.list() });
    },
  });
}

/**
 * Something done to one customer. Who sees what may be another thing after it, in any list, so
 * everything is asked for again.
 */
export function useCustomerChange<T>(ulid: string, change: (value: T) => Promise<unknown>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSuccess: (answer) => {
      if (answer && typeof answer === 'object' && 'own' in answer) {
        client.setQueryData(customerKeys.detail(ulid), answer as CustomerDetail);
      }
      void client.invalidateQueries();
    },
  });
}

export function useDeleteCustomer(ulid: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => customersApi.remove(ulid),
    onSuccess: () => {
      client.removeQueries({ queryKey: customerKeys.detail(ulid) });
      void client.invalidateQueries({ queryKey: customerKeys.list() });
    },
  });
}
