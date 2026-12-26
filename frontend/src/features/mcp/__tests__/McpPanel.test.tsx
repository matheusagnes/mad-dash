import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership, renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { McpPanel } from '../components/McpPanel';
import { MyProgramsPanel } from '../components/MyProgramsPanel';

const server = setupTestServer();

const ME = '*/api/v1/auth/me';
const CONFIG = '*/api/v1/mcp/config';
const CATALOG = '*/api/v1/mcp/tool-catalog';
const TOKENS = '*/api/v1/mcp/tokens';

const ENDPOINT = 'https://bi.example.com/mcp/v1';

const CATALOG_BODY = {
  tools: [
    {
      name: 'whoami',
      description: 'Who you are.',
      minimumRole: 'viewer',
      destructive: false,
      scope: 'read',
    },
    {
      name: 'run_sql',
      description: 'Read-only SELECT.',
      minimumRole: 'editor',
      destructive: false,
      scope: 'read',
    },
    {
      name: 'delete_widget',
      description: 'Delete a widget.',
      minimumRole: 'editor',
      destructive: true,
      scope: 'delete',
    },
  ],
  defaultAllowed: ['whoami', 'run_sql'],
};

function handlers({
  role = 'admin' as 'admin' | 'viewer',
  tokens = [] as unknown[],
  everyone = false,
} = {}) {
  server.use(
    http.get(ME, () => HttpResponse.json({ data: makeMembership(role) })),
    http.get(CONFIG, () =>
      HttpResponse.json({
        data: {
          url: ENDPOINT,
          organization: { ulid: '01J0000000000000000000ORG1', name: 'Acme BI' },
          transport: 'http',
          everyone,
        },
      }),
    ),
    http.get(CATALOG, () => HttpResponse.json({ data: CATALOG_BODY })),
    http.get(TOKENS, () => HttpResponse.json({ data: tokens })),
  );
}

const token = (over: Record<string, unknown> = {}) => ({
  id: 1,
  name: 'Claude Code',
  tokenPrefix: 'mdmcp_abc12345',
  allowedTools: null,
  scopes: null,
  lastUsedAt: null,
  expiresAt: null,
  revokedAt: null,
  createdAt: '2026-08-17T10:00:00Z',
  createdBy: 'Ana',
  mine: true,
  ...over,
});

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('McpPanel', () => {
  it('does not exist for a non-admin — not even as a disabled section', async () => {
    handlers({ role: 'viewer' });
    const { container } = renderWithProviders(<McpPanel />);

    // Give the role query time to land before asserting the absence.
    await waitFor(() => expect(container.querySelector('section')).toBeNull());
    expect(screen.queryByText('MCP: programas de IA')).not.toBeInTheDocument();
  });

  it('shows the address and a command that need no secret', async () => {
    handlers();
    renderWithProviders(<McpPanel />);

    expect(await screen.findByDisplayValue(ENDPOINT)).toBeInTheDocument();

    expect(screen.getByLabelText('No Claude Code')).toHaveValue(
      `claude mcp add --transport http mad-dash ${ENDPOINT}`,
    );
  });

  it('names the organization that a program would work in', async () => {
    handlers();
    renderWithProviders(<McpPanel />);

    expect(await screen.findByText(/Acme BI/)).toBeInTheDocument();
  });

  it('lists a token by its prefix and never a secret', async () => {
    handlers({ tokens: [token({ lastUsedAt: '2026-08-17T12:00:00Z' })] });
    const { container } = renderWithProviders(<McpPanel />);

    expect(await screen.findByText('Claude Code')).toBeInTheDocument();
    expect(screen.getByText('mdmcp_abc12345…')).toBeInTheDocument();
    // The full 64-hex secret shape must never appear anywhere on screen.
    expect(container.textContent).not.toMatch(/mdmcp_[0-9a-f]{64}/);
  });

  it('reveals the secret exactly once, then drops it on close', async () => {
    handlers();
    const secret = 'mdmcp_'.concat('a'.repeat(64));
    server.use(
      http.post(TOKENS, () =>
        HttpResponse.json({ data: { ...token(), token: secret } }, { status: 201 }),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<McpPanel />);

    await user.click(await screen.findByRole('button', { name: /Novo token/ }));
    await user.type(await screen.findByLabelText('Nome'), 'Claude Code{Enter}');

    expect(await screen.findByDisplayValue(secret)).toBeInTheDocument();
    expect(screen.getByText(/único momento/)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Copiei/ }));
    expect(screen.queryByDisplayValue(secret)).not.toBeInTheDocument();
  });

  it('starts the allowlist at the safe set, with destructive tools unticked', async () => {
    handlers();
    const user = userEvent.setup();
    renderWithProviders(<McpPanel />);

    await user.click(await screen.findByRole('button', { name: /Novo token/ }));

    expect(await screen.findByLabelText('whoami')).toBeChecked();
    expect(screen.getByLabelText('run_sql')).toBeChecked();
    // The whole point of the guard: a delete tool is opt-in, never default.
    expect(screen.getByLabelText('delete_widget')).not.toBeChecked();
  });

  it('sends only the ticked tools when minting', async () => {
    handlers();
    let sent: unknown = null;
    server.use(
      http.post(TOKENS, async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json({ data: { ...token(), token: 'mdmcp_x' } }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<McpPanel />);

    await user.click(await screen.findByRole('button', { name: /Novo token/ }));
    await user.type(await screen.findByLabelText('Nome'), 'Read only');
    await user.click(screen.getByLabelText('run_sql')); // untick it
    await user.click(screen.getByRole('button', { name: 'Criar token' }));

    await waitFor(() => expect(sent).not.toBeNull());
    expect((sent as { allowedTools: string[] }).allowedTools).toEqual(['whoami']);
  });

  it('confirms before revoking', async () => {
    handlers({ tokens: [token()] });
    let revoked = false;
    server.use(
      http.delete('*/api/v1/mcp/tokens/1', () => {
        revoked = true;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<McpPanel />);

    await user.click(await screen.findByRole('button', { name: 'Revogar Claude Code' }));
    expect(await screen.findByText('Revogar este token?')).toBeInTheDocument();
    expect(revoked).toBe(false);

    await user.click(screen.getByRole('button', { name: 'Revogar' }));
    await waitFor(() => expect(revoked).toBe(true));
  });

  it('lets an administrator open the connection of programs to everybody', async () => {
    handlers();
    let sent: unknown;
    server.use(
      http.put(CONFIG, async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json({
          data: { url: ENDPOINT, organization: null, transport: 'http', everyone: true },
        });
      }),
    );
    renderWithProviders(<McpPanel />);

    const everyone = await screen.findByRole('switch', { name: 'Todos podem conectar programas' });
    expect(everyone).not.toBeChecked();
    await userEvent.click(everyone);
    await waitFor(() => expect(everyone).toBeChecked());
    expect(sent).toEqual({ everyone: true });
  });

  it('says what a connected program may do, and that it can be disconnected', async () => {
    handlers({ tokens: [token({ name: 'Claude', scopes: ['read', 'share'] })] });
    renderWithProviders(<McpPanel />);

    expect(await screen.findByText('lê · publica e envia')).toBeInTheDocument();
    expect(screen.getByText('Conectado por Ana')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Revogar Claude' }));
    expect(await screen.findByText('Desconectar este programa?')).toBeInTheDocument();
  });
});

describe('MyProgramsPanel', () => {
  it('is not there for who may not connect a program', async () => {
    handlers({ role: 'viewer' });
    const { container } = renderWithProviders(<MyProgramsPanel />);
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(container).toBeEmptyDOMElement();
  });

  it('shows only the ones of the person', async () => {
    handlers({
      role: 'viewer',
      everyone: true,
      tokens: [
        token({ id: 1, name: 'Meu', scopes: ['read'] }),
        token({ id: 2, name: 'Alheio', scopes: ['read'], mine: false }),
      ],
    });
    renderWithProviders(<MyProgramsPanel />);
    expect(await screen.findByText('Meu')).toBeInTheDocument();
    expect(screen.queryByText('Alheio')).not.toBeInTheDocument();
  });
});
