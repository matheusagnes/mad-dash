import { Trash2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { authProblem } from '@/features/auth/password';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { useUpdateSignInRules, type SignInRules } from './api';

/** Where the organization opens from. The server refuses a list without who saves it. */
export function AllowedNetworks({ rules }: { rules: SignInRules }) {
  const { t } = useTranslation('account');
  const id = useId();
  const update = useUpdateSignInRules();
  const [text, setText] = useState('');
  const { allowedIps, you } = rules;
  const covered = allowedIps.length === 0 || allowedIps.includes(you.network);

  const save = (list: string[]) =>
    update.mutate(
      { allowedIps: list },
      {
        onSuccess: () => {
          setText('');
          toast.success(t('rules.saved'));
        },
      },
    );
  const broken = update.error instanceof ApiError ? update.error.details : null;
  const problem = !update.isError
    ? null
    : JSON.stringify(broken ?? '').includes('own_address')
      ? t('rules.ownAddress', { address: you.address })
      : broken && Object.keys(broken).some((field) => field.startsWith('allowedIps'))
        ? t('rules.badNetwork')
        : authProblem(update.error, t);

  return (
    <div className="flex flex-col gap-4 rounded-lg border p-4 text-sm">
      <div>
        <h4 className="font-medium">{t('rules.networks')}</h4>
        <p className="max-w-prose text-muted-foreground">{t('rules.networksHint')}</p>
      </div>
      {allowedIps.length === 0 ? (
        <p>{t('rules.anyNetwork')}</p>
      ) : (
        <ul className="flex flex-col divide-y rounded-md border">
          {allowedIps.map((network) => (
            <li key={network} className="flex items-center justify-between gap-2 px-3 py-1">
              <span className="break-all font-mono">
                {network}
                {network === you.network && (
                  <span className="ml-2 font-sans text-muted-foreground">{t('rules.yours')}</span>
                )}
              </span>
              <Button
                size="icon"
                variant="ghost"
                aria-label={t('rules.removeNetwork', { network })}
                disabled={update.isPending}
                onClick={() => save(allowedIps.filter((one) => one !== network))}
              >
                <Trash2 className="h-4 w-4" />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <form
        className="flex flex-col gap-2"
        onSubmit={(event) => {
          event.preventDefault();
          const typed = text.split(/[\s,;]+/).filter(Boolean);
          if (typed.length === 0 || update.isPending) return;
          // The first one would leave out whoever is adding it.
          const own = allowedIps.length === 0 && !typed.includes(you.network) ? [you.network] : [];
          save([...allowedIps, ...own, ...typed]);
        }}
      >
        <Label htmlFor={id}>{t('rules.network')}</Label>
        <div className="flex flex-wrap gap-2">
          <Input
            id={id}
            className="max-w-xs font-mono"
            placeholder="203.0.113.0/24"
            autoComplete="off"
            aria-describedby={`${id}-you${problem === null ? '' : ` ${id}-problem`}`}
            aria-invalid={problem !== null}
            value={text}
            onChange={(event) => {
              setText(event.target.value);
              update.reset();
            }}
          />
          <Button type="submit" disabled={text.trim() === '' || update.isPending}>
            {t('rules.addNetwork')}
          </Button>
          {(allowedIps.length === 0 || !covered) && (
            <Button
              type="button"
              variant="outline"
              disabled={update.isPending}
              onClick={() => save([...allowedIps, you.network])}
            >
              {t('rules.addMine')}
            </Button>
          )}
        </div>
        <p id={`${id}-you`} className="text-muted-foreground">
          {t('rules.you', { address: you.address })}
          {allowedIps.length === 0 && ` ${t('rules.mineGoesToo')}`}
        </p>
        {problem !== null && (
          <p id={`${id}-problem`} role="alert" className="font-medium text-destructive">
            {problem}
          </p>
        )}
      </form>
      {you.proxyUnknown && (
        <p className="max-w-prose rounded-md border bg-muted/40 p-3">{t('rules.proxyUnknown')}</p>
      )}
    </div>
  );
}
