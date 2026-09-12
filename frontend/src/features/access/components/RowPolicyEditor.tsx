import { useEffect, useRef, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { RowPolicyPreview } from './RowPolicyPreview';
import {
  draftGrant,
  draftRules,
  rowPolicyPath,
  serializeRules,
  useRowPolicy,
  type DraftRule,
  type RowPolicyDocument,
  type RowPolicyReview,
  type RowRule,
} from '../row-policy';

export function RowPolicyEditor({ source, onClose }: { source: string; onClose: () => void }) {
  const { t } = useTranslation('settings');
  const query = useRowPolicy(source);
  const [busy, setBusy] = useState(false);
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) onClose();
      }}
    >
      <DialogContent className="flex max-w-4xl flex-col overflow-hidden">
        <DialogHeader className="shrink-0 pr-8">
          <DialogTitle>{t('rowPolicy.title')}</DialogTitle>
          <DialogDescription>{query.data?.source.name ?? t('rowPolicy.loading')}</DialogDescription>
        </DialogHeader>
        {query.isPending && <p role="status">{t('rowPolicy.loading')}</p>}
        {query.isError && <p role="alert">{t('rowPolicy.loadError')}</p>}
        {!query.data && query.isError && (
          <Button onClick={() => void query.refetch()}>{t('rowPolicy.retry')}</Button>
        )}
        {query.data && (
          <PolicyForm
            key={query.data.baseline}
            document={query.data}
            onClose={onClose}
            onBusy={setBusy}
            reload={async () => {
              await query.refetch({ throwOnError: true });
            }}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

function PolicyForm({
  document: doc,
  onClose,
  onBusy,
  reload,
}: {
  document: RowPolicyDocument;
  onClose: () => void;
  onBusy: (busy: boolean) => void;
  reload: () => Promise<void>;
}) {
  const { t } = useTranslation('settings');
  const client = useQueryClient();
  const [rules, setRules] = useState(() => draftRules(doc.rules));
  const [newTable, setNewTable] = useState('');
  const [reviewed, setReviewed] = useState<{ review: RowPolicyReview; rules: RowRule[] } | null>(
    null,
  );
  const [error, setError] = useState<unknown>(null);
  const [reloading, setReloading] = useState(false);
  const [previewBusy, setPreviewBusy] = useState(false);
  const reviewHeading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (reviewed) reviewHeading.current?.focus();
  }, [reviewed]);
  const path = rowPolicyPath(doc.source.ulid);
  const review = useMutation({
    mutationFn: (rules: RowRule[]) =>
      api.post<RowPolicyReview>(`${path}/review`, { rules, baseline: doc.baseline }),
    onMutate: () => {
      onBusy(true);
      setError(null);
    },
    onSuccess: (result, rules) => setReviewed({ review: result, rules }),
    onError: setError,
    onSettled: () => onBusy(false),
  });
  const save = useMutation({
    mutationFn: () =>
      api.put(path, {
        rules: reviewed!.rules,
        baseline: doc.baseline,
        reviewToken: reviewed!.review.reviewToken,
      }),
    onMutate: () => {
      onBusy(true);
      setError(null);
    },
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['data-access-inventory'] });
      void client.invalidateQueries({
        queryKey: ['row-policy', doc.source.ulid],
        refetchType: 'none',
      });
      toast.success(t('rowPolicy.saved'));
      onClose();
    },
    onError: setError,
    onSettled: () => onBusy(false),
  });
  const busy = review.isPending || save.isPending || reloading || previewBusy;
  const stale = error instanceof ApiError && error.status === 409;
  const errorField =
    error instanceof ApiError && typeof error.details?.field === 'string'
      ? error.details.field
      : '';
  const ruleIndex = /^rules\.(\d+)/.exec(errorField)?.[1];
  const errorTable = ruleIndex === undefined ? null : rules[Number(ruleIndex)]?.name;
  const reason =
    error instanceof ApiError && typeof error.details?.reason === 'string'
      ? error.details.reason
      : '';
  const change = (key: string, patch: Partial<DraftRule>) => {
    setRules((current) => current.map((rule) => (rule.key === key ? { ...rule, ...patch } : rule)));
    setReviewed(null);
    setError(null);
  };
  const subjectName = (grant: { user?: string; group?: string }) =>
    grant.user
      ? (doc.members.find((member) => member.ulid === grant.user)?.name ??
        t('rowPolicy.unavailable'))
      : (doc.groups.find((group) => group.ulid === grant.group)?.name ??
        t('rowPolicy.unavailable'));
  const reloadCurrent = async () => {
    onBusy(true);
    setReloading(true);
    try {
      await reload();
      setRules(draftRules(doc.rules));
      setReviewed(null);
      setError(null);
    } catch (cause) {
      setError(cause);
    } finally {
      onBusy(false);
      setReloading(false);
    }
  };
  return (
    <>
      <div className="min-h-0 space-y-4 overflow-y-auto pr-1">
        <div className="space-y-1 rounded-lg border bg-muted/40 p-3 text-sm">
          <p className="font-medium">{t(doc.enabled ? 'rowPolicy.live' : 'rowPolicy.draft')}</p>
          <p>{t(doc.enabled ? 'rowPolicy.liveHint' : 'rowPolicy.draftHint')}</p>
          <p className="text-muted-foreground">{t('rowPolicy.adminHint')}</p>
        </div>
        {!doc.schemaAvailable && (
          <p role="alert" className="text-sm">
            {t('rowPolicy.offline')}
          </p>
        )}
        {doc.invalidStoredRules && (
          <p role="alert" className="text-sm text-destructive">
            {t('rowPolicy.invalidStored')}
          </p>
        )}
        {error !== null && (
          <div
            role="alert"
            tabIndex={-1}
            ref={(element) => element?.focus()}
            className="space-y-2 rounded-lg border border-destructive/40 p-3 text-sm"
          >
            <p>
              {stale
                ? t('rowPolicy.stale')
                : t(`rowPolicy.errors.${reason}`, { defaultValue: t('rowPolicy.invalid') })}
              {errorTable ? ` (${errorTable})` : ''}
            </p>
            {stale && (
              <Button variant="outline" disabled={busy} onClick={() => void reloadCurrent()}>
                {t('rowPolicy.reload')}
              </Button>
            )}
          </div>
        )}
        {reviewed ? (
          <section aria-label={t('rowPolicy.reviewTitle')} className="space-y-3">
            <h3 className="font-semibold" tabIndex={-1} ref={reviewHeading}>
              {t('rowPolicy.reviewTitle')}
            </h3>
            <p className="text-sm">{t('rowPolicy.reviewHint', { count: reviewed.rules.length })}</p>
            <RowPolicyPreview
              key={reviewed.review.reviewToken}
              document={doc}
              rules={reviewed.rules}
              reviewToken={reviewed.review.reviewToken}
              disabled={busy || stale}
              onBusy={(value) => {
                setPreviewBusy(value);
                onBusy(value);
              }}
              onError={setError}
            />
            {reviewed.rules.map((rule, index) => (
              <article key={index} className="space-y-2 rounded-lg border p-3 text-sm">
                <h4 className="break-words font-semibold">
                  {rule.schema ? `${rule.schema}.` : ''}
                  {rule.name}
                </h4>
                {rule.mode === 'all' ? (
                  <p>{t('rowPolicy.allHint')}</p>
                ) : (
                  <>
                    <p>
                      {t('rowPolicy.column')}: <strong>{rule.column}</strong>
                    </p>
                    {(rule.grants ?? []).length === 0 && <p>{t('rowPolicy.noGrants')}</p>}
                    {(rule.grants ?? []).map((grant, grantIndex) => (
                      <div key={grantIndex}>
                        <p className="font-medium">
                          {subjectName(grant)} ·{' '}
                          {t(grant.user ? 'rowPolicy.person' : 'rowPolicy.group')}
                        </p>
                        <p className="whitespace-pre-wrap break-words font-mono text-xs">
                          {grant.values.length
                            ? grant.values.map((value) => JSON.stringify(value)).join(', ')
                            : t('rowPolicy.noValues')}
                        </p>
                      </div>
                    ))}
                  </>
                )}
              </article>
            ))}
          </section>
        ) : (
          <fieldset disabled={busy} className="min-w-0 space-y-4">
            <legend className="mb-2 text-sm font-medium">{t('rowPolicy.tables')}</legend>
            <p className="text-sm text-muted-foreground">{t('rowPolicy.denialHint')}</p>
            {rules.length === 0 && (
              <p className="rounded-lg border border-dashed p-4 text-sm">{t('rowPolicy.empty')}</p>
            )}
            {rules.map((rule, index) => {
              const table = doc.tables.find((table) => table.name === rule.name);
              const columns = table?.columns ?? [];
              const id = `row-rule-${rule.key}`;
              return (
                <section
                  key={rule.key}
                  className="min-w-0 space-y-3 rounded-lg border p-3"
                  aria-label={rule.name}
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <h3 className="min-w-0 break-all font-semibold">
                      {index + 1}. {rule.name}
                    </h3>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        setRules(rules.filter((entry) => entry.key !== rule.key));
                        setError(null);
                      }}
                    >
                      {t('rowPolicy.removeTable')}
                    </Button>
                  </div>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <label className="min-w-0 space-y-1 text-sm" htmlFor={`${id}-schema`}>
                      <span>{t('rowPolicy.schema')}</span>
                      <NativeSelect
                        id={`${id}-schema`}
                        className="w-full"
                        value={rule.schema ?? ''}
                        onChange={(e) => change(rule.key, { schema: e.target.value || null })}
                      >
                        <option value="">{t('rowPolicy.defaultSchema')}</option>
                        {doc.defaultSchema && (
                          <option value={doc.defaultSchema}>{doc.defaultSchema}</option>
                        )}
                        {rule.schema && rule.schema !== doc.defaultSchema && (
                          <option value={rule.schema} disabled>
                            {rule.schema} — {t('rowPolicy.unavailable')}
                          </option>
                        )}
                      </NativeSelect>
                    </label>
                    <label className="min-w-0 space-y-1 text-sm" htmlFor={`${id}-mode`}>
                      <span>{t('rowPolicy.mode')}</span>
                      <NativeSelect
                        id={`${id}-mode`}
                        className="w-full"
                        value={rule.mode}
                        onChange={(e) =>
                          change(rule.key, { mode: e.target.value as DraftRule['mode'] })
                        }
                      >
                        <option value="filter" disabled={table?.type !== 'table'}>
                          {t('rowPolicy.filter')}
                        </option>
                        <option value="all">{t('rowPolicy.all')}</option>
                      </NativeSelect>
                    </label>
                  </div>
                  {rule.mode === 'all' ? (
                    <p className="rounded-md bg-amber-500/10 p-3 text-sm">
                      {t('rowPolicy.allHint')}
                    </p>
                  ) : (
                    <>
                      <label className="block space-y-1 text-sm" htmlFor={`${id}-column`}>
                        <span>{t('rowPolicy.column')}</span>
                        <NativeSelect
                          id={`${id}-column`}
                          className="w-full"
                          value={rule.column ?? ''}
                          onChange={(e) => change(rule.key, { column: e.target.value })}
                        >
                          <option value="">{t('rowPolicy.chooseColumn')}</option>
                          {columns.map((column) => (
                            <option
                              key={column.name}
                              value={column.name}
                              disabled={column.inputKind === 'unsupported'}
                            >
                              {column.name} · {column.type}
                              {column.inputKind === 'unsupported'
                                ? ` — ${t('rowPolicy.unsupported')}`
                                : ''}
                            </option>
                          ))}
                          {rule.column &&
                            !columns.some((column) => column.name === rule.column) && (
                              <option value={rule.column} disabled>
                                {rule.column} — {t('rowPolicy.unavailable')}
                              </option>
                            )}
                        </NativeSelect>
                      </label>
                      <p className="text-xs text-muted-foreground">{t('rowPolicy.valuesHint')}</p>
                      {rule.grants.map((grant) => (
                        <div
                          key={grant.key}
                          className="space-y-2 rounded-md border bg-muted/20 p-3"
                        >
                          <label className="block space-y-1 text-sm" htmlFor={grant.key}>
                            <span>{t('rowPolicy.subject')}</span>
                            <NativeSelect
                              id={grant.key}
                              className="w-full"
                              value={
                                grant.user
                                  ? `user:${grant.user}`
                                  : grant.group
                                    ? `group:${grant.group}`
                                    : ''
                              }
                              onChange={(e) => {
                                const [kind, ulid] = e.target.value.split(':');
                                change(rule.key, {
                                  grants: rule.grants.map((item) =>
                                    item.key === grant.key
                                      ? {
                                          ...item,
                                          user: kind === 'user' ? ulid : undefined,
                                          group: kind === 'group' ? ulid : undefined,
                                        }
                                      : item,
                                  ),
                                });
                              }}
                            >
                              <option value="">{t('rowPolicy.chooseSubject')}</option>
                              <optgroup label={t('rowPolicy.people')}>
                                {doc.members.map((member) => (
                                  <option
                                    key={member.ulid}
                                    value={`user:${member.ulid}`}
                                    disabled={!member.active}
                                  >
                                    {member.name} ({member.email})
                                    {!member.active ? ` — ${t('rowPolicy.inactive')}` : ''}
                                  </option>
                                ))}
                              </optgroup>
                              <optgroup label={t('rowPolicy.groups')}>
                                {doc.groups.map((group) => (
                                  <option key={group.ulid} value={`group:${group.ulid}`}>
                                    {group.name}
                                  </option>
                                ))}
                              </optgroup>
                            </NativeSelect>
                          </label>
                          <label
                            className="block space-y-1 text-sm"
                            htmlFor={`${grant.key}-values`}
                          >
                            <span>{t('rowPolicy.values')}</span>
                            <textarea
                              id={`${grant.key}-values`}
                              className="min-h-24 w-full rounded-md border border-input bg-background p-2 font-mono text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                              value={grant.text}
                              onChange={(e) =>
                                change(rule.key, {
                                  grants: rule.grants.map((item) =>
                                    item.key === grant.key
                                      ? { ...item, text: e.target.value }
                                      : item,
                                  ),
                                })
                              }
                            />
                          </label>
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() =>
                              change(rule.key, {
                                grants: rule.grants.filter((item) => item.key !== grant.key),
                              })
                            }
                          >
                            {t('rowPolicy.removeGrant')}
                          </Button>
                        </div>
                      ))}
                      {rule.grants.length === 0 && (
                        <p className="text-sm text-muted-foreground">{t('rowPolicy.noGrants')}</p>
                      )}
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() =>
                          change(rule.key, { grants: [...rule.grants, draftGrant({ values: [] })] })
                        }
                      >
                        {t('rowPolicy.addGrant')}
                      </Button>
                    </>
                  )}
                </section>
              );
            })}
            <div className="flex flex-wrap items-end gap-2">
              <label
                className="min-w-0 flex-1 basis-52 space-y-1 text-sm"
                htmlFor="row-policy-new-table"
              >
                <span>{t('rowPolicy.addTable')}</span>
                <NativeSelect
                  id="row-policy-new-table"
                  className="w-full"
                  disabled={!doc.schemaAvailable}
                  value={newTable}
                  onChange={(e) => setNewTable(e.target.value)}
                >
                  <option value="">{t('rowPolicy.chooseTable')}</option>
                  {doc.tables
                    .filter((table) => table.eligible)
                    .map((table) => (
                      <option key={table.name} value={table.name}>
                        {table.name}
                        {table.type !== 'table' ? ` (${table.type})` : ''}
                      </option>
                    ))}
                </NativeSelect>
              </label>
              <Button
                variant="outline"
                disabled={!newTable || rules.length >= 256}
                onClick={() => {
                  setRules([
                    ...rules,
                    ...draftRules([{ name: newTable, mode: 'filter', column: '', grants: [] }]),
                  ]);
                  setNewTable('');
                  setError(null);
                }}
              >
                {t('rowPolicy.add')}
              </Button>
            </div>
          </fieldset>
        )}
      </div>
      <div className="flex shrink-0 flex-wrap justify-end gap-2 border-t pt-4">
        <Button
          variant="outline"
          disabled={busy}
          onClick={
            reviewed
              ? () => {
                  setReviewed(null);
                  setError(null);
                }
              : onClose
          }
        >
          {t(reviewed ? 'rowPolicy.back' : 'rowPolicy.cancel')}
        </Button>
        {reviewed ? (
          <Button disabled={busy || stale} onClick={() => save.mutate()}>
            {t(save.isPending ? 'rowPolicy.saving' : 'rowPolicy.save')}
          </Button>
        ) : (
          <Button
            disabled={busy || stale || (doc.invalidStoredRules && rules.length > 0)}
            onClick={() => review.mutate(serializeRules(rules, doc.tables))}
          >
            {t(review.isPending ? 'rowPolicy.reviewing' : 'rowPolicy.review')}
          </Button>
        )}
      </div>
    </>
  );
}
