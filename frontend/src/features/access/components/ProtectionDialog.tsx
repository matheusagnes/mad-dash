import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { type SharedRows, sharedRowsOf } from '@/features/customers/api';
import { SharedRowsDialog } from '@/features/customers/SharedRowsDialog';
import type { DataAccessInventory } from '../inventory';
import { rowPolicyPath, useRowPolicy } from '../row-policy';

type Connection = DataAccessInventory['connections'][number];
type Mode = 'rules' | 'open';

/** How members who are not administrators read a connection: by its rules, or all of it. */
export function ProtectionDialog({
  source,
  others,
  onClose,
}: {
  source: Connection;
  /** The connections that stay closed until somebody decides about them. */
  others: Connection[];
  onClose: () => void;
}) {
  const { t } = useTranslation('settings');
  const client = useQueryClient();
  const policy = useRowPolicy(source.ulid);
  const [mode, setMode] = useState<Mode>(source.review === 'unrestricted' ? 'open' : 'rules');
  const [open, setOpen] = useState<string[]>([]);
  const [opens, setOpens] = useState<SharedRows[] | null>(null);
  const save = useMutation({
    mutationFn: (confirmShared: boolean) =>
      api.put(`${rowPolicyPath(source.ulid)}/protection`, {
        mode,
        baseline: policy.data!.baseline,
        open: others
          .filter((other) => open.includes(other.ulid))
          .map(({ ulid, seal }) => ({ ulid, seal })),
        ...(confirmShared ? { confirmShared } : {}),
      }),
    onError: (error) => setOpens(sharedRowsOf(error)),
    onSuccess: async () => {
      // Everything else that was read before may show less, or more.
      await client.invalidateQueries({ predicate: (query) => query.queryKey[0] !== 'row-policy' });
      toast.success(t('protection.saved'));
      onClose();
    },
  });
  const stale = save.error instanceof ApiError && save.error.status === 409;
  const reload = async () => {
    await Promise.all([
      client.invalidateQueries({ queryKey: ['data-access-inventory'] }),
      policy.refetch(),
    ]);
    setOpen([]);
    save.reset();
  };
  const rules = policy.data?.rules ?? [];
  return (
    <Dialog open onOpenChange={(open) => !open && !save.isPending && onClose()}>
      <DialogContent className="flex max-h-[90vh] max-w-2xl flex-col overflow-hidden">
        <DialogHeader className="shrink-0 pr-8">
          <DialogTitle>{t('protection.title', { name: source.name })}</DialogTitle>
          <DialogDescription>{t('protection.subtitle')}</DialogDescription>
        </DialogHeader>
        {policy.isPending && <Skeleton className="h-40" />}
        {policy.isError && (
          <div role="alert" className="space-y-2 text-sm">
            <p>{t('rowPolicy.loadError')}</p>
            <Button variant="outline" onClick={() => void policy.refetch()}>
              {t('rowPolicy.retry')}
            </Button>
          </div>
        )}
        {policy.data && (
          <div className="min-h-0 space-y-4 overflow-y-auto text-sm">
            <fieldset disabled={save.isPending} className="space-y-2">
              <legend className="mb-2 font-medium">{t('protection.question')}</legend>
              {(['rules', 'open'] as const).map((option) => (
                <label
                  key={option}
                  className="flex cursor-pointer gap-3 rounded-lg border p-3 has-[:disabled]:cursor-not-allowed has-[:checked]:border-primary has-[:disabled]:opacity-60"
                >
                  <input
                    type="radio"
                    name="protection"
                    className="mt-1 accent-primary"
                    checked={mode === option}
                    disabled={option === 'open' && source.managedStorage}
                    onChange={() => {
                      setMode(option);
                      save.reset();
                    }}
                  />
                  <span className="min-w-0">
                    <span className="font-medium">{t(`protection.${option}.label`)}</span>
                    <span className="mt-1 block text-muted-foreground">
                      {t(
                        option === 'open' && source.managedStorage
                          ? 'protection.uploads'
                          : `protection.${option}.hint`,
                      )}
                    </span>
                  </span>
                </label>
              ))}
            </fieldset>
            {mode === 'rules' && (
              <>
                <section aria-label={t('protection.tables')} className="space-y-1">
                  <h3 className="font-medium">{t('protection.tables')}</h3>
                  {rules.length === 0 ? (
                    <p className="rounded-md bg-amber-500/10 p-3">{t('protection.noRules')}</p>
                  ) : (
                    <p className="break-words">{rules.map((rule) => rule.name).join(', ')}</p>
                  )}
                  <p className="text-muted-foreground">{t('protection.effects')}</p>
                </section>
                {others.length > 0 && (
                  <fieldset disabled={save.isPending} className="space-y-1">
                    <legend className="font-medium">{t('protection.others')}</legend>
                    <p className="text-muted-foreground">{t('protection.othersHint')}</p>
                    {others.map((other) => (
                      <label key={other.ulid} className="flex min-h-9 items-center gap-2">
                        <Checkbox
                          checked={open.includes(other.ulid)}
                          disabled={other.managedStorage}
                          onCheckedChange={(checked) =>
                            setOpen(
                              checked === true
                                ? [...open, other.ulid]
                                : open.filter((ulid) => ulid !== other.ulid),
                            )
                          }
                        />
                        <span className="min-w-0 break-words">
                          {t('protection.openOther', { name: other.name })}
                          {other.managedStorage && (
                            <span className="block text-xs text-muted-foreground">
                              {t('protection.uploads')}
                            </span>
                          )}
                          {other.engine === 'lake' && (
                            <span className="block text-xs text-muted-foreground">
                              {t('protection.lake')}
                            </span>
                          )}
                        </span>
                      </label>
                    ))}
                  </fieldset>
                )}
              </>
            )}
            {save.isError && !sharedRowsOf(save.error) && (
              <div role="alert" className="space-y-2 rounded-lg border border-destructive/40 p-3">
                <p>{t(stale ? 'protection.stale' : 'protection.failed')}</p>
                {stale && (
                  <Button variant="outline" onClick={() => void reload()}>
                    {t('protection.reload')}
                  </Button>
                )}
              </div>
            )}
          </div>
        )}
        <DialogFooter className="shrink-0 border-t pt-4">
          <Button variant="outline" disabled={save.isPending} onClick={onClose}>
            {t('rowPolicy.cancel')}
          </Button>
          <Button
            disabled={!policy.isSuccess || policy.isFetching || save.isPending || stale}
            onClick={() => save.mutate(false)}
          >
            {t(save.isPending ? 'rowPolicy.saving' : `protection.${mode}.confirm`)}
          </Button>
        </DialogFooter>
        <SharedRowsDialog
          opens={opens}
          onClose={() => setOpens(null)}
          onConfirm={() => save.mutate(true)}
        />
      </DialogContent>
    </Dialog>
  );
}
