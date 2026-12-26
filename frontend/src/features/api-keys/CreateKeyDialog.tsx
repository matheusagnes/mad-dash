import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { authProblem } from '@/features/auth/password';
import { useCopy } from '@/lib/clipboard';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { KEY_ROLES, useCreateApiKey, type KeyRole } from './api';
import { ScopesField, type KeyLimits } from './ScopesField';

const LASTS = ['90', '365', 'never'] as const;

/** Mounted while it is open, so the secret goes away with it. */
export function CreateKeyDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('apiKeys');
  const create = useCreateApiKey();
  const { copied, copy } = useCopy();
  const id = useId();
  const [name, setName] = useState('');
  const [role, setRole] = useState<KeyRole>('editor');
  const [lasts, setLasts] = useState<(typeof LASTS)[number]>('365');
  const [limits, setLimits] = useState<KeyLimits | null>(null);
  const secret = create.data?.key;
  // With limits, it has to be good for something.
  const incomplete = name.trim() === '' || (limits !== null && Object.keys(limits).length === 0);

  return (
    <Dialog open onOpenChange={(open) => !open && !create.isPending && onClose()}>
      <DialogContent
        className="max-h-[90dvh] overflow-y-auto sm:max-w-lg"
        // A click outside must not lose what is only shown once.
        onInteractOutside={(event) => secret !== undefined && event.preventDefault()}
      >
        <DialogHeader>
          <DialogTitle>{t(secret === undefined ? 'create' : 'secretTitle')}</DialogTitle>
          <DialogDescription className="pr-8">
            {t(secret === undefined ? 'dialogHint' : 'secretHint')}
          </DialogDescription>
        </DialogHeader>
        {secret !== undefined ? (
          <div className="flex flex-col gap-4">
            <div className="flex items-center gap-2">
              <Input
                readOnly
                autoFocus
                aria-label={t('secret')}
                className="font-mono text-xs"
                value={secret}
                onFocus={(event) => event.currentTarget.select()}
              />
              <Button variant="outline" onClick={() => void copy(secret)}>
                {t(copied ? 'copied' : 'copy')}
              </Button>
            </div>
            <Button onClick={onClose}>{t('done')}</Button>
          </div>
        ) : (
          <form
            className="flex flex-col gap-4"
            onSubmit={(event) => {
              event.preventDefault();
              if (incomplete || create.isPending) return;
              create.mutate({
                name: name.trim(),
                role,
                ttlDays: lasts === 'never' ? null : Number(lasts),
                ...(limits === null
                  ? {}
                  : { scopes: Object.entries(limits).map(([part, level]) => `${part}:${level}`) }),
              });
            }}
          >
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-name`}>{t('name')}</Label>
              <Input
                id={`${id}-name`}
                required
                autoFocus
                maxLength={80}
                placeholder={t('namePlaceholder')}
                value={name}
                onChange={(event) => setName(event.target.value)}
              />
            </div>
            <fieldset className="flex flex-col gap-2">
              <legend className="mb-2 text-sm font-medium">{t('role')}</legend>
              {KEY_ROLES.map((one) => (
                <label
                  key={one}
                  className="flex cursor-pointer items-start gap-3 rounded-md border p-3 has-[:checked]:border-primary"
                >
                  <input
                    type="radio"
                    name={`${id}-role`}
                    className="mt-1 accent-primary"
                    checked={role === one}
                    aria-describedby={`${id}-${one}`}
                    aria-label={t(`roles.${one}`)}
                    onChange={() => setRole(one)}
                  />
                  <span>
                    <span className="block text-sm font-medium">{t(`roles.${one}`)}</span>
                    <span id={`${id}-${one}`} className="block text-xs text-muted-foreground">
                      {t(`roleHints.${one}`)}
                    </span>
                  </span>
                </label>
              ))}
            </fieldset>
            <ScopesField value={limits} onChange={setLimits} />
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-lasts`}>{t('lasts')}</Label>
              <select
                id={`${id}-lasts`}
                className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm"
                value={lasts}
                onChange={(event) => setLasts(event.target.value as (typeof LASTS)[number])}
              >
                {LASTS.map((one) => (
                  <option key={one} value={one}>
                    {t(`days.${one}`)}
                  </option>
                ))}
              </select>
            </div>
            <p className="text-xs text-muted-foreground">{t('groupsHint')}</p>
            {create.isError && (
              <p role="alert" className="text-sm font-medium text-destructive">
                {authProblem(create.error, t)}
              </p>
            )}
            <div className="flex justify-end gap-2">
              <Button type="button" variant="outline" disabled={create.isPending} onClick={onClose}>
                {t('common:cancel')}
              </Button>
              <Button type="submit" disabled={incomplete || create.isPending}>
                {t('create')}
              </Button>
            </div>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
