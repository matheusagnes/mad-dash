import { useQuery } from '@tanstack/react-query';
import { Building2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { useSessionStore } from '@/features/auth/session-store';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { toast } from '@/shared/ui/sonner';
import { organizationsApi } from './api';
import { MEMBERSHIP_STALE_MS, organizationKeys } from './queries';

/** Keep the active customer visible when the toolbar collapses to icons. */
export function MobileWorkspaceName() {
  const { t } = useTranslation('operations');
  const demo = useSessionStore((state) => state.user?.demo);
  const query = useQuery({
    queryKey: organizationKeys.membership(),
    queryFn: organizationsApi.membership,
    staleTime: MEMBERSHIP_STALE_MS,
    enabled: !demo,
  });
  const current = query.data?.organizations.find((organization) => organization.current);
  if (demo || !current || (query.data?.organizations.length ?? 0) < 2) return null;
  return (
    <p
      className="truncate border-b border-border bg-card px-4 py-2 text-xs text-muted-foreground sm:hidden"
      title={current.name}
    >
      {t('currentWorkspace', { name: current.name })}
    </p>
  );
}

/** `stay` keeps the person on the page, for one that is about any organization. */
export function WorkspaceSwitcher({ stay = false }: { stay?: boolean }) {
  const { t } = useTranslation('operations');
  const { t: errors } = useTranslation('errors');
  const demo = useSessionStore((state) => state.user?.demo);
  const query = useQuery({
    queryKey: organizationKeys.membership(),
    queryFn: organizationsApi.membership,
    staleTime: MEMBERSHIP_STALE_MS,
    enabled: !demo,
  });
  const [pending, setPending] = useState(false);
  const navigate = useNavigate();
  const current = query.data?.organizations.find((organization) => organization.current);
  if (demo || !current) return null;
  // They have nothing to do with the organization, and the customer has its own switcher.
  if (current.external && query.data?.organizations.length === 1) return null;
  const choose = async (ulid: string) => {
    if (ulid === current.ulid) return;
    setPending(true);
    try {
      await useSessionStore.getState().chooseOrganization(ulid);
      if (!stay) navigate('/home');
      setPending(false);
    } catch (error) {
      toast.error(errors(error instanceof ApiError ? error.code : 'http.unexpected'));
      setPending(false);
    }
  };
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          disabled={pending}
          className="h-11 min-w-0 max-w-36 gap-2 px-2 sm:max-w-56"
          aria-label={t('switchLabel', { name: current.name })}
        >
          <Building2 aria-hidden className="h-4 w-4 shrink-0" />
          <span className={stay ? 'truncate' : 'hidden truncate sm:inline'}>{current.name}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-w-80">
        <DropdownMenuLabel className="whitespace-normal text-xs font-normal">
          {t('switchHint')}
        </DropdownMenuLabel>
        {query.data?.organizations.map((organization) => (
          <DropdownMenuItem
            key={organization.ulid}
            className="min-h-11 whitespace-normal"
            onSelect={() => {
              void choose(organization.ulid);
            }}
            disabled={pending || organization.current}
          >
            {organization.name}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
