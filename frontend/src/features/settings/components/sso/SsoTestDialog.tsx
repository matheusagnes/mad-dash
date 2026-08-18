/**
 * "Test connection" — the answer to "it does not work and nobody can tell me
 * why".
 *
 * TWO LEVELS. The static checks run against the saved configuration and are
 * cheap enough to run every time the dialog opens: is there an entity id, is
 * the sign-on URL https, is a certificate configured, is any of them expired,
 * is APP_URL https (an http one silently breaks every real IdP). The second
 * level is the one that actually settles arguments: the admin pastes the
 * base64 `SAMLResponse` their browser posted, and the REAL validator reports
 * the exact check that refused it — audience, signature, clock, replay.
 *
 * That specificity is safe here and only here: the endpoint is admin-only.
 * The login path deliberately says nothing, because an attacker probing which
 * check failed is how a validator gets taken apart.
 */
import { CheckCircle2, TestTube2, XCircle } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/shared/ui/dialog';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { useTestSsoConnection } from '../../sso/queries';

/**
 * The dialog owns its own trigger on purpose. Opening it RUNS the checks — a
 * "test connection" button that opens an empty panel and waits for a second
 * click is the thing this whole screen exists to avoid — and routing every
 * open through Radix's `onOpenChange` is what makes "open" and "run" a single
 * event instead of two states that can disagree.
 */
export function SsoTestDialog() {
  const { t } = useTranslation('settings');
  const { t: tErrors } = useTranslation('errors');
  const [open, setOpen] = useState(false);
  const [sample, setSample] = useState('');
  const test = useTestSsoConnection();

  const run = (samlResponse?: string) => test.mutate(samlResponse);

  const handleOpenChange = (next: boolean) => {
    if (next) run(undefined);
    else {
      setSample('');
      test.reset();
    }
    setOpen(next);
  };

  const result = test.data;
  const probe = result?.probe ?? null;

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>
        <Button type="button" size="sm" variant="outline">
          <TestTube2 className="h-3.5 w-3.5" /> {t('sso.test.open')}
        </Button>
      </DialogTrigger>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('sso.test.title')}</DialogTitle>
          <DialogDescription>{t('sso.test.subtitle')}</DialogDescription>
        </DialogHeader>

        {test.isPending && <Skeleton className="h-32" />}

        {test.isError && (
          <p role="alert" className="text-sm text-destructive">
            {test.error instanceof ApiError
              ? tErrors(test.error.code, { defaultValue: tErrors('http.unexpected') })
              : tErrors('http.unexpected')}
          </p>
        )}

        {result && (
          <ul className="flex flex-col gap-2">
            {result.checks.map((check) => (
              <li key={check.key} className="flex items-start gap-2 text-sm">
                {check.ok ? (
                  <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" aria-hidden="true" />
                ) : (
                  <XCircle className="mt-0.5 h-4 w-4 shrink-0 text-destructive" aria-hidden="true" />
                )}
                <span className="min-w-0">
                  <span className={check.ok ? '' : 'font-medium text-destructive'}>
                    {t(`sso.test.checks.${check.key}`)}
                  </span>
                  {!check.ok && (
                    <span className="block text-xs text-muted-foreground">
                      {t(`sso.test.fix.${check.key}`)}
                    </span>
                  )}
                  {check.ok && check.detail === 'expiringSoon' && (
                    <span className="block text-xs text-amber-600">
                      {t('sso.test.expiringSoon')}
                    </span>
                  )}
                </span>
              </li>
            ))}
          </ul>
        )}

        <div className="flex flex-col gap-2 border-t pt-3">
          <Label htmlFor="sso-sample">{t('sso.test.sample')}</Label>
          <p className="text-xs text-muted-foreground">{t('sso.test.sampleHelp')}</p>
          <textarea
            id="sso-sample"
            className="h-20 w-full resize-y rounded-md border bg-secondary/30 p-2 font-mono text-[10px]"
            value={sample}
            onChange={(event) => setSample(event.target.value)}
          />
          <div>
            <Button
              type="button"
              size="sm"
              variant="secondary"
              disabled={sample.trim() === '' || test.isPending}
              onClick={() => run(sample.trim())}
            >
              {t('sso.test.validate')}
            </Button>
          </div>

          {probe && probe.ok && (
            <div role="status" className="rounded-md border border-emerald-600/40 bg-emerald-600/5 p-3 text-xs">
              <p className="font-medium text-emerald-700">{t('sso.test.probeOk')}</p>
              <p>{t('sso.test.probeEmail', { email: probe.email ?? '—' })}</p>
              <p>{t('sso.test.probeRole', { role: t(`sso.roles.${probe.role ?? 'viewer'}`) })}</p>
              <p>
                {t('sso.test.probeGroups', {
                  groups: probe.groups.length > 0 ? probe.groups.join(', ') : '—',
                })}
              </p>
              <p>{t('sso.test.probeSigned', { elements: probe.signedElements.join(', ') || '—' })}</p>
            </div>
          )}

          {probe && !probe.ok && (
            <div role="alert" className="rounded-md border border-destructive/40 bg-destructive/5 p-3 text-xs">
              <p className="font-medium text-destructive">{t('sso.test.probeFailed')}</p>
              {/* The validator's own wording — English, technical, and exactly
                  what the admin needs to search their IdP's settings for. */}
              <p className="font-mono">{probe.message}</p>
            </div>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
