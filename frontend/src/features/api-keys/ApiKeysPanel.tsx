import { KeyRound } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { when } from '@/features/account/when';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { useApiKeys, type ApiKey } from './api';
import { CreateKeyDialog } from './CreateKeyDialog';
import { KeyUsageDialog } from './KeyUsageDialog';
import { RenewKeyDialog } from './RenewKeyDialog';
import { RevokeKeyDialog } from './RevokeKeyDialog';

const isExpired = (key: ApiKey, now: number) =>
  key.expiresAt !== null && Date.parse(key.expiresAt) <= now;

/** Settings › API keys, for administrators: the keys of the servers of the customer. */
export function ApiKeysPanel() {
  const { t, i18n } = useTranslation('apiKeys');
  const keys = useApiKeys();
  const [creating, setCreating] = useState(false);
  const [revoking, setRevoking] = useState<ApiKey | null>(null);
  const [renewing, setRenewing] = useState<ApiKey | null>(null);
  const [reading, setReading] = useState<ApiKey | null>(null);
  const [opened] = useState(() => Date.now());

  return (
    <section
      id="api-keys"
      aria-labelledby="api-keys-title"
      className="flex scroll-mt-6 flex-col gap-4"
    >
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h3 id="api-keys-title" className="text-base font-semibold">
            {t('title')}
          </h3>
          <p className="max-w-3xl text-sm text-muted-foreground">{t('hint')}</p>
        </div>
        <Button onClick={() => setCreating(true)}>{t('create')}</Button>
      </header>

      {keys.isPending && <Skeleton className="h-16 w-full" />}
      {keys.isError && (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-3 rounded-lg border p-4 text-sm"
        >
          {t('failed')}
          <Button size="sm" variant="outline" onClick={() => void keys.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {keys.data?.length === 0 && (
        <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
          {t('empty')}
        </p>
      )}
      {keys.data !== undefined && keys.data.length > 0 && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {keys.data.map((key) => {
            const expired = isExpired(key, opened);
            return (
              <li key={key.id} className="flex flex-wrap items-center gap-3 px-4 py-3">
                <KeyRound className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                <div className="min-w-0 flex-1 basis-48">
                  <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                    <span className="min-w-0 truncate">{key.name}</span>
                    <Badge variant="secondary">{t(`roles.${key.role}`)}</Badge>
                    {key.scopes !== null && (
                      <Badge variant="outline">
                        {t('scopeCount', { count: key.scopes.length })}
                      </Badge>
                    )}
                    {expired && <Badge variant="destructive">{t('expired')}</Badge>}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    <span className="font-mono">{key.prefix}…</span>
                    {[
                      key.lastUsedAt === null
                        ? t('unused')
                        : t('used', { at: when(key.lastUsedAt, i18n.language) }),
                      key.requests > 0 && t('requests', { count: key.requests }),
                      key.expiresAt !== null &&
                        !expired &&
                        t('expires', { at: when(key.expiresAt, i18n.language) }),
                      key.previousUntil !== null &&
                        t('previousUntil', { at: when(key.previousUntil, i18n.language) }),
                      key.createdBy !== null && t('by', { name: key.createdBy }),
                    ]
                      .filter(Boolean)
                      .map((part) => ` · ${part}`)
                      .join('')}
                  </p>
                </div>
                <div className="flex flex-wrap gap-2">
                  <Button
                    size="sm"
                    variant="outline"
                    aria-label={t('usageNamed', { name: key.name })}
                    onClick={() => setReading(key)}
                  >
                    {t('usage')}
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    aria-label={t('renewNamed', { name: key.name })}
                    onClick={() => setRenewing(key)}
                  >
                    {t('renew')}
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    aria-label={t('revokeNamed', { name: key.name })}
                    onClick={() => setRevoking(key)}
                  >
                    {t('revoke')}
                  </Button>
                </div>
              </li>
            );
          })}
        </ul>
      )}

      {creating && <CreateKeyDialog onClose={() => setCreating(false)} />}
      {reading !== null && <KeyUsageDialog apiKey={reading} onClose={() => setReading(null)} />}
      {renewing !== null && (
        <RenewKeyDialog
          apiKey={renewing}
          expired={isExpired(renewing, opened)}
          onClose={() => setRenewing(null)}
        />
      )}
      {revoking !== null && <RevokeKeyDialog apiKey={revoking} onClose={() => setRevoking(null)} />}
    </section>
  );
}
