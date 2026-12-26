import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import type { LlmKeySummary } from '../api';
import { AiSettings } from '../components/AiSettings';
import { renderWithProviders } from './test-utils';

// The dialog now carries an admin-only organization-key section, so every case
// resolves the caller's role. A plain member is the default: the org section
// stays hidden and never fires its request.
const server = setupTestServer(membershipHandler('viewer'));

const ENTRIES: LlmKeySummary[] = [
  { provider: 'openrouter', hasKey: true, keySuffix: '9f2c', defaultModel: 'minimax/minimax-m2' },
  { provider: 'minimax', hasKey: false, keySuffix: '', defaultModel: null },
];

const ORG_ENTRIES = [
  {
    provider: 'openrouter',
    hasKey: true,
    keySuffix: '77aa',
    defaultModel: 'minimax/minimax-m2',
    updatedAt: '2026-08-01T10:00:00Z',
  },
  { provider: 'minimax', hasKey: false, keySuffix: '', defaultModel: null, updatedAt: null },
];

const ORG_META = {
  usage: {
    period: '2026-08',
    embedAssistant: { used: 120, limit: 1000, remaining: 880 },
    digest: { used: 4 },
  },
  embedAssistantEnabled: true,
};

/** GET /auth/me — the only endpoint that reports the caller's role. */
function membershipHandler(role: 'admin' | 'viewer' = 'admin') {
  return http.get('*/api/v1/auth/me', () =>
    HttpResponse.json({
      data: {
        user: { ulid: '01J0000000000000000000USR1', name: 'Ana', email: 'ana@example.com' },
        organizations: [
          {
            ulid: '01J0000000000000000000ORG1',
            name: 'Acme BI',
            slug: 'acme-bi',
            role,
            current: true,
          },
        ],
      },
    }),
  );
}

function orgHandler(meta: unknown = ORG_META, entries: unknown[] = ORG_ENTRIES) {
  return http.get('*/api/v1/ai/org-keys', () => HttpResponse.json({ data: entries, meta }));
}

function baseHandlers(entries: LlmKeySummary[] = ENTRIES) {
  server.use(
    http.get('*/api/v1/me/llm-keys', () => HttpResponse.json({ data: entries })),
    http.get('*/api/v1/me/llm-keys/openrouter/models', () =>
      HttpResponse.json({
        data: [
          { id: 'minimax/minimax-m2', label: 'MiniMax M2' },
          { id: 'anthropic/claude', label: 'Claude' },
        ],
      }),
    ),
  );
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('AiSettings', () => {
  it('renders one row per provider with the masked key state', async () => {
    baseHandlers();
    renderWithProviders(<AiSettings open onOpenChange={() => {}} />);

    expect(await screen.findByText('Chave configurada (…9f2c)')).toBeInTheDocument();
    expect(screen.getByText('Sem chave')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'OpenRouter' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'MiniMax' })).toBeInTheDocument();
  });

  it('keeps the model picker locked until a key is saved', async () => {
    baseHandlers();
    renderWithProviders(<AiSettings open onOpenChange={() => {}} />);
    expect(await screen.findByText('Salve uma chave para escolher o modelo.')).toBeInTheDocument();
  });

  it('lists the catalog for a provider that has a key', async () => {
    baseHandlers();
    renderWithProviders(<AiSettings open onOpenChange={() => {}} />);
    expect(await screen.findByText('Claude')).toBeInTheDocument();
    expect(screen.getByText('Atual: minimax/minimax-m2')).toBeInTheDocument();
  });

  it('PUTs the key write-only and never renders it back', async () => {
    baseHandlers();
    const body = vi.fn();
    server.use(
      http.put('*/api/v1/me/llm-keys/minimax', async ({ request }) => {
        body(await request.json());
        return HttpResponse.json({
          data: { provider: 'minimax', hasKey: true, keySuffix: 'abcd', defaultModel: null },
        });
      }),
    );
    renderWithProviders(<AiSettings open onOpenChange={() => {}} />);

    // Two rows, two "Chave de API" fields — MiniMax is the second.
    const inputs = await screen.findAllByLabelText<HTMLInputElement>('Chave de API');
    const input = inputs[1];
    await userEvent.type(input, 'sk-secret-abcd');
    // The field is a password input — the value never leaves the DOM as text.
    expect(input.type).toBe('password');

    const saveButtons = screen.getAllByRole('button', { name: 'Salvar' });
    await userEvent.click(saveButtons[1]);

    await waitFor(() => expect(body).toHaveBeenCalledWith({ key: 'sk-secret-abcd' }));
    expect(screen.queryByText('sk-secret-abcd')).not.toBeInTheDocument();
  });

  it('hides the organization key from a member', async () => {
    baseHandlers();
    server.use(
      http.get('*/api/v1/ai/org-keys', () => {
        throw new Error('a member must never ask for the organization key');
      }),
    );
    renderWithProviders(<AiSettings open onOpenChange={() => {}} />);

    // Wait for the personal section, then assert the org one is absent.
    expect(await screen.findByText('Chave configurada (…9f2c)')).toBeInTheDocument();
    expect(screen.queryByText('Chave da organização')).not.toBeInTheDocument();
  });

  it('shows the organization key to an admin, with the month usage and the cost boundary', async () => {
    baseHandlers();
    server.use(membershipHandler('admin'), orgHandler());
    renderWithProviders(<AiSettings open onOpenChange={() => {}} />);

    expect(await screen.findByText('Chave da organização')).toBeInTheDocument();
    expect(
      screen.getByText(
        'Esta chave paga o assistente embutido (embeds e links públicos) e os resumos com IA agendados. A chave pessoal acima é usada só no chat do estúdio.',
      ),
    ).toBeInTheDocument();
    expect(await screen.findByText('120 de 1.000 perguntas usadas neste mês')).toBeInTheDocument();
    expect(screen.getByText('4 resumos com IA enviados neste mês')).toBeInTheDocument();
    expect(screen.getByText('Uso em 2026-08')).toBeInTheDocument();
    expect(screen.getByText('Chave configurada (…77aa)')).toBeInTheDocument();
  });

  it('renders the uncapped usage line when the install has no limit', async () => {
    baseHandlers();
    server.use(
      membershipHandler('admin'),
      orgHandler({
        usage: {
          period: '2026-08',
          embedAssistant: { used: 31, limit: 0, remaining: -1 },
          digest: { used: 0 },
        },
        embedAssistantEnabled: true,
      }),
    );
    renderWithProviders(<AiSettings open onOpenChange={() => {}} />);

    expect(await screen.findByText('31 perguntas usadas neste mês · sem limite')).toBeInTheDocument();
  });

  it('PUTs the organization key write-only', async () => {
    baseHandlers();
    const body = vi.fn();
    server.use(
      membershipHandler('admin'),
      orgHandler(),
      http.put('*/api/v1/ai/org-keys/minimax', async ({ request }) => {
        body(await request.json());
        return HttpResponse.json({ data: ORG_ENTRIES });
      }),
    );
    renderWithProviders(<AiSettings open onOpenChange={() => {}} />);

    const inputs = await screen.findAllByLabelText<HTMLInputElement>(
      'Chave de API da organização',
    );
    // Two providers, MiniMax is the second.
    const input = inputs[1];
    expect(input.type).toBe('password');
    await userEvent.type(input, 'sk-org-secret');

    // The org section's save buttons come after the personal ones.
    const saveButtons = screen.getAllByRole('button', { name: 'Salvar' });
    await userEvent.click(saveButtons[saveButtons.length - 1]);

    await waitFor(() => expect(body).toHaveBeenCalledWith({ key: 'sk-org-secret' }));
    expect(screen.queryByText('sk-org-secret')).not.toBeInTheDocument();
  });

  it('surfaces an organization-key outage with a retry', async () => {
    baseHandlers();
    server.use(
      membershipHandler('admin'),
      http.get('*/api/v1/ai/org-keys', () =>
        HttpResponse.json(
          { error: { code: 'http.unexpected', message: 'boom' } },
          { status: 500 },
        ),
      ),
    );
    renderWithProviders(<AiSettings open onOpenChange={() => {}} />);

    expect(
      await screen.findByText('Não foi possível carregar a chave da organização.'),
    ).toBeInTheDocument();
  });

  it('surfaces a catalog outage with a retry', async () => {
    server.use(
      http.get('*/api/v1/me/llm-keys', () => HttpResponse.json({ data: ENTRIES })),
      http.get('*/api/v1/me/llm-keys/openrouter/models', () =>
        HttpResponse.json(
          { error: { code: 'ai.catalog_unavailable', message: 'upstream down' } },
          { status: 502 },
        ),
      ),
    );
    renderWithProviders(<AiSettings open onOpenChange={() => {}} />);

    expect(
      await screen.findByText('Não foi possível carregar o catálogo de modelos.'),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Tentar novamente' })).toBeInTheDocument();
  });
});
