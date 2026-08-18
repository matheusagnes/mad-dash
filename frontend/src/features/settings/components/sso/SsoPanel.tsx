/**
 * Settings › SSO — OIDC status, the SAML connection, SCIM provisioning and
 * the member roster, in one column.
 *
 * ADMIN ONLY, and the gate is a hard `return null` like the MCP panel's:
 * this screen decides who can sign in at all and mints the credential a
 * directory uses to add and remove people, so an editor should not learn the
 * section exists. The server refuses every write the same way
 * (`org.role:admin`), and the queries stay disabled until the role is known so
 * nobody fires a request that is guaranteed to 403.
 *
 * THE ENABLE SWITCH IS LAST, deliberately. A connection is configured, tested
 * and only then turned on — and turning it on never closes the password door:
 * mad-dash has no "SSO only" setting, so a wrong certificate can lock nobody
 * out of the screen that holds the certificate field.
 */
import { ShieldCheck, TriangleAlert } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import type { SamlConnection } from '../../sso/types';
import { ProvisionedMembersTable } from './ProvisionedMembersTable';
import { SamlConnectionForm } from './SamlConnectionForm';
import { ScimTokensSection } from './ScimTokensSection';
import { SpDetailsCard } from './SpDetailsCard';
import { SsoTestDialog } from './SsoTestDialog';
import { useGenerateSpKeypair, useSaveSsoConnection, useSsoOverview } from '../../sso/queries';

/**
 * What a connection is still missing before `/login` will offer it — the same
 * three things SsoConnection::isUsable() checks, named for a human.
 */
function missingRequirements(connection: SamlConnection): Array<'entityId' | 'ssoUrl' | 'certificate'> {
  const missing: Array<'entityId' | 'ssoUrl' | 'certificate'> = [];
  if ((connection.idpEntityId ?? '').trim() === '') missing.push('entityId');
  if ((connection.idpSsoUrl ?? '').trim() === '') missing.push('ssoUrl');
  if (connection.certificates.length === 0) missing.push('certificate');

  return missing;
}

export function SsoPanel() {
  const { t, i18n } = useTranslation('settings');
  const { t: tErrors } = useTranslation('errors');
  const { isAdmin, isPending: rolePending } = useCurrentRole();

  const overview = useSsoOverview(isAdmin);
  const save = useSaveSsoConnection();
  const keypair = useGenerateSpKeypair();

  if (rolePending || !isAdmin) return null;

  const connection = overview.data?.connection ?? null;
  // The badge reports the state the LOGIN SCREEN is in, not the switch
  // position: a connection with no certificate is enabled and still absent
  // from every provider list the server hands out. `usable` is the server's
  // own isUsable(), so the two can never drift.
  const missing = connection === null ? [] : missingRequirements(connection);
  const incomplete = connection !== null && connection.enabled && !connection.usable;
  const samlState = connection?.usable ? 'sso.on' : incomplete ? 'sso.incomplete' : 'sso.off';

  const failure = (error: unknown) =>
    toast.error(
      error instanceof ApiError
        ? tErrors(error.code, { defaultValue: tErrors('http.unexpected') })
        : tErrors('http.unexpected'),
    );

  const toggleEnabled = (enabled: boolean) =>
    save.mutate(
      { enabled },
      {
        onSuccess: () => toast.success(enabled ? t('sso.enabled') : t('sso.disabled')),
        onError: failure,
      },
    );

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h2 className="text-base font-semibold">{t('sso.title')}</h2>
        <p className="text-sm text-muted-foreground">{t('sso.subtitle')}</p>
      </header>

      {overview.isPending ? (
        <Skeleton className="h-40" />
      ) : (
        <>
          {/* ---- what is live right now ---- */}
          <div className="flex flex-wrap items-center gap-2 rounded-lg border bg-card p-3 text-sm">
            <ShieldCheck className="h-4 w-4 text-muted-foreground" aria-hidden="true" />
            <span>{t('sso.providers')}</span>
            <Badge variant={overview.data?.oidc.enabled ? 'default' : 'outline'}>
              {t('sso.oidc', { state: t(overview.data?.oidc.enabled ? 'sso.on' : 'sso.off') })}
            </Badge>
            <Badge variant={connection?.usable ? 'default' : incomplete ? 'destructive' : 'outline'}>
              {t('sso.saml', { state: t(samlState) })}
            </Badge>
            <span className="basis-full text-xs text-muted-foreground">{t('sso.oidcHint')}</span>
          </div>

          {incomplete && (
            <div
              role="status"
              className="flex items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-sm"
            >
              <TriangleAlert aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-destructive" />
              <div className="min-w-0">
                <p className="font-medium">{t('sso.unusableTitle')}</p>
                <p className="text-xs text-muted-foreground">
                  {t('sso.unusableBody', {
                    missing: new Intl.ListFormat(i18n.language, {
                      type: 'conjunction',
                    }).format(missing.map((key) => t(`sso.missing.${key}`))),
                  })}
                </p>
              </div>
            </div>
          )}

          {connection && <SpDetailsCard connection={connection} />}

          <SamlConnectionForm connection={connection} />

          {connection && (
            <div className="flex flex-wrap items-center gap-3 rounded-lg border bg-card p-4">
              <div className="flex items-center gap-3">
                <Switch
                  id="sso-enabled"
                  checked={connection.enabled}
                  disabled={save.isPending}
                  onCheckedChange={toggleEnabled}
                />
                <div>
                  <Label htmlFor="sso-enabled" className="text-sm">
                    {t('sso.enableLabel')}
                  </Label>
                  <p className="text-xs text-muted-foreground">{t('sso.enableHelp')}</p>
                </div>
              </div>

              <div className="ml-auto flex gap-2">
                <SsoTestDialog />
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={keypair.isPending}
                  onClick={() =>
                    keypair.mutate(undefined, {
                      onSuccess: () => toast.success(t('sso.keypairGenerated')),
                      onError: failure,
                    })
                  }
                >
                  {connection.hasSpKeypair ? t('sso.rotateKeypair') : t('sso.generateKeypair')}
                </Button>
              </div>

              <p className="basis-full text-xs text-muted-foreground">{t('sso.escapeHatch')}</p>
            </div>
          )}

          <ScimTokensSection
            baseUrl={connection?.scim.baseUrl ?? overview.data?.urls.scimBaseUrl ?? ''}
            enabled={isAdmin}
          />

          <ProvisionedMembersTable enabled={isAdmin} />
        </>
      )}
    </section>
  );
}
