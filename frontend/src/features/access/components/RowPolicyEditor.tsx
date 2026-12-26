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
import { type SharedRows, sharedRowsOf } from '@/features/customers/api';
import { SharedRowsDialog } from '@/features/customers/SharedRowsDialog';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { RowPolicyPreview } from './RowPolicyPreview';
import { RowRuleFields } from './RowRuleFields';
import { groupName } from '../group-name';
import {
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

/** The server takes as many. */
const MOST_RULES = 256;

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
  /** The group that the tables without a rule are opened to, or empty for everybody. */
  const [restFor, setRestFor] = useState('');
  const [reviewed, setReviewed] = useState<{ review: RowPolicyReview; rules: RowRule[] } | null>(
    null,
  );
  const [error, setError] = useState<unknown>(null);
  const [opens, setOpens] = useState<SharedRows[] | null>(null);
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
    mutationFn: (confirmShared: boolean) =>
      api.put(path, {
        rules: reviewed!.rules,
        baseline: doc.baseline,
        reviewToken: reviewed!.review.reviewToken,
        ...(confirmShared ? { confirmShared } : {}),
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
    onError: (cause) => {
      const shared = sharedRowsOf(cause);
      if (shared) setOpens(shared);
      else setError(cause);
    },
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
  const others = doc.tables.filter(
    (table) => table.eligible && !rules.some((rule) => rule.name === table.name),
  );
  const change = (key: string, patch: Partial<DraftRule>) => {
    setRules((current) => current.map((rule) => (rule.key === key ? { ...rule, ...patch } : rule)));
    setReviewed(null);
    setError(null);
  };
  const nameOf = (group: RowPolicyDocument['groups'][number] | undefined) =>
    group ? groupName(group) : t('rowPolicy.unavailable');
  const subjectName = (grant: { user?: string; group?: string }) =>
    grant.user
      ? (doc.members.find((member) => member.ulid === grant.user)?.name ??
        t('rowPolicy.unavailable'))
      : nameOf(doc.groups.find((group) => group.ulid === grant.group));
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
      <SharedRowsDialog
        opens={opens}
        onClose={() => setOpens(null)}
        onConfirm={() => save.mutate(true)}
      />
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
                ) : rule.mode === 'chosen' ? (
                  <p>
                    {rule.grants?.length
                      ? t('rowPolicy.chosenSummary', {
                          names: rule.grants.map(subjectName).join(', '),
                          interpolation: { escapeValue: false },
                        })
                      : t('rowPolicy.chosenNobody')}
                  </p>
                ) : (
                  <>
                    <p>
                      {t('rowPolicy.column')}: <strong>{rule.column}</strong>
                    </p>
                    {rule.attribute && (
                      <p>{t('rowPolicy.attributeSummary', { name: rule.attribute })}</p>
                    )}
                    {(rule.grants ?? []).length === 0 && !rule.attribute && (
                      <p>{t('rowPolicy.noGrants')}</p>
                    )}
                    {(rule.grants ?? []).map((grant, grantIndex) => (
                      <div key={grantIndex}>
                        <p className="font-medium">
                          {subjectName(grant)} ·{' '}
                          {t(grant.user ? 'rowPolicy.person' : 'rowPolicy.group')}
                        </p>
                        {grant.every ? (
                          <p>{t('rowPolicy.all')}</p>
                        ) : (
                          <p className="whitespace-pre-wrap break-words font-mono text-xs">
                            {grant.values.length
                              ? grant.values.map((value) => JSON.stringify(value)).join(', ')
                              : t('rowPolicy.noValues')}
                          </p>
                        )}
                      </div>
                    ))}
                  </>
                )}
                {(rule.hidden ?? []).map((hidden) => {
                  const groups = hidden.groups.map((group) => subjectName({ group })).join(', ');
                  return (
                    <p key={hidden.column} className="break-words">
                      {t(
                        !hidden.everyone
                          ? 'rowPolicy.hidden.fromGroups'
                          : groups
                            ? 'rowPolicy.hidden.exceptGroups'
                            : 'rowPolicy.hidden.fromEveryone',
                        { column: hidden.column, groups, interpolation: { escapeValue: false } },
                      )}
                    </p>
                  );
                })}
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
            {rules.map((rule, index) => (
              <RowRuleFields
                key={rule.key}
                number={index + 1}
                rule={rule}
                document={doc}
                onChange={(patch) => change(rule.key, patch)}
                onRemove={() => {
                  setRules(rules.filter((entry) => entry.key !== rule.key));
                  setError(null);
                }}
              />
            ))}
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
                disabled={!newTable || rules.length >= MOST_RULES}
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
            {others.length > 1 && (
              <div className="space-y-2 rounded-lg border border-dashed p-3 text-sm">
                <p className="font-medium">{t('rowPolicy.rest.title', { count: others.length })}</p>
                <p className="text-xs text-muted-foreground">{t('rowPolicy.rest.hint')}</p>
                <div className="flex flex-wrap items-center gap-2">
                  <NativeSelect
                    aria-label={t('rowPolicy.rest.for')}
                    className="min-w-0 flex-1 basis-52"
                    value={restFor}
                    onChange={(e) => setRestFor(e.target.value)}
                  >
                    <option value="">{t('rowPolicy.rest.everybody')}</option>
                    {doc.groups.map((group) => (
                      <option key={group.ulid} value={group.ulid}>
                        {groupName(group)}
                      </option>
                    ))}
                  </NativeSelect>
                  <Button
                    variant="outline"
                    disabled={rules.length + others.length > MOST_RULES}
                    onClick={() => {
                      const opened: RowRule[] = others.map(({ name }) => ({
                        name,
                        ...(restFor
                          ? {
                              mode: 'chosen',
                              grants: [{ group: restFor, every: true, values: [] }],
                            }
                          : { mode: 'all' }),
                      }));
                      setRules([...rules, ...draftRules(opened)]);
                      setError(null);
                    }}
                  >
                    {t('rowPolicy.rest.open')}
                  </Button>
                </div>
                {rules.length + others.length > MOST_RULES && (
                  <p className="text-xs">{t('rowPolicy.rest.tooMany', { count: MOST_RULES })}</p>
                )}
              </div>
            )}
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
          <Button disabled={busy || stale} onClick={() => save.mutate(false)}>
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
