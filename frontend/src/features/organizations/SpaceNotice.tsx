import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { useSessionStore } from '@/features/auth/session-store';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import { organizationsApi } from './api';
import { MEMBERSHIP_STALE_MS, organizationKeys } from './queries';

/** Says that what is changed here is in a space, and leads back to the organization. */
export function SpaceNotice() {
  const { t } = useTranslation('contentCode');
  const demo = useSessionStore((state) => state.user?.demo);
  const query = useQuery({
    queryKey: organizationKeys.membership(),
    queryFn: organizationsApi.membership,
    staleTime: MEMBERSHIP_STALE_MS,
    enabled: !demo,
  });
  const navigate = useNavigate();
  const [leaving, setLeaving] = useState(false);
  const current = query.data?.organizations.find((organization) => organization.current);
  const home = current?.spaceOf;
  if (current === undefined || home === undefined) return null;

  const leave = async () => {
    setLeaving(true);
    try {
      await useSessionStore.getState().chooseOrganization(home);
      navigate('/settings/content-as-code');
    } catch (error) {
      toast.error(errorText(error));
    }
    setLeaving(false);
  };

  return (
    <div
      role="note"
      className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-border bg-amber-50 px-4 py-1.5 text-xs text-amber-900 dark:bg-amber-950 dark:text-amber-100"
    >
      <p className="min-w-0 flex-1 basis-60">{t('spaces.inside')}</p>
      <Button size="sm" variant="outline" disabled={leaving} onClick={() => void leave()}>
        {t('spaces.leave')}
      </Button>
    </div>
  );
}
