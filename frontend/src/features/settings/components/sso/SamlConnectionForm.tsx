/**
 * The SAML connection form.
 *
 * TWO WAYS IN, and the fast one is first: paste (or upload) the identity
 * provider's metadata document and every field below fills itself in —
 * entity id, sign-on URL, signing certificate, NameID format. Typing a base64
 * certificate by hand is the single most error-prone step of a SAML setup, so
 * the form is built to make it unnecessary rather than merely possible.
 *
 * The group → role map is a small key/value editor rather than free JSON: a
 * mistyped role name silently means "no mapping", and "no mapping" means the
 * whole company lands on the default role. The role side is therefore a
 * closed list, and `owner` is not on it — the server refuses it too.
 */
import { Plus, Trash2, Upload } from 'lucide-react';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { OtherAttributes } from './OtherAttributes';
import { useParseIdpMetadata, useSaveSsoConnection } from '../../sso/queries';
import type { AttributeMap, RequestBinding, SamlConnection, SsoRole } from '../../sso/types';

const ROLES: SsoRole[] = ['admin', 'editor', 'viewer'];

const NAMEID_FORMATS = [
  'urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress',
  'urn:oasis:names:tc:SAML:2.0:nameid-format:persistent',
  'urn:oasis:names:tc:SAML:2.0:nameid-format:transient',
  'urn:oasis:names:tc:SAML:1.1:nameid-format:unspecified',
];

interface FormState {
  idpEntityId: string;
  idpSsoUrl: string;
  idpSloUrl: string;
  certificates: string[];
  nameIdFormat: string;
  requestBinding: RequestBinding;
  wantAssertionsSigned: boolean;
  wantResponseSigned: boolean;
  signAuthnRequests: boolean;
  allowIdpInitiated: boolean;
  jitProvisioning: boolean;
  clockSkewS: number;
  attributeMap: AttributeMap;
  groupRoleMap: Record<string, SsoRole>;
  defaultRole: SsoRole;
}

function toFormState(connection: SamlConnection | null): FormState {
  return {
    idpEntityId: connection?.idpEntityId ?? '',
    idpSsoUrl: connection?.idpSsoUrl ?? '',
    idpSloUrl: connection?.idpSloUrl ?? '',
    certificates: [],
    nameIdFormat: connection?.nameIdFormat ?? NAMEID_FORMATS[0],
    requestBinding: connection?.requestBinding ?? 'redirect',
    wantAssertionsSigned: connection?.wantAssertionsSigned ?? true,
    wantResponseSigned: connection?.wantResponseSigned ?? false,
    signAuthnRequests: connection?.signAuthnRequests ?? false,
    allowIdpInitiated: connection?.allowIdpInitiated ?? false,
    jitProvisioning: connection?.jitProvisioning ?? true,
    clockSkewS: connection?.clockSkewS ?? 60,
    attributeMap: connection?.attributeMap ?? { email: '', name: '', groups: '' },
    groupRoleMap: connection?.groupRoleMap ?? {},
    defaultRole: connection?.defaultRole ?? 'viewer',
  };
}

export function SamlConnectionForm({ connection }: { connection: SamlConnection | null }) {
  const { t } = useTranslation('settings');
  const { t: tErrors } = useTranslation('errors');

  const [form, setForm] = useState<FormState>(() => toFormState(connection));
  const [metadata, setMetadata] = useState('');
  const [newGroup, setNewGroup] = useState('');
  const fileInput = useRef<HTMLInputElement>(null);

  const save = useSaveSsoConnection();
  const parse = useParseIdpMetadata();

  // The server owns the truth — it normalizes pasted certificates and clamps
  // the skew — so a save that lands re-seeds the form from what was actually
  // stored. Adjusted DURING render rather than in an effect: that is React's
  // documented way to reset state when a prop changes, and it avoids the
  // extra paint (and the lint rule) an effect would cost.
  const [seed, setSeed] = useState(connection);

  if (seed !== connection) {
    setSeed(connection);
    setForm(toFormState(connection));
  }

  const patch = (changes: Partial<FormState>) => setForm((current) => ({ ...current, ...changes }));

  const message = (failure: unknown) =>
    failure instanceof ApiError
      ? // Metadata parsing answers a specific, actionable message; everything
        // else localizes by code like the rest of the API.
        (failure.message ?? tErrors(failure.code, { defaultValue: tErrors('http.unexpected') }))
      : tErrors('http.unexpected');

  const applyMetadata = (xml: string) => {
    if (xml.trim() === '') return;

    parse.mutate(xml, {
      onSuccess: (parsed) => {
        patch({
          idpEntityId: parsed.idpEntityId ?? form.idpEntityId,
          idpSsoUrl: parsed.idpSsoUrl ?? form.idpSsoUrl,
          idpSloUrl: parsed.idpSloUrl ?? form.idpSloUrl,
          certificates: parsed.certificates,
          nameIdFormat: parsed.nameIdFormat ?? form.nameIdFormat,
        });
        setMetadata('');
        toast.success(t('sso.form.metadataApplied', { count: parsed.certificates.length }));
      },
      onError: (failure: unknown) => toast.error(message(failure)),
    });
  };

  const onFile = (file: File | undefined) => {
    if (!file) return;
    void file.text().then(applyMetadata);
  };

  const submit = (event: React.FormEvent) => {
    event.preventDefault();

    save.mutate(
      {
        idpEntityId: form.idpEntityId.trim(),
        idpSsoUrl: form.idpSsoUrl.trim(),
        idpSloUrl: form.idpSloUrl.trim() || null,
        // Only sent when the admin actually supplied new ones — an empty list
        // must never be mistaken for "remove every trusted certificate".
        ...(form.certificates.length > 0 ? { certificates: form.certificates } : {}),
        nameIdFormat: form.nameIdFormat,
        requestBinding: form.requestBinding,
        wantAssertionsSigned: form.wantAssertionsSigned,
        wantResponseSigned: form.wantResponseSigned,
        signAuthnRequests: form.signAuthnRequests,
        allowIdpInitiated: form.allowIdpInitiated,
        jitProvisioning: form.jitProvisioning,
        clockSkewS: form.clockSkewS,
        attributeMap: form.attributeMap,
        groupRoleMap: form.groupRoleMap,
        defaultRole: form.defaultRole,
      },
      {
        onSuccess: () => toast.success(t('sso.form.saved')),
        onError: (failure: unknown) => toast.error(message(failure)),
      },
    );
  };

  const groups = Object.entries(form.groupRoleMap);

  return (
    <form className="flex flex-col gap-5 rounded-lg border bg-card p-4" onSubmit={submit}>
      {/* ---- metadata import ---- */}
      <div className="flex flex-col gap-2">
        <Label htmlFor="sso-metadata">{t('sso.form.metadata')}</Label>
        <p className="text-xs text-muted-foreground">{t('sso.form.metadataHelp')}</p>
        <textarea
          id="sso-metadata"
          className="h-24 w-full resize-y rounded-md border bg-secondary/30 p-2 font-mono text-[11px]"
          placeholder={t('sso.form.metadataPlaceholder')}
          value={metadata}
          onChange={(event) => setMetadata(event.target.value)}
        />
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            size="sm"
            variant="secondary"
            disabled={metadata.trim() === '' || parse.isPending}
            onClick={() => applyMetadata(metadata)}
          >
            {parse.isPending ? t('sso.form.parsing') : t('sso.form.parse')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => fileInput.current?.click()}
          >
            <Upload className="h-3.5 w-3.5" /> {t('sso.form.upload')}
          </Button>
          <input
            ref={fileInput}
            type="file"
            accept=".xml,text/xml,application/xml"
            className="hidden"
            aria-label={t('sso.form.upload')}
            onChange={(event) => onFile(event.target.files?.[0])}
          />
          {form.certificates.length > 0 && (
            <span className="text-[11px] text-muted-foreground">
              {t('sso.form.pendingCertificates', { count: form.certificates.length })}
            </span>
          )}
        </div>
      </div>

      {/* ---- identity provider ---- */}
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="sso-entity">{t('sso.form.idpEntityId')}</Label>
          <Input
            id="sso-entity"
            value={form.idpEntityId}
            onChange={(event) => patch({ idpEntityId: event.target.value })}
            placeholder="https://idp.example.com/metadata"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="sso-sso-url">{t('sso.form.idpSsoUrl')}</Label>
          <Input
            id="sso-sso-url"
            value={form.idpSsoUrl}
            onChange={(event) => patch({ idpSsoUrl: event.target.value })}
            placeholder="https://idp.example.com/sso/saml"
          />
        </div>
        <div className="flex flex-col gap-1.5 sm:col-span-2">
          <Label htmlFor="sso-slo-url">{t('sso.form.idpSloUrl')}</Label>
          <Input
            id="sso-slo-url"
            aria-describedby="sso-slo-help"
            value={form.idpSloUrl}
            onChange={(event) => patch({ idpSloUrl: event.target.value })}
            placeholder="https://idp.example.com/slo/saml"
          />
          <p id="sso-slo-help" className="text-xs text-muted-foreground">
            {t(
              form.idpSloUrl.trim() !== '' && connection && !connection.hasSpKeypair
                ? 'sso.form.idpSloUrlNeedsKey'
                : 'sso.form.idpSloUrlHelp',
            )}
          </p>
        </div>
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="sso-nameid">{t('sso.form.nameIdFormat')}</Label>
          <Select
            value={form.nameIdFormat}
            onValueChange={(value) => patch({ nameIdFormat: value })}
          >
            <SelectTrigger id="sso-nameid">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {NAMEID_FORMATS.map((format) => (
                <SelectItem key={format} value={format}>
                  {format.split(':').pop()}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="sso-binding">{t('sso.form.requestBinding')}</Label>
          <Select
            value={form.requestBinding}
            onValueChange={(value) => patch({ requestBinding: value as RequestBinding })}
          >
            <SelectTrigger id="sso-binding">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="redirect">{t('sso.form.bindingRedirect')}</SelectItem>
              <SelectItem value="post">{t('sso.form.bindingPost')}</SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>

      {/* ---- attribute mapping ---- */}
      <fieldset className="flex flex-col gap-2">
        <legend className="text-sm font-medium">{t('sso.form.attributes')}</legend>
        <p className="text-xs text-muted-foreground">{t('sso.form.attributesHelp')}</p>
        <div className="grid gap-3 sm:grid-cols-3">
          {(['email', 'name', 'groups'] as const).map((key) => (
            <div key={key} className="flex flex-col gap-1.5">
              <Label htmlFor={`sso-attr-${key}`}>{t(`sso.form.attribute.${key}`)}</Label>
              <Input
                id={`sso-attr-${key}`}
                className="font-mono text-[11px]"
                value={form.attributeMap[key]}
                onChange={(event) =>
                  patch({ attributeMap: { ...form.attributeMap, [key]: event.target.value } })
                }
              />
            </div>
          ))}
        </div>
        <OtherAttributes
          value={form.attributeMap.others ?? {}}
          onChange={(others) => patch({ attributeMap: { ...form.attributeMap, others } })}
        />
      </fieldset>

      {/* ---- role mapping ---- */}
      <fieldset className="flex flex-col gap-2">
        <legend className="text-sm font-medium">{t('sso.form.roles')}</legend>
        <p className="text-xs text-muted-foreground">{t('sso.form.rolesHelp')}</p>

        {groups.length === 0 && (
          <p className="rounded-md border border-dashed p-3 text-center text-xs text-muted-foreground">
            {t('sso.form.rolesEmpty')}
          </p>
        )}

        <ul className="flex flex-col gap-2">
          {groups.map(([group, role]) => (
            <li key={group} className="flex items-center gap-2">
              <span className="min-w-0 flex-1 truncate rounded-md border bg-secondary/30 px-2 py-1.5 text-xs">
                {group}
              </span>
              <Select
                value={role}
                onValueChange={(value) =>
                  patch({ groupRoleMap: { ...form.groupRoleMap, [group]: value as SsoRole } })
                }
              >
                <SelectTrigger className="w-32" aria-label={t('sso.form.roleFor', { group })}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {ROLES.map((option) => (
                    <SelectItem key={option} value={option}>
                      {t(`sso.roles.${option}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                aria-label={t('sso.form.removeGroup', { group })}
                onClick={() => {
                  const next = { ...form.groupRoleMap };
                  delete next[group];
                  patch({ groupRoleMap: next });
                }}
              >
                <Trash2 className="h-3.5 w-3.5" />
              </Button>
            </li>
          ))}
        </ul>

        <div className="flex items-center gap-2">
          <Input
            aria-label={t('sso.form.newGroup')}
            placeholder={t('sso.form.newGroup')}
            value={newGroup}
            onChange={(event) => setNewGroup(event.target.value)}
          />
          <Button
            type="button"
            size="sm"
            variant="secondary"
            disabled={newGroup.trim() === ''}
            onClick={() => {
              patch({ groupRoleMap: { ...form.groupRoleMap, [newGroup.trim()]: 'viewer' } });
              setNewGroup('');
            }}
          >
            <Plus className="h-3.5 w-3.5" /> {t('sso.form.addGroup')}
          </Button>
        </div>

        <div className="flex flex-col gap-1.5 sm:max-w-48">
          <Label htmlFor="sso-default-role">{t('sso.form.defaultRole')}</Label>
          <Select
            value={form.defaultRole}
            onValueChange={(value) => patch({ defaultRole: value as SsoRole })}
          >
            <SelectTrigger id="sso-default-role">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {ROLES.map((option) => (
                <SelectItem key={option} value={option}>
                  {t(`sso.roles.${option}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </fieldset>

      {/* ---- security switches ---- */}
      <fieldset className="flex flex-col gap-3">
        <legend className="text-sm font-medium">{t('sso.form.security')}</legend>

        {(
          [
            ['wantAssertionsSigned', form.wantAssertionsSigned],
            ['wantResponseSigned', form.wantResponseSigned],
            ['signAuthnRequests', form.signAuthnRequests],
            ['allowIdpInitiated', form.allowIdpInitiated],
            ['jitProvisioning', form.jitProvisioning],
          ] as const
        ).map(([key, value]) => (
          <div key={key} className="flex items-start justify-between gap-4">
            <div className="min-w-0">
              <Label htmlFor={`sso-${key}`} className="text-sm">
                {t(`sso.form.${key}`)}
              </Label>
              <p className="text-xs text-muted-foreground">{t(`sso.form.${key}Help`)}</p>
            </div>
            <Switch
              id={`sso-${key}`}
              checked={value}
              onCheckedChange={(checked) => patch({ [key]: checked } as Partial<FormState>)}
            />
          </div>
        ))}

        <div className="flex flex-col gap-1.5 sm:max-w-48">
          <Label htmlFor="sso-skew">{t('sso.form.clockSkew')}</Label>
          <Input
            id="sso-skew"
            type="number"
            min={0}
            max={300}
            value={form.clockSkewS}
            onChange={(event) => patch({ clockSkewS: Number(event.target.value) })}
          />
          <p className="text-xs text-muted-foreground">{t('sso.form.clockSkewHelp')}</p>
        </div>
      </fieldset>

      <div className="flex items-center gap-3">
        <Button type="submit" disabled={save.isPending}>
          {save.isPending ? t('sso.form.saving') : t('sso.form.save')}
        </Button>
        {connection?.certificates.length ? (
          <span className="text-[11px] text-muted-foreground">
            {t('sso.form.trusted', { count: connection.certificates.length })}
          </span>
        ) : null}
      </div>
    </form>
  );
}
