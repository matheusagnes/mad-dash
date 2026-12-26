import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { AuthShell } from '@/app/layouts/AuthLayout';
import { RouteFallback } from '@/app/layouts/RouteFallback';
import { authApi } from '@/features/auth/api';
import { useSessionStore } from '@/features/auth/session-store';
import { organizationsApi } from '@/features/organizations/api';
import { MEMBERSHIP_STALE_MS, organizationKeys } from '@/features/organizations/queries';
import { WorkspaceSwitcher } from '@/features/organizations/WorkspaceSwitcher';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { toast } from '@/shared/ui/sonner';
import { SecondFactorSetup } from './SecondFactorSetup';

const reasons = {
  'auth.network_refused': 'network',
  'auth.outside_hours': 'hours',
  'auth.sso_required': 'sso',
} as const;

/**
 * Stands in for the whole studio while a rule of the current organization keeps the person
 * out. The server refuses everything else anyway.
 */
export function OrganizationGate({ children }: { children: ReactNode }) {
  const { t } = useTranslation('account');
  const client = useQueryClient();
  const navigate = useNavigate();
  const clearSession = useSessionStore((state) => state.clearSession);
  const membership = useQuery({
    queryKey: organizationKeys.membership(),
    queryFn: () => organizationsApi.membership(),
    staleTime: MEMBERSHIP_STALE_MS,
  });

  if (membership.isPending) return <RouteFallback />;
  const current = membership.data?.organizations.find((organization) => organization.current);
  if (!current?.secondFactorMissing && !current?.refusedBy) return children;

  const leave = async () => {
    try {
      await authApi.logout();
    } catch {
      /* It ends by itself on the server. */
    }
    clearSession();
    void navigate('/login', { replace: true });
  };
  const reason = current.refusedBy && reasons[current.refusedBy];

  return (
    <AuthShell>
      <Card className="w-full max-w-md">
        <CardHeader>
          <CardTitle as="h1">
            {reason ? t(`refused.${reason}.title`) : t('factor.requiredTitle')}
          </CardTitle>
          <CardDescription>
            {reason
              ? t(`refused.${reason}.hint`, { name: current.name })
              : t('factor.requiredHint', { name: current.name })}
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-6">
          {reason ? (
            <Button
              className="self-start"
              disabled={membership.isFetching}
              onClick={() => void (reason === 'sso' ? leave() : membership.refetch())}
            >
              {t(reason === 'sso' ? 'refused.sso.action' : 'common:retry')}
            </Button>
          ) : (
            <SecondFactorSetup
              onDone={() => {
                toast.success(t('factor.turnedOn'));
                void client.invalidateQueries({ queryKey: organizationKeys.membership() });
              }}
            />
          )}
          <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-4">
            {(membership.data?.organizations.length ?? 0) > 1 ? <WorkspaceSwitcher /> : <span />}
            <Button variant="ghost" onClick={() => void leave()}>
              {t('common:user.logout')}
            </Button>
          </div>
        </CardContent>
      </Card>
    </AuthShell>
  );
}
