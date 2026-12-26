import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useMcpToolCatalog } from '@/features/mcp/queries';
import { useApiKeys } from '@/features/api-keys/api';
import { useCurrentRole, useOrganizationMembers } from '@/features/organizations/queries';
import { ABILITIES, type Ability } from '@/features/organizations/types';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import { toast } from '@/shared/ui/sonner';
import { useAccessGroups, useDeleteGroup, useSaveGroup, useSaveGroupMembers } from '../groups';
import type { AccessGroup } from '../types';

export function GroupsPanel() {
  const { t, i18n } = useTranslation('common');
  const { isAdmin, role } = useCurrentRole();
  const mayManage = isAdmin || role === 'editor';
  const groups = useAccessGroups(mayManage);
  const remove = useDeleteGroup();
  const [editing, setEditing] = useState<AccessGroup | 'new' | null>(null);
  const [deleting, setDeleting] = useState<AccessGroup | null>(null);
  const [search, setSearch] = useState('');
  if (!mayManage) return null;
  const visible = (groups.data ?? []).filter((group) =>
    `${group.name} ${group.description ?? ''}`
      .toLocaleLowerCase()
      .includes(search.toLocaleLowerCase()),
  );
  return (
    <section
      id="access-groups"
      aria-labelledby="groups-title"
      className="flex scroll-mt-6 flex-col gap-4"
    >
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1">
          <h2 id="groups-title" className="text-base font-semibold">
            {t('access.groups.title')}
          </h2>
          <p className="text-sm text-muted-foreground">
            {t(isAdmin ? 'access.groups.hint' : 'access.groups.managerHint')}
          </p>
        </div>
        {isAdmin && (
          <Button type="button" onClick={() => setEditing('new')}>
            {t('access.groups.create')}
          </Button>
        )}
      </header>
      {groups.isPending && <Skeleton className="h-24 w-full" />}
      {groups.isError && (
        <div role="alert">
          <p>{t('access.loadFailed')}</p>
          <Button variant="outline" onClick={() => void groups.refetch()}>
            {t('access.groups.retry')}
          </Button>
        </div>
      )}
      {groups.isSuccess && (
        <>
          {groups.data.length > 0 && (
            <Input
              aria-label={t('access.groups.search')}
              placeholder={t('access.groups.search')}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          )}
          {visible.length === 0 && (
            <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
              {t(groups.data.length === 0 ? 'access.groups.empty' : 'access.groups.noResults')}
            </p>
          )}
          <ul className="flex flex-col gap-3">
            {visible.map((group) => (
              <li
                key={group.ulid}
                className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-4"
              >
                <div className="min-w-48 flex-1">
                  <h3 className="break-words font-medium">{group.name}</h3>
                  {group.description && (
                    <p className="break-words text-sm text-muted-foreground">{group.description}</p>
                  )}
                  <p className="text-sm text-muted-foreground">
                    {t('access.groups.memberCount', { count: group.members.length })}
                    {group.downloads === false && ` · ${t('access.groups.noDownloads')}`}
                    {typeof group.assistantMonthly === 'number' &&
                      ` · ${t('access.groups.questionsEach', { count: group.assistantMonthly })}`}
                    {group.agentTools &&
                      ` · ${t('access.groups.toolsAllowed', { count: group.agentTools.length })}`}
                  </p>
                  {(group.abilities ?? []).length > 0 && (
                    <p className="text-sm text-muted-foreground">
                      {t('access.groups.gives', {
                        list: new Intl.ListFormat(i18n.language).format(
                          group.abilities!.map((one) => t(`access.groups.abilities.${one}.name`)),
                        ),
                      })}
                    </p>
                  )}
                </div>
                <div className="flex gap-2">
                  <Button
                    variant="outline"
                    size="sm"
                    aria-label={t('access.groups.editNamed', { name: group.name })}
                    onClick={() => setEditing(group)}
                  >
                    {t(isAdmin ? 'access.groups.edit' : 'access.groups.editMembers')}
                  </Button>
                  {isAdmin && (
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={t('access.groups.deleteNamed', { name: group.name })}
                      onClick={() => {
                        remove.reset();
                        setDeleting(group);
                      }}
                    >
                      {t('access.groups.delete')}
                    </Button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        </>
      )}
      {editing && (
        <GroupEditor
          key={editing === 'new' ? 'new' : editing.ulid}
          group={editing === 'new' ? undefined : editing}
          onlyMembers={!isAdmin}
          onClose={() => setEditing(null)}
        />
      )}
      <Dialog
        open={deleting !== null}
        onOpenChange={(open) => {
          if (!open && !remove.isPending) setDeleting(null);
        }}
      >
        <DialogContent>
          <DialogTitle>{t('access.groups.deleteNamed', { name: deleting?.name })}</DialogTitle>
          <DialogDescription>{t('access.groups.deleteHint')}</DialogDescription>
          {remove.isError && (
            <p role="alert" className="text-sm text-destructive">
              {t(
                remove.error instanceof ApiError &&
                  remove.error.details?.reason === 'group_hides_columns'
                  ? 'access.groups.hidesColumns'
                  : 'access.groups.saveFailed',
              )}
            </p>
          )}
          <div className="flex justify-end gap-2">
            <Button variant="outline" disabled={remove.isPending} onClick={() => setDeleting(null)}>
              {t('access.groups.cancel')}
            </Button>
            <Button
              variant="destructive"
              disabled={remove.isPending}
              onClick={() =>
                deleting &&
                remove.mutate(deleting.ulid, {
                  onSuccess: () => {
                    setDeleting(null);
                    toast.success(t('access.groups.deleted'));
                  },
                })
              }
            >
              {t('access.groups.delete')}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </section>
  );
}

function GroupEditor({
  group,
  onlyMembers,
  onClose,
}: {
  group?: AccessGroup;
  /** For whoever takes care of the group without being an administrator. */
  onlyMembers: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation('common');
  const members = useOrganizationMembers();
  // Without the list of keys the group can still be edited: the chosen ones stay.
  const keys = useApiKeys(!onlyMembers);
  const saveAll = useSaveGroup();
  const saveMembers = useSaveGroupMembers();
  const save = onlyMembers ? saveMembers : saveAll;
  const [name, setName] = useState(group?.name ?? '');
  const [description, setDescription] = useState(group?.description ?? '');
  const [downloads, setDownloads] = useState(group?.downloads !== false);
  const [questions, setQuestions] = useState(String(group?.assistantMonthly ?? ''));
  const [tools, setTools] = useState(group?.agentTools ?? null);
  const [selected, setSelected] = useState(group?.members.map((member) => member.ulid) ?? []);
  const [managers, setManagers] = useState(
    group?.members.filter((member) => member.manages).map((member) => member.ulid) ?? [],
  );
  const [abilities, setAbilities] = useState<Ability[]>(group?.abilities ?? []);
  const [search, setSearch] = useState('');
  const people = (members.data ?? [])
    .filter((member) => !member.external)
    .map(({ ulid, name, email, role }) => ({ ulid, name, email, leads: role !== 'viewer' }));
  const known = new Set(people.map((one) => one.ulid));
  const candidates = [
    ...people,
    ...(keys.data ?? []).map((key) => ({
      ulid: key.account,
      name: key.name,
      email: t('apiKeys:account'),
      leads: false,
    })),
    // The accounts of keys, which only administrators list: they stay.
    ...(onlyMembers ? (group?.members ?? []) : [])
      .filter((member) => !known.has(member.ulid))
      .map(({ ulid, name }) => ({ ulid, name, email: t('apiKeys:account'), leads: false })),
  ];
  /** Out of a group that keeps something from them, people would have more than inside. */
  const kept = (ulid: string) =>
    onlyMembers &&
    (managers.includes(ulid) ||
      (group?.downloads === false && group.members.some((member) => member.ulid === ulid)));
  const done = {
    onSuccess: () => {
      toast.success(t('access.groups.saved'));
      onClose();
    },
  };
  const reason =
    save.error instanceof ApiError ? (save.error.details?.reason as string | undefined) : undefined;
  const visible = candidates.filter((member) =>
    `${member.name} ${member.email}`.toLocaleLowerCase().includes(search.toLocaleLowerCase()),
  );
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) onClose();
      }}
    >
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogTitle>
          {onlyMembers ? group?.name : t(group ? 'access.groups.edit' : 'access.groups.create')}
        </DialogTitle>
        <DialogDescription>
          {t(onlyMembers ? 'access.groups.membersHint' : 'access.groups.editorHint')}
        </DialogDescription>
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            if (!members.isSuccess || !name.trim() || save.isPending) return;
            if (onlyMembers) {
              saveMembers.mutate({ ulid: group!.ulid, userIds: selected }, done);
              return;
            }
            saveAll.mutate(
              {
                ulid: group?.ulid,
                payload: {
                  name: name.trim(),
                  description: description.trim() || null,
                  downloads,
                  abilities,
                  managerIds: managers.filter((one) => selected.includes(one)),
                  assistantMonthly: questions === '' ? null : Number(questions),
                  agentTools: tools,
                  userIds: selected,
                },
              },
              done,
            );
          }}
        >
          {!onlyMembers && (
            <>
              {!group && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="h-auto w-fit whitespace-normal py-2 text-left"
                  onClick={() => {
                    setName(t('access.groups.analysts.name'));
                    setDescription(t('access.groups.analysts.description'));
                    setAbilities(['data']);
                  }}
                >
                  {t('access.groups.analysts.start')}
                </Button>
              )}
              <label className="flex flex-col gap-1 text-sm">
                {t('access.groups.name')}
                <Input
                  required
                  maxLength={160}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </label>
              <label className="flex flex-col gap-1 text-sm">
                {t('access.groups.description')}
                <Input
                  maxLength={1000}
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                />
              </label>
              <div className="flex items-start gap-3 rounded-md border p-3">
                <div className="min-w-0 flex-1">
                  <label htmlFor="group-downloads" className="text-sm font-medium">
                    {t('access.groups.downloads')}
                  </label>
                  <p id="group-downloads-hint" className="text-sm text-muted-foreground">
                    {t('access.groups.downloadsHint')}
                  </p>
                </div>
                <Switch
                  id="group-downloads"
                  aria-describedby="group-downloads-hint"
                  checked={downloads}
                  onCheckedChange={setDownloads}
                />
              </div>
              <fieldset className="flex min-w-0 flex-col gap-2">
                <legend className="mb-1 text-sm font-medium">
                  {t('access.groups.abilitiesTitle')}
                </legend>
                <p className="text-sm text-muted-foreground">{t('access.groups.abilitiesHint')}</p>
                <ul className="rounded-md border">
                  {ABILITIES.map((ability) => (
                    <li key={ability} className="border-b last:border-b-0">
                      <label className="flex cursor-pointer items-start gap-3 p-3 hover:bg-accent">
                        <Checkbox
                          className="mt-0.5"
                          checked={abilities.includes(ability)}
                          onCheckedChange={(checked) =>
                            setAbilities(
                              checked === true
                                ? [...abilities, ability]
                                : abilities.filter((one) => one !== ability),
                            )
                          }
                        />
                        <span className="min-w-0 flex-1">
                          <span className="block text-sm">
                            {t(`access.groups.abilities.${ability}.name`)}
                          </span>
                          <span className="block text-xs text-muted-foreground">
                            {t(`access.groups.abilities.${ability}.hint`)}
                          </span>
                        </span>
                      </label>
                    </li>
                  ))}
                </ul>
              </fieldset>
              <div className="flex flex-col gap-1 text-sm">
                <label htmlFor="group-questions">{t('access.groups.questions')}</label>
                <Input
                  id="group-questions"
                  type="number"
                  min={0}
                  max={1_000_000}
                  step={1}
                  inputMode="numeric"
                  aria-describedby="group-questions-hint"
                  value={questions}
                  onChange={(e) => setQuestions(e.target.value)}
                />
                <p id="group-questions-hint" className="text-muted-foreground">
                  {t('access.groups.questionsHint')}
                </p>
              </div>
              <GroupTools value={tools} onChange={setTools} />
            </>
          )}
          <fieldset className="flex min-w-0 flex-col gap-2">
            <legend className="mb-2 text-sm font-medium">
              {t('access.groups.selected', { count: selected.length })}
            </legend>
            <Input
              aria-label={t('access.groups.searchMembers')}
              placeholder={t('access.groups.searchMembers')}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            {members.isPending && <Skeleton className="h-24 w-full" />}
            {members.isError && (
              <div role="alert">
                <p>{t('access.loadFailed')}</p>
                <Button type="button" variant="outline" onClick={() => void members.refetch()}>
                  {t('access.groups.retry')}
                </Button>
              </div>
            )}
            {members.isSuccess && (
              <ul className="max-h-56 overflow-y-auto rounded-md border">
                {visible.map((member) => (
                  <li
                    key={member.ulid}
                    className="flex flex-wrap items-center border-b last:border-b-0 hover:bg-accent"
                  >
                    <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-3 p-3">
                      <Checkbox
                        checked={selected.includes(member.ulid)}
                        disabled={kept(member.ulid)}
                        onCheckedChange={(checked) =>
                          setSelected(
                            checked === true
                              ? [...selected, member.ulid]
                              : selected.filter((id) => id !== member.ulid),
                          )
                        }
                      />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-sm">{member.name}</span>
                        <span className="block truncate text-xs text-muted-foreground">
                          {member.email}
                        </span>
                      </span>
                    </label>
                    {onlyMembers && managers.includes(member.ulid) && (
                      <span className="px-3 text-xs text-muted-foreground">
                        {t('access.groups.manages')}
                      </span>
                    )}
                    {!onlyMembers && member.leads && selected.includes(member.ulid) && (
                      <label className="flex cursor-pointer items-center gap-2 px-3 py-2 text-xs text-muted-foreground">
                        <Checkbox
                          aria-label={t('access.groups.managesNamed', { name: member.name })}
                          checked={managers.includes(member.ulid)}
                          onCheckedChange={(checked) =>
                            setManagers(
                              checked === true
                                ? [...managers, member.ulid]
                                : managers.filter((id) => id !== member.ulid),
                            )
                          }
                        />
                        {t('access.groups.manages')}
                      </label>
                    )}
                  </li>
                ))}
              </ul>
            )}
            {members.isSuccess && visible.length === 0 && (
              <p className="text-sm text-muted-foreground">{t('access.groups.noResults')}</p>
            )}
          </fieldset>
          {save.isError && (
            <p role="alert" className="text-sm text-destructive">
              {t(
                reason === 'group_restricts'
                  ? 'access.groups.restricts'
                  : save.error instanceof ApiError && save.error.code === 'validation.failed'
                    ? 'access.groups.validationFailed'
                    : 'access.groups.saveFailed',
              )}
            </p>
          )}
          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" disabled={save.isPending} onClick={onClose}>
              {t('access.groups.cancel')}
            </Button>
            <Button type="submit" disabled={save.isPending || !members.isSuccess || !name.trim()}>
              {t('access.groups.save')}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** What the programs of the people of the group may do through MCP. */
function GroupTools({
  value,
  onChange,
}: {
  value: string[] | null;
  onChange: (tools: string[] | null) => void;
}) {
  const { t } = useTranslation('common');
  const catalog = useMcpToolCatalog(value !== null);
  return (
    <div className="flex flex-col gap-3 rounded-md border p-3">
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <label htmlFor="group-tools" className="text-sm font-medium">
            {t('access.groups.tools')}
          </label>
          <p id="group-tools-hint" className="text-sm text-muted-foreground">
            {t('access.groups.toolsHint')}
          </p>
        </div>
        <Switch
          id="group-tools"
          aria-describedby="group-tools-hint"
          checked={value !== null}
          onCheckedChange={(on) => onChange(on ? [] : null)}
        />
      </div>
      {value !== null && catalog.isPending && <Skeleton className="h-24 w-full" />}
      {value !== null && catalog.isError && (
        <p role="alert" className="text-sm">
          {t('access.loadFailed')}
        </p>
      )}
      {value !== null && catalog.data && (
        <ul className="max-h-56 overflow-y-auto rounded-md border p-2">
          {catalog.data.tools.map((tool) => (
            <li key={tool.name}>
              <label className="flex cursor-pointer items-center gap-2 py-1 text-xs">
                <Checkbox
                  checked={value.includes(tool.name)}
                  onCheckedChange={(checked) =>
                    onChange(
                      checked === true
                        ? [...value, tool.name]
                        : value.filter((name) => name !== tool.name),
                    )
                  }
                />
                <span className="min-w-0 break-all font-mono">{tool.name}</span>
                <span className="text-muted-foreground">
                  {t(`settings:mcp.scopes.${tool.scope}.short`)}
                </span>
              </label>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
