/**
 * The values an IdP admin pastes into Okta / Entra ID / Google Workspace.
 *
 * This card exists because that copy-paste is where SAML setups actually go
 * wrong: a trailing slash on the ACS URL or an entity id typed by hand is an
 * afternoon of "invalid audience" with no useful error anywhere. So the fields
 * are read-only, selectable on focus, and each has a copy button — and the SP
 * metadata document is one link away, because every console can import it and
 * skip the typing entirely.
 */
import { Check, Copy, Download } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useCopy } from '@/lib/clipboard';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import type { SamlConnection } from '../../sso/types';

function CopyableField({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation('settings');
  const { copied, copy } = useCopy();

  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-xs font-medium text-muted-foreground">{label}</span>
      <div className="flex items-center gap-2">
        <Input
          readOnly
          aria-label={label}
          className="h-8 font-mono text-[11px]"
          value={value}
          onFocus={(event) => event.currentTarget.select()}
        />
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void copy(value)}
          aria-label={t('sso.copy', { field: label })}
        >
          {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
        </Button>
      </div>
    </div>
  );
}

export function SpDetailsCard({ connection }: { connection: SamlConnection }) {
  const { t } = useTranslation('settings');

  return (
    <div className="flex flex-col gap-3 rounded-lg border bg-card p-4">
      <div>
        <h3 className="text-sm font-semibold">{t('sso.sp.title')}</h3>
        <p className="text-xs text-muted-foreground">{t('sso.sp.subtitle')}</p>
      </div>

      <CopyableField label={t('sso.sp.entityId')} value={connection.sp.entityId} />
      <CopyableField label={t('sso.sp.acsUrl')} value={connection.sp.acsUrl} />
      <CopyableField label={t('sso.sp.loginUrl')} value={connection.sp.loginUrl} />
      <CopyableField label={t('sso.sp.logoutUrl')} value={connection.sp.logoutUrl} />

      <div className="flex flex-wrap items-center gap-2">
        <Button asChild variant="outline" size="sm">
          {/* A real navigation: the endpoint answers an XML attachment. */}
          <a href={connection.sp.metadataUrl} download>
            <Download className="h-3.5 w-3.5" /> {t('sso.sp.download')}
          </a>
        </Button>
        <span className="text-[11px] text-muted-foreground">{t('sso.sp.downloadHint')}</span>
      </div>
    </div>
  );
}
