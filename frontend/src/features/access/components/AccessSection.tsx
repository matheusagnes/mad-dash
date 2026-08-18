/**
 * The "Acesso" panel shared by the connection form and the collection dialog:
 * one switch ("restrict access") plus a member multi-select, saved with a
 * single PUT.
 *
 * It SELF-GATES on the caller's role — it renders nothing at all for a member
 * below admin, and its two supporting queries stay disabled — so a parent can
 * mount it unconditionally. That is a convenience, never a security boundary:
 * the endpoints behind it are `org.role:admin` server-side.
 *
 * Draft state falls back to the server answer instead of being copied into it
 * by an effect, so a refetch that lands mid-edit never clobbers what the admin
 * is typing, and a successful save simply drops the draft.
 */
import { Lock } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole, useOrganizationMembers } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { useAccess, useUpdateAccess } from '../queries';
import type { AccessSubject } from '../types';

export function AccessSection({ subject, ulid }: { subject: AccessSubject; ulid: string }) {
  const { t } = useTranslation('common');
  const { isAdmin } = useCurrentRole();

  const access = useAccess(subject, ulid, isAdmin);
  const members = useOrganizationMembers(isAdmin);
  const save = useUpdateAccess(subject, ulid);

  // null = "follow the server"; anything else is an unsaved edit.
  const [draftRestricted, setDraftRestricted] = useState<boolean | null>(null);
  const [draftGranted, setDraftGranted] = useState<string[] | null>(null);

  if (!isAdmin) return null;

  const serverRestricted = access.data?.restricted ?? false;
  const serverGranted = (access.data?.members ?? []).map((member) => member.ulid);

  const restricted = draftRestricted ?? serverRestricted;
  const granted = draftGranted ?? serverGranted;

  const dirty =
    restricted !== serverRestricted ||
    granted.length !== serverGranted.length ||
    granted.some((memberUlid) => !serverGranted.includes(memberUlid));

  const toggleMember = (memberUlid: string) => {
    setDraftGranted(
      granted.includes(memberUlid)
        ? granted.filter((current) => current !== memberUlid)
        : [...granted, memberUlid],
    );
  };

  const submit = () => {
    save.mutate(
      { restricted, userIds: restricted ? granted : [] },
      {
        onSuccess: () => {
          setDraftRestricted(null);
          setDraftGranted(null);
          toast.success(t('access.saved'));
        },
        onError: (error) => toast.error(error instanceof ApiError ? error.message : String(error)),
      },
    );
  };

  return (
    <section
      aria-labelledby={`access-title-${ulid}`}
      className="flex flex-col gap-4 rounded-lg border border-border p-4"
    >
      <div className="flex items-start gap-3">
        <Lock aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1">
          <h2 id={`access-title-${ulid}`} className="text-sm font-semibold text-foreground">
            {t('access.title')}
          </h2>
          <p className="text-xs text-muted-foreground">{t('access.description')}</p>
        </div>
      </div>

      {access.isPending && <Skeleton className="h-20 w-full" aria-hidden />}

      {access.isError && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {t('access.loadFailed')}
        </p>
      )}

      {access.isSuccess && (
        <>
          <label className="flex items-center justify-between gap-4">
            <span className="flex flex-col">
              <span className="text-sm font-medium text-foreground">{t('access.restrict')}</span>
              <span className="text-xs text-muted-foreground">{t('access.restrictHint')}</span>
            </span>
            <Switch checked={restricted} onCheckedChange={setDraftRestricted} />
          </label>

          {restricted && (
            <div className="flex flex-col gap-2">
              <span className="text-sm font-medium text-foreground">{t('access.members')}</span>

              {members.isPending && <Skeleton className="h-16 w-full" aria-hidden />}

              {members.isSuccess &&
                (members.data.length === 0 ? (
                  <p className="text-xs text-muted-foreground">{t('access.membersEmpty')}</p>
                ) : (
                  <ul className="max-h-56 overflow-y-auto rounded-md border border-border">
                    {members.data.map((member) => (
                      <li key={member.ulid} className="border-b border-border last:border-b-0">
                        <label className="flex cursor-pointer items-center gap-3 px-3 py-2 hover:bg-accent">
                          <Checkbox
                            checked={granted.includes(member.ulid)}
                            onCheckedChange={() => toggleMember(member.ulid)}
                          />
                          <span className="min-w-0 flex-1">
                            <span className="block truncate text-sm text-foreground">
                              {member.name}
                            </span>
                            <span className="block truncate text-xs text-muted-foreground">
                              {member.email}
                            </span>
                          </span>
                        </label>
                      </li>
                    ))}
                  </ul>
                ))}

              {/* Admins and owners are never listed: they always see everything. */}
              <p className="text-xs text-muted-foreground">{t('access.adminsAlwaysSee')}</p>
            </div>
          )}

          <div className="flex justify-end">
            <Button type="button" size="sm" disabled={!dirty || save.isPending} onClick={submit}>
              {t('access.save')}
            </Button>
          </div>
        </>
      )}
    </section>
  );
}
