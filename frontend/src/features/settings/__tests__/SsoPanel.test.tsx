/**
 * Settings › SSO.
 *
 * The assertions that matter are the ones a mistake would be expensive in:
 * the panel does not exist for a non-admin, the SCIM secret appears exactly
 * once and never in the list, the URLs an IdP admin has to paste are rendered
 * verbatim, the "test connection" dialog says WHICH check failed, and the
 * roster reports where each membership came from.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership, renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { SsoPanel } from '../components/sso/SsoPanel';

const server = setupTestServer();

const ME = '*/api/v1/auth/me';
const CONNECTION = '*/api/v1/sso/connection';
const TOKENS = '*/api/v1/sso/scim/tokens';
const MEMBERS = '*/api/v1/sso/members';
const TEST = '*/api/v1/sso/connection/test';

const ACS = 'https://bi.example.test/api/v1/auth/saml/01jconn/acs';
const ENTITY_ID = 'https://bi.example.test/api/v1/auth/saml/01jconn/metadata';
const SCIM_BASE = 'https://bi.example.test/scim/v2';

function connection(overrides: Record<string, unknown> = {}) {
  return {
    ulid: '01jconn',
    enabled: true,
    idpEntityId: 'https://idp.example.test/metadata',
    idpSsoUrl: 'https://idp.example.test/sso',
    idpSloUrl: null,
    certificates: [{ fingerprint: 'AB:CD', notAfter: '2030-01-01T00:00:00Z', subject: '/CN=idp' }],
    nameIdFormat: 'urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress',
    requestBinding: 'redirect',
    wantAssertionsSigned: true,
    wantResponseSigned: false,
    signAuthnRequests: false,
    hasSpKeypair: false,
    allowIdpInitiated: false,
    clockSkewS: 60,
    jitProvisioning: true,
    attributeMap: { email: 'email', name: 'name', groups: 'groups' },
    groupRoleMap: { 'BI-Admins': 'admin' },
    defaultRole: 'viewer',
    lastLoginAt: null,
    usable: true,
    sp: {
      entityId: ENTITY_ID,
      acsUrl: ACS,
      metadataUrl: ENTITY_ID,
      loginUrl: 'https://bi.example.test/api/v1/auth/saml/01jconn/login',
      logoutUrl: 'https://bi.example.test/api/v1/auth/saml/01jconn/logout',
      certificate: null,
    },
    scim: { baseUrl: SCIM_BASE },
    ...overrides,
  };
}

function handlers({
  role = 'admin' as 'admin' | 'viewer',
  sso = connection() as Record<string, unknown> | null,
  tokens = [] as unknown[],
  members = [] as unknown[],
} = {}) {
  server.use(
    http.get(ME, () => HttpResponse.json({ data: makeMembership(role) })),
    http.get(CONNECTION, () =>
      HttpResponse.json({
        data: {
          connection: sso,
          urls: { scimBaseUrl: SCIM_BASE, appUrl: 'https://bi.example.test' },
          oidc: { enabled: false },
        },
      }),
    ),
    http.get(TOKENS, () => HttpResponse.json({ data: tokens })),
    http.get(MEMBERS, () =>
      HttpResponse.json({
        data: members,
        meta: { page: 1, perPage: 25, total: members.length },
      }),
    ),
  );
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('SsoPanel', () => {
  it('does not exist for a non-admin — not even as a disabled section', async () => {
    handlers({ role: 'viewer' });
    const { container } = renderWithProviders(<SsoPanel />);

    await waitFor(() => expect(container.querySelector('section')).toBeNull());
    expect(screen.queryByText('Login único (SAML + SCIM)')).not.toBeInTheDocument();
  });

  it('renders the exact URLs an identity-provider admin has to paste', async () => {
    handlers();
    renderWithProviders(<SsoPanel />);

    expect(await screen.findByDisplayValue(ACS)).toBeInTheDocument();
    expect(screen.getByDisplayValue(ENTITY_ID)).toBeInTheDocument();
    expect(screen.getByDisplayValue(SCIM_BASE)).toBeInTheDocument();

    // The metadata file is a real download link, not a fetch.
    const link = screen.getByRole('link', { name: /metadata do SP/i });
    expect(link).toHaveAttribute('href', ENTITY_ID);
  });

  it('reports the state /login is actually in, not the switch position', async () => {
    // Enabled with zero certificates: the server filters this row OUT of
    // the provider list, so a green "SAML ligado" badge would promise a
    // button nobody will ever see.
    handlers({ sso: connection({ enabled: true, usable: false, certificates: [] }) });
    renderWithProviders(<SsoPanel />);

    expect(await screen.findByText('SAML incompleto')).toBeInTheDocument();
    expect(screen.queryByText('SAML ligado')).not.toBeInTheDocument();
    // …and it says WHAT is missing, so the fix is one field away.
    expect(screen.getByText(/pelo menos um certificado do IdP/)).toBeInTheDocument();
  });

  it('says nothing is missing once the connection is usable', async () => {
    handlers();
    renderWithProviders(<SsoPanel />);

    expect(await screen.findByText('SAML ligado')).toBeInTheDocument();
    expect(screen.queryByText(/certificado do IdP/)).not.toBeInTheDocument();
  });

  it('saves where the provider ends a session, and says that it takes a key', async () => {
    handlers();
    let sent: Record<string, unknown> = {};
    server.use(
      http.put(CONNECTION, async ({ request }) => {
        sent = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: connection() });
      }),
    );
    renderWithProviders(<SsoPanel />);
    const user = userEvent.setup();

    const field = await screen.findByLabelText('URL de saída (logout único)');
    expect(screen.getByDisplayValue(/01jconn\/logout$/)).toBeInTheDocument();
    await user.type(field, 'https://idp.example.test/slo');
    expect(field).toHaveAccessibleDescription(/gere o par de chaves/);
    await user.click(screen.getByRole('button', { name: 'Salvar conexão' }));
    await waitFor(() => expect(sent.idpSloUrl).toBe('https://idp.example.test/slo'));
  });

  it('offers the form even before anything is configured', async () => {
    handlers({ sso: null });
    renderWithProviders(<SsoPanel />);

    expect(await screen.findByLabelText('Entity ID do provedor de identidade')).toBeInTheDocument();
    // Nothing to paste yet, so no SP card — but the SCIM base URL is already
    // known and useful.
    expect(screen.queryByDisplayValue(ACS)).not.toBeInTheDocument();
    expect(screen.getByDisplayValue(SCIM_BASE)).toBeInTheDocument();
  });

  it('shows a minted SCIM token exactly once and never in the list', async () => {
    const secret = 'mdscim_0123456789abcdef0123456789abcdef';
    handlers();
    server.use(
      http.post(TOKENS, () =>
        HttpResponse.json(
          {
            data: {
              id: 1,
              name: 'Okta',
              tokenPrefix: 'mdscim_0123456789',
              lastUsedAt: null,
              expiresAt: null,
              revokedAt: null,
              createdAt: '2026-08-19T10:00:00Z',
              createdBy: 'Ana',
              token: secret,
            },
          },
          { status: 201 },
        ),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<SsoPanel />);

    await user.click(await screen.findByRole('button', { name: 'Novo token' }));
    // Two "Nome" labels exist on the screen (the attribute map has one too);
    // the dialog's field is the one with the placeholder.
    await user.type(await screen.findByPlaceholderText('Okta'), 'Okta');
    await user.click(screen.getByRole('button', { name: 'Criar token' }));

    // The one and only reveal.
    expect(await screen.findByDisplayValue(secret)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Pronto' }));

    await waitFor(() => expect(screen.queryByDisplayValue(secret)).not.toBeInTheDocument());
  });

  it('reports which check refused a pasted response, in the validator’s own words', async () => {
    handlers();
    server.use(
      http.post(TEST, () =>
        HttpResponse.json({
          data: {
            checks: [
              { key: 'entityId', ok: true, detail: null },
              { key: 'certificate', ok: false, detail: null },
            ],
            probe: {
              ok: false,
              message: 'Assertion audience does not include this service provider',
              email: null,
              groups: [],
              role: null,
              signedElements: [],
            },
          },
        }),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<SsoPanel />);

    await user.click(await screen.findByRole('button', { name: 'Testar conexão' }));

    // The failing check is named, and so is the fix.
    expect(await screen.findByText('Certificado de assinatura configurado')).toBeInTheDocument();
    expect(
      screen.getByText('Importe o metadata acima, ou cole o certificado de assinatura.'),
    ).toBeInTheDocument();

    await user.type(screen.getByLabelText(/SAMLResponse real/i), 'PHNhbWw+');
    await user.click(screen.getByRole('button', { name: 'Validar esta resposta' }));

    expect(
      await screen.findByText('Assertion audience does not include this service provider'),
    ).toBeInTheDocument();
  });

  it('reports where every membership came from, deprovisioned ones included', async () => {
    handlers({
      members: [
        {
          ulid: 'u1',
          name: 'Ana',
          email: 'ana@acme.example',
          role: 'admin',
          source: 'scim',
          externalId: '00u1',
          active: true,
          deactivatedAt: null,
          joinedAt: '2026-08-01T10:00:00Z',
        },
        {
          ulid: 'u2',
          name: 'Bruno',
          email: 'bruno@acme.example',
          role: 'viewer',
          source: 'local',
          externalId: null,
          active: false,
          deactivatedAt: '2026-08-18T10:00:00Z',
          joinedAt: '2026-07-01T10:00:00Z',
        },
      ],
    });

    renderWithProviders(<SsoPanel />);

    expect(await screen.findByText('ana@acme.example')).toBeInTheDocument();
    expect(screen.getByText('SCIM')).toBeInTheDocument();
    expect(screen.getByText('Local')).toBeInTheDocument();
    // A leaver stays listed — "she was offboarded" is an answer, "she is gone
    // from the list" is not.
    expect(screen.getByText('Desprovisionada')).toBeInTheDocument();
  });
});
