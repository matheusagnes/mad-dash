import { Lock } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole, useOrganizationMembers } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { type SharedRows, sharedRowsOf } from '@/features/customers/api';
import { SharedRowsDialog } from '@/features/customers/SharedRowsDialog';
import { groupName } from '../group-name';
import { useAccess, useUpdateAccess } from '../queries';
import type { AccessPermission, AccessQueries, AccessSubject } from '../types';

export function AccessSection({
  subject,
  ulid,
  canManageAccess,
}: {
  subject: AccessSubject;
  ulid: string;
  canManageAccess?: boolean;
}) {
  const { t } = useTranslation('common');
  const { isAdmin } = useCurrentRole();
  const enabled = canManageAccess ?? isAdmin;
  const access = useAccess(subject, ulid, enabled);
  const members = useOrganizationMembers(enabled);
  const save = useUpdateAccess(subject, ulid);
  const [opens, setOpens] = useState<SharedRows[] | null>(null);
  const [draftRestricted, setDraftRestricted] = useState<boolean | null>(null);
  const [draftUsers, setDraftUsers] = useState<string[] | null>(null);
  const [draftGroups, setDraftGroups] = useState<string[] | null>(null);
  const [userLevels, setUserLevels] = useState<Record<string, AccessPermission>>({});
  const [groupLevels, setGroupLevels] = useState<Record<string, AccessPermission>>({});
  const [userQueries, setUserQueries] = useState<Record<string, AccessQueries>>({});
  const [groupQueries, setGroupQueries] = useState<Record<string, AccessQueries>>({});
  if (!enabled) return null;
  const state = access.data;
  const restricted = draftRestricted ?? state?.restricted ?? false;
  const serverUsers = state?.members.map((member) => member.ulid) ?? [];
  const serverGroups = state?.groups?.map((group) => group.ulid) ?? [];
  const users = draftUsers ?? serverUsers;
  const selectedGroups = draftGroups ?? serverGroups;
  const availableGroups = state?.availableGroups;
  // The people of a customer get in through its group.
  const people = members.data?.filter((member) => !member.external) ?? [];
  const userLevel = (id: string) =>
    userLevels[id] ?? state?.members.find((member) => member.ulid === id)?.permission ?? 'edit';
  const groupLevel = (id: string) =>
    groupLevels[id] ?? state?.groups?.find((group) => group.ulid === id)?.permission ?? 'edit';
  const savedQueries = (
    list: { ulid: string; queries?: AccessQueries }[] | undefined,
    id: string,
  ) => list?.find((one) => one.ulid === id)?.queries ?? 'sql';
  const userAsks = (id: string) => userQueries[id] ?? savedQueries(state?.members, id);
  const groupAsks = (id: string) => groupQueries[id] ?? savedQueries(state?.groups, id);
  const changed = (current: string[], initial: string[]) =>
    current.length !== initial.length || current.some((id) => !initial.includes(id));
  const dirty =
    restricted !== state?.restricted ||
    changed(users, serverUsers) ||
    changed(selectedGroups, serverGroups) ||
    users.some(
      (id) =>
        userLevel(id) !==
        (state?.members.find((member) => member.ulid === id)?.permission ?? 'edit'),
    ) ||
    selectedGroups.some(
      (id) =>
        groupLevel(id) !==
        (state?.groups?.find((group) => group.ulid === id)?.permission ?? 'edit'),
    ) ||
    users.some((id) => userAsks(id) !== savedQueries(state?.members, id)) ||
    selectedGroups.some((id) => groupAsks(id) !== savedQueries(state?.groups, id));
  const toggle = (ids: string[], id: string) =>
    ids.includes(id) ? ids.filter((value) => value !== id) : [...ids, id];
  const ready = members.isSuccess && availableGroups !== undefined;
  const submit = (confirmShared = false) =>
    save.mutate(
      {
        restricted,
        userIds: users,
        groupIds: selectedGroups,
        userPermissions: Object.fromEntries(users.map((id) => [id, userLevel(id)])),
        groupPermissions: Object.fromEntries(selectedGroups.map((id) => [id, groupLevel(id)])),
        ...(subject === 'datasources'
          ? {
              userQueries: Object.fromEntries(users.map((id) => [id, userAsks(id)])),
              groupQueries: Object.fromEntries(selectedGroups.map((id) => [id, groupAsks(id)])),
            }
          : {}),
        ...(confirmShared ? { confirmShared } : {}),
      },
      {
        onSuccess: () => {
          setDraftRestricted(null);
          setDraftUsers(null);
          setDraftGroups(null);
          setUserLevels({});
          setGroupLevels({});
          setUserQueries({});
          setGroupQueries({});
          toast.success(t('access.saved'));
        },
        onError: (error) => {
          const shared = sharedRowsOf(error);
          if (shared) setOpens(shared);
          else toast.error(t('access.groups.saveFailed'));
        },
      },
    );
  return (
    <section
      aria-labelledby={`access-title-${ulid}`}
      className="flex flex-col gap-4 rounded-lg border border-border p-4"
    >
      <div className="flex items-start gap-3">
        <Lock aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1">
          <h2 id={`access-title-${ulid}`} className="text-sm font-semibold">
            {t('access.title')}
          </h2>
          <p className="text-xs text-muted-foreground">{t('access.description')}</p>
        </div>
      </div>
      {access.isPending && <Skeleton className="h-20 w-full" />}
      {(access.isError || members.isError) && (
        <div role="alert" className="text-sm text-destructive">
          <p>{t('access.loadFailed')}</p>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              void access.refetch();
              void members.refetch();
            }}
          >
            {t('access.groups.retry')}
          </Button>
        </div>
      )}
      {access.isSuccess && (
        <>
          <label className="flex items-center justify-between gap-4">
            <span className="flex flex-col">
              <span className="text-sm font-medium">{t('access.restrict')}</span>
              <span className="text-xs text-muted-foreground">
                {t(state?.ofCustomer ? 'customers:accessHint' : 'access.restrictHint')}
              </span>
            </span>
            <Switch
              checked={restricted}
              disabled={save.isPending || state?.ofCustomer}
              onCheckedChange={setDraftRestricted}
            />
          </label>
          {restricted && (
            <>
              <p className="text-xs text-muted-foreground">
                {t(subject === 'datasources' ? 'access.levels.sourceHint' : 'access.levels.hint')}
              </p>
              {subject === 'datasources' && (
                <p className="text-xs text-muted-foreground">{t('access.queries.hint')}</p>
              )}
              <fieldset className="flex min-w-0 flex-col gap-2" disabled={save.isPending}>
                <legend className="mb-2 text-sm font-medium">{t('access.members')}</legend>
                {members.isPending && <Skeleton className="h-16 w-full" />}
                {members.isSuccess && (
                  <ul className="max-h-64 overflow-y-auto rounded-md border">
                    {people.map((member) => (
                      <li
                        key={member.ulid}
                        className="flex flex-wrap items-center gap-2 border-b p-3 last:border-b-0"
                      >
                        <label className="flex min-w-36 flex-1 cursor-pointer items-center gap-3">
                          <Checkbox
                            checked={users.includes(member.ulid)}
                            onCheckedChange={() => setDraftUsers(toggle(users, member.ulid))}
                          />
                          <span className="min-w-0 flex-1">
                            <span className="block truncate text-sm">{member.name}</span>
                            <span className="block truncate text-xs text-muted-foreground">
                              {member.email}
                            </span>
                          </span>
                        </label>
                        {users.includes(member.ulid) && (
                          <PermissionSelect
                            name={member.name}
                            value={userLevel(member.ulid)}
                            onChange={(value) =>
                              setUserLevels({ ...userLevels, [member.ulid]: value })
                            }
                          />
                        )}
                        {users.includes(member.ulid) && subject === 'datasources' && (
                          <QueriesSelect
                            name={member.name}
                            value={userAsks(member.ulid)}
                            onChange={(value) =>
                              setUserQueries({ ...userQueries, [member.ulid]: value })
                            }
                          />
                        )}
                      </li>
                    ))}
                  </ul>
                )}
              </fieldset>
              <fieldset className="flex min-w-0 flex-col gap-2" disabled={save.isPending}>
                <legend className="mb-2 text-sm font-medium">{t('access.groups.title')}</legend>
                {!availableGroups && <Skeleton className="h-16 w-full" />}
                {availableGroups?.length === 0 && (
                  <p className="text-xs text-muted-foreground">{t('access.groups.empty')}</p>
                )}
                <ul className="max-h-64 overflow-y-auto rounded-md border">
                  {availableGroups?.map((group) => (
                    <li
                      key={group.ulid}
                      className="flex flex-wrap items-center gap-2 border-b p-3 last:border-b-0"
                    >
                      <label className="flex min-w-36 flex-1 cursor-pointer items-center gap-3">
                        <Checkbox
                          checked={selectedGroups.includes(group.ulid)}
                          onCheckedChange={() => setDraftGroups(toggle(selectedGroups, group.ulid))}
                        />
                        <span className="min-w-0 flex-1">
                          <span className="block truncate text-sm">{groupName(group)}</span>
                          <span className="block text-xs text-muted-foreground">
                            {t('access.groups.memberCount', { count: group.members.length })}
                          </span>
                        </span>
                      </label>
                      {selectedGroups.includes(group.ulid) && (
                        <PermissionSelect
                          name={groupName(group)}
                          value={groupLevel(group.ulid)}
                          onChange={(value) =>
                            setGroupLevels({ ...groupLevels, [group.ulid]: value })
                          }
                        />
                      )}
                      {selectedGroups.includes(group.ulid) &&
                        subject === 'datasources' &&
                        group.part !== 'people' && (
                          <QueriesSelect
                            name={groupName(group)}
                            value={groupAsks(group.ulid)}
                            onChange={(value) =>
                              setGroupQueries({ ...groupQueries, [group.ulid]: value })
                            }
                          />
                        )}
                    </li>
                  ))}
                </ul>
                {isAdmin && (
                  <a className="text-sm text-primary underline" href="/settings/team#access-groups">
                    {t('access.groups.manage')}
                  </a>
                )}
              </fieldset>
              <p className="text-xs text-muted-foreground">{t('access.adminsAlwaysSee')}</p>
            </>
          )}
          <div className="flex justify-end">
            <Button
              type="button"
              size="sm"
              disabled={!dirty || !ready || save.isPending}
              onClick={() => submit()}
            >
              {t('access.save')}
            </Button>
          </div>
        </>
      )}
      <SharedRowsDialog
        opens={opens}
        onClose={() => setOpens(null)}
        onConfirm={() => submit(true)}
      />
    </section>
  );
}

function QueriesSelect({
  name,
  value,
  onChange,
}: {
  name: string;
  value: AccessQueries;
  onChange: (value: AccessQueries) => void;
}) {
  const { t } = useTranslation('common');
  return (
    <select
      aria-label={t('access.queries.for', { name })}
      className="h-9 max-w-full rounded-md border bg-background px-2 text-sm"
      value={value}
      onChange={(event) => onChange(event.target.value as AccessQueries)}
    >
      {(['sql', 'builder', 'none'] as const).map((queries) => (
        <option key={queries} value={queries}>
          {t(`access.queries.${queries}`)}
        </option>
      ))}
    </select>
  );
}

function PermissionSelect({
  name,
  value,
  onChange,
}: {
  name: string;
  value: AccessPermission;
  onChange: (value: AccessPermission) => void;
}) {
  const { t } = useTranslation('common');
  return (
    <select
      aria-label={t('access.levels.for', { name })}
      className="h-9 max-w-full rounded-md border bg-background px-2 text-sm"
      value={value}
      onChange={(event) => onChange(event.target.value as AccessPermission)}
    >
      {(['view', 'edit', 'manage'] as const).map((level) => (
        <option key={level} value={level}>
          {t(`access.levels.${level}`)}
        </option>
      ))}
    </select>
  );
}
