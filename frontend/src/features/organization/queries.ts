// TanStack Query bindings for members and invitations.
//
// Accepting an invitation moves somebody from the invitations list to the
// members list, so every invitation mutation invalidates BOTH — the two lists
// are one screen and must never disagree.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { groupKeys } from '@/features/access/groups';
import { accessKeys } from '@/features/access/queries';
import { organizationKeys } from '@/features/organizations/queries';
import { operationKeys } from '@/features/operations/api';
import { invitationsApi, membersApi } from './api';
import type { AssignableRole, InvitationPayload, OrganizationMember } from './types';

export const memberKeys = {
  all: ['organization', 'members'] as const,
};

export const invitationKeys = {
  all: ['organization', 'invitations'] as const,
};

export function useMembers(enabled = true) {
  return useQuery({
    queryKey: memberKeys.all,
    queryFn: () => membersApi.list(),
    enabled,
  });
}

export function useUpdateMonitoring() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, enabled }: { ulid: string; enabled: boolean }) =>
      membersApi.monitoring(ulid, enabled),
    onSuccess: async (updated) => {
      client.setQueryData<OrganizationMember[]>(memberKeys.all, (members) =>
        members?.map((member) =>
          member.ulid === updated.ulid
            ? { ...member, operationalMonitoring: updated.operationalMonitoring }
            : member,
        ),
      );
      await Promise.all([
        client.invalidateQueries({ queryKey: memberKeys.all }),
        client.invalidateQueries({ queryKey: operationKeys }),
      ]);
    },
  });
}

export function useInvitations(enabled = true) {
  return useQuery({
    queryKey: invitationKeys.all,
    queryFn: () => invitationsApi.list(),
    enabled,
  });
}

export function useUpdateMemberRole() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, role }: { ulid: string; role: AssignableRole }) =>
      membersApi.updateRole(ulid, role),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: memberKeys.all });
      void queryClient.invalidateQueries({ queryKey: organizationKeys.members() });
      void queryClient.invalidateQueries({ queryKey: groupKeys });
      void queryClient.invalidateQueries({ queryKey: accessKeys.all });
    },
  });
}

export function useRemoveMember() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => membersApi.remove(ulid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: memberKeys.all });
      void queryClient.invalidateQueries({ queryKey: organizationKeys.members() });
      void queryClient.invalidateQueries({ queryKey: groupKeys });
      void queryClient.invalidateQueries({ queryKey: accessKeys.all });
    },
  });
}

export function useCreateInvitation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: InvitationPayload) => invitationsApi.create(payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: invitationKeys.all });
    },
  });
}

export function useRevokeInvitation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => invitationsApi.revoke(ulid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: invitationKeys.all });
    },
  });
}

export function useResendInvitation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => invitationsApi.resend(ulid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: invitationKeys.all });
    },
  });
}
