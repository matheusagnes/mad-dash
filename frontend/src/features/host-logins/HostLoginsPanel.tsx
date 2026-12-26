/** Settings › People of your system: which ones sign in to here by what they say. */
import { Check, Copy, KeyRound, Pencil, Plus, Trash2, TriangleAlert } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { INSIDE_ABILITIES } from '@/features/organizations/types';
import { useCopy } from '@/lib/clipboard';
import { errorText } from '@/lib/error-text';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Badge } from '@/shared/ui/badge';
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
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import {
  type HostLogin,
  type HostLoginPayload,
  useAddHostLogin,
  useDeleteHostLogin,
  useHostLogins,
  useSaveHostLogin,
} from './api';

const NEW: HostLoginPayload = {
  name: '',
  enabled: true,
  addsPeople: false,
  opensStudio: false,
  can: [],
};

export function HostLoginsPanel() {
  const { t, i18n } = useTranslation('hostLogins');
  const query = useHostLogins();
  const save = useSaveHostLogin();
  const remove = useDeleteHostLogin();
  const [edited, setEdited] = useState<HostLogin | 'new' | null>(null);
  const [made, setMade] = useState<{ ulid: string; secret: string } | null>(null);
  const [leaving, setLeaving] = useState<HostLogin | null>(null);
  const failed = (error: Error) => toast.error(errorText(error, t('failed')));
  const day = (moment: string) =>
    new Date(moment).toLocaleString(i18n.language, { dateStyle: 'short', timeStyle: 'short' });

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="max-w-2xl">
          <h2 className="text-base font-semibold">{t('title')}</h2>
          <p className="text-sm text-muted-foreground">{t('hint')}</p>
        </div>
        <Button size="sm" onClick={() => setEdited('new')}>
          <Plus className="h-3.5 w-3.5" aria-hidden /> {t('add')}
        </Button>
      </header>

      {query.isPending && <Skeleton className="h-24" />}
      {query.isError && (
        <div role="alert" className="space-y-2 text-sm">
          <p>{errorText(query.error)}</p>
          <Button variant="outline" size="sm" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {query.data?.length === 0 && (
        <EmptyState icon={KeyRound} title={t('empty')} description={t('emptyHint')} />
      )}
      {query.data && query.data.length > 0 && (
        <ul className="flex flex-col gap-3">
          {query.data.map((host) => (
            <li key={host.ulid} className="space-y-2 rounded-lg border bg-card p-4 text-sm">
              <div className="flex flex-wrap items-center gap-2">
                <p className="min-w-0 flex-1 break-words font-medium">{host.name}</p>
                <Switch
                  checked={host.enabled}
                  disabled={save.isPending}
                  aria-label={t('turn', { name: host.name })}
                  onCheckedChange={(enabled) =>
                    save.mutate({ ulid: host.ulid, enabled }, { onError: failed })
                  }
                />
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={t('edit', { name: host.name })}
                  onClick={() => setEdited(host)}
                >
                  <Pencil className="h-4 w-4" aria-hidden />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={t('delete', { name: host.name })}
                  onClick={() => setLeaving(host)}
                >
                  <Trash2 className="h-4 w-4" aria-hidden />
                </Button>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {host.opensStudio && <Badge variant="destructive">{t('opensStudio')}</Badge>}
                {host.addsPeople && <Badge variant="secondary">{t('addsPeople')}</Badge>}
                {host.can.map((one) => (
                  <Badge key={one} variant="outline">
                    {t(`can.${one}.title`)}
                  </Badge>
                ))}
              </div>
              <p className="break-all font-mono text-xs text-muted-foreground">kid: {host.ulid}</p>
              <p className="text-xs text-muted-foreground">
                {host.lastUsedAt ? t('used', { date: day(host.lastUsedAt) }) : t('neverUsed')}
              </p>
              {host.lastRefusal && host.lastRefusedAt && (
                <p className="flex items-start gap-1.5 text-xs">
                  <TriangleAlert
                    className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-600"
                    aria-hidden
                  />
                  {t('refused', {
                    date: day(host.lastRefusedAt),
                    reason: t(`refusals.${host.lastRefusal}`, { defaultValue: host.lastRefusal }),
                  })}
                </p>
              )}
            </li>
          ))}
        </ul>
      )}

      {edited && (
        <Editor
          host={edited === 'new' ? null : edited}
          onMade={setMade}
          onClose={() => setEdited(null)}
        />
      )}
      {made && <Secret {...made} onClose={() => setMade(null)} />}
      <AlertDialog open={leaving !== null} onOpenChange={(open) => !open && setLeaving(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('delete', { name: leaving?.name ?? '' })}</AlertDialogTitle>
            <AlertDialogDescription>{t('deleteHint')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => leaving && remove.mutate(leaving.ulid, { onError: failed })}
            >
              {t('common:delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}

function Editor({
  host,
  onMade,
  onClose,
}: {
  host: HostLogin | null;
  onMade: (made: { ulid: string; secret: string }) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation('hostLogins');
  const [form, setForm] = useState<HostLoginPayload>(
    host
      ? {
          name: host.name,
          enabled: host.enabled,
          addsPeople: host.addsPeople,
          opensStudio: host.opensStudio,
          can: host.can,
        }
      : NEW,
  );
  const add = useAddHostLogin();
  const save = useSaveHostLogin();
  const set = (changed: Partial<HostLoginPayload>) =>
    setForm((before) => ({ ...before, ...changed }));
  const submit = (event: FormEvent) => {
    event.preventDefault();
    const payload = { ...form, name: form.name.trim() };
    const onError = (error: Error) => toast.error(errorText(error, t('failed')));
    if (host) save.mutate({ ulid: host.ulid, ...payload }, { onSuccess: onClose, onError });
    else {
      add.mutate(payload, {
        onSuccess: ({ ulid, secret }) => {
          onMade({ ulid, secret });
          onClose();
        },
        onError,
      });
    }
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[85vh] overflow-y-auto">
        <form onSubmit={submit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>{host ? t('edit', { name: host.name }) : t('add')}</DialogTitle>
            <DialogDescription>{t('editorHint')}</DialogDescription>
          </DialogHeader>
          <div className="space-y-1.5">
            <Label htmlFor="host-name">{t('name')}</Label>
            <Input
              id="host-name"
              required
              maxLength={120}
              placeholder={t('nameExample')}
              value={form.name}
              onChange={(event) => set({ name: event.target.value })}
            />
          </div>
          <fieldset className="space-y-3">
            <legend className="mb-2 text-sm font-medium">{t('mayInside')}</legend>
            <p className="text-xs text-muted-foreground">{t('mayInsideHint')}</p>
            {INSIDE_ABILITIES.map((one) => (
              <Choice
                key={one}
                id={`host-can-${one}`}
                title={t(`can.${one}.title`)}
                hint={t(`can.${one}.hint`)}
                checked={form.can.includes(one)}
                onChange={(checked) =>
                  set({
                    can: INSIDE_ABILITIES.filter((other) =>
                      other === one ? checked : form.can.includes(other),
                    ),
                  })
                }
              />
            ))}
          </fieldset>
          <fieldset className="space-y-3 border-t pt-4">
            <legend className="sr-only">{t('people')}</legend>
            <Choice
              id="host-adds"
              title={t('addsPeople')}
              hint={t('addsPeopleHint')}
              checked={form.addsPeople}
              onChange={(addsPeople) => set({ addsPeople })}
            />
            <Choice
              id="host-studio"
              title={t('opensStudio')}
              hint={t('opensStudioHint')}
              checked={form.opensStudio}
              onChange={(opensStudio) => set({ opensStudio })}
            />
            {form.opensStudio && (
              <p
                role="status"
                className="flex items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-xs"
              >
                <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0 text-destructive" aria-hidden />
                {t('opensStudioWarning')}
              </p>
            )}
          </fieldset>
          <DialogFooter>
            <Button type="button" variant="ghost" onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button
              type="submit"
              disabled={form.name.trim() === '' || add.isPending || save.isPending}
            >
              {t(host ? 'common:save' : 'create')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function Choice({
  id,
  title,
  hint,
  checked,
  onChange,
}: {
  id: string;
  title: string;
  hint: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <div className="flex items-start gap-2.5">
      <Checkbox
        id={id}
        className="mt-0.5"
        checked={checked}
        aria-describedby={`${id}-hint`}
        onCheckedChange={(value) => onChange(value === true)}
      />
      <div>
        <Label htmlFor={id}>{title}</Label>
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {hint}
        </p>
      </div>
    </div>
  );
}

/** The only time that the secret is on a screen. */
function Secret({ ulid, secret, onClose }: { ulid: string; secret: string; onClose: () => void }) {
  const { t } = useTranslation('hostLogins');
  const { copy, copied } = useCopy();
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent onInteractOutside={(event) => event.preventDefault()}>
        <DialogHeader>
          <DialogTitle>{t('secret')}</DialogTitle>
          <DialogDescription>{t('secretHint')}</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1.5">
            <Label htmlFor="host-kid">{t('kid')}</Label>
            <Input id="host-kid" readOnly className="font-mono text-xs" value={ulid} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="host-secret">{t('secretLabel')}</Label>
            <div className="flex gap-2">
              <Input id="host-secret" readOnly className="font-mono text-xs" value={secret} />
              <Button
                type="button"
                variant="outline"
                size="icon"
                aria-label={t('copy')}
                onClick={() => void copy(secret)}
              >
                {copied ? (
                  <Check className="h-4 w-4" aria-hidden />
                ) : (
                  <Copy className="h-4 w-4" aria-hidden />
                )}
              </Button>
            </div>
          </div>
        </div>
        <DialogFooter>
          <Button onClick={onClose}>{t('kept')}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
