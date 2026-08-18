// TanStack Query bindings for members and invitations.
//
// Accepting an invitation moves somebody from the invitations list to the
// members list, so every invitation mutation invalidates BOTH — the two lists
// are one screen and must never disagree.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { invitationsApi, membersApi } from './api';
import type { AssignableRole, InvitationPayload } from './types';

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
    },
  });
}

export function useRemoveMember() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => membersApi.remove(ulid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: memberKeys.all });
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
