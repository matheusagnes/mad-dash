/**
 * Who is already inside the organization, with the two admin actions the API
 * exposes: change a role, remove a member.
 *
 * The owner row is read-only on purpose — the backend refuses both operations
 * on it (403), so offering the controls would only produce a toast.
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { MemberAttributesDialog } from '@/features/access/components/MemberAttributesDialog';
import { MemberSessionsDialog } from '@/features/account/MemberSessionsDialog';
import { useSessionStore } from '@/features/auth/session-store';
import { useCurrentRole } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { useMembers, useRemoveMember, useUpdateMemberRole, useUpdateMonitoring } from '../queries';
import { ASSIGNABLE_ROLES, type AssignableRole, type OrganizationMember } from '../types';

export function MembersPanel() {
  const { t } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const { data, isPending } = useMembers();
  const roleMutation = useUpdateMemberRole();
  const removeMutation = useRemoveMember();
  const monitoring = useUpdateMonitoring();
  const { role } = useCurrentRole();
  const me = useSessionStore((state) => state.user?.ulid);
  const [attributesOf, setAttributesOf] = useState<OrganizationMember | null>(null);
  const [sessionsOf, setSessionsOf] = useState<OrganizationMember | null>(null);

  const onError = (failure: unknown) =>
    toast.error(
      tErrors(failure instanceof ApiError ? failure.code : 'http.unexpected', {
        defaultValue: tErrors('http.unexpected'),
      }),
    );

  const changeRole = (member: OrganizationMember, role: AssignableRole) =>
    roleMutation.mutate({ ulid: member.ulid, role }, { onError });

  const remove = (member: OrganizationMember) =>
    removeMutation.mutate(member.ulid, {
      onSuccess: () => toast.success(t('settings.members.removed', { name: member.name })),
      onError,
    });

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h2 className="text-base font-semibold text-foreground">{t('settings.members.title')}</h2>
        <p className="text-sm text-muted-foreground">{t('settings.members.subtitle')}</p>
        <p className="mt-2 text-sm text-muted-foreground">{t('operations:grantHelp')}</p>
      </header>

      {isPending ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-12 w-full" />
        </div>
      ) : (data?.length ?? 0) === 0 ? (
        <EmptyState title={t('settings.members.empty')} />
      ) : (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {data?.map((member) => (
            <li
              key={member.ulid}
              className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
            >
              <div className="min-w-0">
                <p className="truncate text-sm font-medium text-foreground">{member.name}</p>
                <p className="truncate text-xs text-muted-foreground">{member.email}</p>
              </div>

              {!member.external && (
                <label className="flex min-h-11 items-center gap-2 text-sm">
                  <Switch
                    checked={Boolean(member.operationalMonitoring)}
                    disabled={monitoring.isPending}
                    aria-label={t('operations:grantFor', { name: member.name })}
                    onCheckedChange={(enabled) =>
                      monitoring.mutate({ ulid: member.ulid, enabled }, { onError })
                    }
                  />
                  {t('operations:grantLabel')}
                </label>
              )}

              <Button
                size="sm"
                variant="ghost"
                aria-label={t('settings:attributes.title', { name: member.name })}
                onClick={() => setAttributesOf(member)}
              >
                {t('settings:attributes.action')}
              </Button>

              {member.ulid !== me && (member.role !== 'owner' || role === 'owner') && (
                <Button
                  size="sm"
                  variant="ghost"
                  aria-label={t('account:sessions.manageNamed', { name: member.name })}
                  onClick={() => setSessionsOf(member)}
                >
                  {t('account:sessions.manage')}
                </Button>
              )}

              {member.external ? (
                <Link
                  to="/customers"
                  className="rounded text-sm text-muted-foreground underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  {t('customers:person')}
                </Link>
              ) : member.role === 'owner' ? (
                <span className="text-sm text-muted-foreground">
                  {t('settings.members.roles.owner')}
                </span>
              ) : (
                <div className="flex shrink-0 items-center gap-2">
                  <Select
                    value={member.role}
                    onValueChange={(next) => changeRole(member, next as AssignableRole)}
                  >
                    <SelectTrigger
                      className="h-9 w-36"
                      aria-label={t('settings.members.roleFor', { name: member.name })}
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {ASSIGNABLE_ROLES.map((role) => (
                        <SelectItem key={role} value={role}>
                          {t(`settings.members.roles.${role}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="text-destructive hover:text-destructive"
                    disabled={removeMutation.isPending}
                    onClick={() => remove(member)}
                  >
                    {t('settings.members.remove')}
                  </Button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      <MemberAttributesDialog member={attributesOf} onClose={() => setAttributesOf(null)} />
      <MemberSessionsDialog member={sessionsOf} onClose={() => setSessionsOf(null)} />
    </section>
  );
}
