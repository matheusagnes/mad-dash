import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';

const PATH = '/api/v1/me/second-factor';
const RULES = '/api/v1/organizations/current/sign-in-rules';

export interface Proof {
  /** Whoever has no password here does not send one. */
  currentPassword?: string;
  /** Whoever has no second factor does not send one. */
  code?: string;
}

export const useBeginFactor = () =>
  useMutation({
    mutationFn: (currentPassword?: string) =>
      api.post<{ secret: string; uri: string }>(PATH, { currentPassword }),
  });

/** Whoever shows the codes refreshes the account after they were read: see SecondFactorSetup. */
export const useConfirmFactor = () =>
  useMutation({
    mutationFn: (code: string) =>
      api.post<{ recoveryCodes: string[] }>(`${PATH}/confirm`, { code }),
  });

export const useRenewCodes = () =>
  useMutation({
    mutationFn: (proof: Proof) =>
      api.post<{ recoveryCodes: string[] }>(`${PATH}/recovery-codes`, proof),
  });

export const useRemoveFactor = () =>
  useMutation({ mutationFn: (proof: Proof) => api.post<null>(`${PATH}/remove`, proof) });

export interface MemberFactor {
  on: boolean;
  /** False when who vouches for the member answers for it. */
  mine: boolean;
  since: string | null;
  /** Why it may not be reset here. */
  kept: 'yourself' | 'owner' | 'elsewhere' | null;
}

const memberPath = (ulid: string) => `/api/v1/organizations/members/${ulid}/second-factor`;
const memberKey = (ulid: string) => ['account', 'second-factor', ulid] as const;

export function useMemberFactor(ulid: string) {
  return useQuery({
    queryKey: memberKey(ulid),
    queryFn: () => api.get<MemberFactor>(memberPath(ulid)),
  });
}

export function useResetFactor(ulid: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => api.delete<null>(memberPath(ulid)),
    onSettled: () => client.invalidateQueries({ queryKey: memberKey(ulid) }),
  });
}

export interface Hours {
  /** 0 is Sunday. */
  days: number[];
  from: string;
  /** One that is not after `from` is of the next day. */
  to: string;
}

export interface SignInRules {
  requireSecondFactor: boolean;
  /** Members with a password that have none yet. */
  withoutSecondFactor: number;
  /** None means any. */
  allowedIps: string[];
  /** None means always. */
  openHours: Hours[];
  timezone: string;
  refusePasswords: boolean;
  /** Whether the organization has another way to sign in. */
  signOn: boolean;
  you: { address: string; network: string; proxyUnknown: boolean };
}

export type SignInRulesChange = Partial<
  Pick<SignInRules, 'requireSecondFactor' | 'allowedIps' | 'openHours' | 'refusePasswords'>
>;

const rulesKey = ['organizations', 'sign-in-rules'] as const;

export function useSignInRules() {
  return useQuery({ queryKey: rulesKey, queryFn: () => api.get<SignInRules>(RULES) });
}

export function useUpdateSignInRules() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (rules: SignInRulesChange) => api.put<SignInRules>(RULES, rules),
    onSuccess: async (rules) => {
      client.setQueryData(rulesKey, rules);
      // Whoever turned it on without having one goes to the page that sets it up.
      await client.invalidateQueries({ queryKey: ['organizations', 'membership'] });
    },
  });
}
