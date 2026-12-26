import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { InsideAbility } from '@/features/organizations/types';
import { api } from '@/lib/http';

const BASE = '/api/v1/sso/host-logins';
const key = ['host-logins'] as const;

/** A system of the organization that says who somebody is, with what it signs. */
export interface HostLogin {
  ulid: string;
  name: string;
  enabled: boolean;
  addsPeople: boolean;
  opensStudio: boolean;
  can: InsideAbility[];
  createdBy: string | null;
  lastUsedAt: string | null;
  /** Why the last person that did not come in was refused. */
  lastRefusal: string | null;
  lastRefusedAt: string | null;
}

export type HostLoginPayload = Pick<
  HostLogin,
  'name' | 'enabled' | 'addsPeople' | 'opensStudio' | 'can'
>;

export const useHostLogins = () =>
  useQuery({ queryKey: key, queryFn: () => api.get<HostLogin[]>(BASE) });

function useChange<T, A>(change: (value: T) => Promise<A>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSuccess: () => client.invalidateQueries({ queryKey: key }),
  });
}

/** The answer is the only one with the secret, so it stays out of the cache. */
export const useAddHostLogin = () =>
  useChange((payload: HostLoginPayload) =>
    api.post<HostLogin & { secret: string }>(BASE, payload),
  );

export const useSaveHostLogin = () =>
  useChange(({ ulid, ...payload }: Partial<HostLoginPayload> & { ulid: string }) =>
    api.put<HostLogin>(`${BASE}/${ulid}`, payload),
  );

export const useDeleteHostLogin = () =>
  useChange((ulid: string) => api.delete<null>(`${BASE}/${ulid}`));
