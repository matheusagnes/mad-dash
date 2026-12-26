/**
 * Who is in this workspace, and WHERE THEY CAME FROM.
 *
 * The `source` column is the whole point. Once a directory is provisioning,
 * "why does this person have editor?" has three possible answers — a human
 * granted it, a SAML login mapped it, or SCIM pushed it — and an admin who
 * cannot tell them apart cannot debug either system. A deactivated membership
 * stays listed, greyed, because "she was offboarded last Tuesday" is an answer
 * and "she is not in the list" is not.
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { useProvisionedMembers } from '../../sso/queries';
import type { ProvisionSource } from '../../sso/types';

const SOURCE_VARIANT: Record<ProvisionSource, 'default' | 'secondary' | 'outline'> = {
  scim: 'default',
  saml: 'secondary',
  host: 'secondary',
  local: 'outline',
};

export function ProvisionedMembersTable({ enabled }: { enabled: boolean }) {
  const { t } = useTranslation('settings');
  const [page, setPage] = useState(1);
  const members = useProvisionedMembers(page, enabled);

  if (members.isPending) return <Skeleton className="h-24" />;
  if (!members.data) return null;

  const { total, perPage } = members.data;
  const pages = Math.max(1, Math.ceil(total / perPage));

  return (
    <div className="flex flex-col gap-3">
      <div>
        <h3 className="text-sm font-semibold">{t('sso.members.title')}</h3>
        <p className="text-xs text-muted-foreground">{t('sso.members.subtitle')}</p>
      </div>

      {members.data.members.length === 0 ? (
        <p className="rounded-lg border border-dashed p-4 text-center text-xs text-muted-foreground">
          {t('sso.members.empty')}
        </p>
      ) : (
        <div className="overflow-x-auto rounded-lg border">
          <table className="w-full text-sm">
            <caption className="sr-only">{t('sso.members.title')}</caption>
            <thead className="bg-secondary/40 text-xs text-muted-foreground">
              <tr>
                <th scope="col" className="px-3 py-2 text-left font-medium">
                  {t('sso.members.person')}
                </th>
                <th scope="col" className="px-3 py-2 text-left font-medium">
                  {t('sso.members.role')}
                </th>
                <th scope="col" className="px-3 py-2 text-left font-medium">
                  {t('sso.members.source')}
                </th>
                <th scope="col" className="px-3 py-2 text-left font-medium">
                  {t('sso.members.status')}
                </th>
              </tr>
            </thead>
            <tbody>
              {members.data.members.map((member) => (
                <tr key={member.ulid} className="border-t">
                  <td className="px-3 py-2">
                    <span className={member.active ? '' : 'text-muted-foreground line-through'}>
                      {member.name}
                    </span>
                    <span className="block text-xs text-muted-foreground">{member.email}</span>
                  </td>
                  <td className="px-3 py-2 text-xs">{t(`sso.roles.${member.role}`, member.role)}</td>
                  <td className="px-3 py-2">
                    <Badge variant={SOURCE_VARIANT[member.source] ?? 'outline'}>
                      {t(`sso.members.sources.${member.source}`)}
                    </Badge>
                  </td>
                  <td className="px-3 py-2 text-xs">
                    {member.active ? (
                      t('sso.members.active')
                    ) : (
                      <span className="text-muted-foreground">{t('sso.members.deactivated')}</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {pages > 1 && (
        <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
          <span>{t('sso.members.page', { page, pages, count: total })}</span>
          <div className="flex gap-2">
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={page <= 1}
              onClick={() => setPage((current) => Math.max(1, current - 1))}
            >
              {t('sso.members.previous')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={page >= pages}
              onClick={() => setPage((current) => Math.min(pages, current + 1))}
            >
              {t('sso.members.next')}
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
