// What the organization knows about each member, like the code of a seller, for the rules
// about which rows they read.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';

export type AttributeOrigin = 'local' | 'scim' | 'saml' | 'ldap' | 'oidc' | 'host';
export interface MemberAttribute {
  name: string;
  values: string[];
  source: AttributeOrigin;
  /** Another origin comes before this one when it is false. */
  used: boolean;
}
export type WrittenAttribute = Pick<MemberAttribute, 'name' | 'values'>;

const all = ['attributes'] as const;
const path = (member: string) => `/api/v1/organizations/members/${member}/attributes`;

export function useAttributeNames() {
  return useQuery({
    queryKey: [...all, 'names'],
    queryFn: () =>
      api.get<{ name: string; members: number }[]>('/api/v1/organizations/current/attributes'),
  });
}

export function useMemberAttributes(member: string) {
  return useQuery({
    queryKey: [...all, member],
    queryFn: () => api.get<MemberAttribute[]>(path(member)),
  });
}

/** Replaces the ones that were written here, and none of a directory. */
export function useSaveMemberAttributes(member: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (attributes: WrittenAttribute[]) =>
      api.put<MemberAttribute[]>(path(member), { attributes }),
    onSuccess: async (saved) => {
      client.setQueryData([...all, member], saved);
      await Promise.all([
        client.invalidateQueries({ queryKey: [...all, 'names'] }),
        // What was reviewed there read the attributes of before.
        client.invalidateQueries({ queryKey: ['row-policy'] }),
      ]);
    },
  });
}
