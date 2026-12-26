import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setTokenGetter } from '@/lib/http';
import { setupTestServer } from '@/test/msw';
import { DASH_ULID, filterDef, makeDashboard } from '../__tests__/fixtures';
import { renderWithProviders } from '../__tests__/test-utils';
import type { EmbedTokenPayload } from '../types';
import { EmbedModal } from './EmbedModal';

const server = setupTestServer();

// Simulate an authenticated session: the PAT lives in the Authorization
// header and must NEVER leak into the generated snippet.
const PAT = 'pat-secret-token-abc';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
  setTokenGetter(() => PAT);
});

afterAll(() => {
  setTokenGetter(() => null);
});

const dashboard = makeDashboard({
  publishedAt: '2026-08-10T12:00:00Z',
  publishedVersion: 2,
  filters: [filterDef('country'), filterDef('status')],
});

const activeTokens = [
  {
    jti: 'abc123def456ghi',
    subject: 'cliente-42',
    expiresAt: '2026-09-01T00:00:00Z',
    createdAt: '2026-08-10T12:00:00Z',
    lastUsedAt: null,
  },
];

describe('EmbedModal', () => {
  it('mints a token with ttl/locked params/allowed keys and renders a safe snippet', async () => {
    let tokenBody: EmbedTokenPayload | null = null;
    server.use(
      http.get('*/api/v1/embed-tokens', ({ request }) => {
        expect(new URL(request.url).searchParams.get('dash')).toBe(DASH_ULID);
        return HttpResponse.json({ data: activeTokens });
      }),
      http.post('*/api/v1/dashboards/:ulid/embed-token', async ({ request, params }) => {
        expect(params.ulid).toBe(DASH_ULID);
        tokenBody = (await request.json()) as EmbedTokenPayload;
        return HttpResponse.json({ data: { token: 'emb-tok-123', expiresIn: 86400 } });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<EmbedModal open onOpenChange={vi.fn()} dashboard={dashboard} />);

    // active token list (with revoke affordance)
    expect(await screen.findByText(/abc123def4/)).toBeInTheDocument();
    expect(screen.getByText('cliente-42')).toBeInTheDocument();

    // ttl + subject + one locked param + one allowed key + latest
    await user.selectOptions(screen.getByLabelText('Validade do token'), '86400');
    await user.click(screen.getByRole('button', { name: 'Adicionar parâmetro' }));
    await user.type(screen.getByLabelText('Chave do parâmetro 1'), 'country');
    await user.type(screen.getByLabelText('Valor do parâmetro 1'), 'BR');
    await user.click(screen.getByRole('checkbox', { name: 'status' }));
    await user.click(
      screen.getByRole('checkbox', { name: 'Seguir sempre a última versão publicada' }),
    );

    await user.click(screen.getByRole('button', { name: 'Gerar token' }));

    await waitFor(() =>
      expect(tokenBody).toEqual({
        ttl: 86400,
        params: { country: 'BR' },
        allow: ['status'],
        latest: true,
        downloads: true,
      }),
    );

    const snippetBox = await screen.findByLabelText('Snippet para o site hospedeiro');
    const snippet = (snippetBox as HTMLTextAreaElement).value;
    // real dashboard ulid + the minted embed token…
    expect(snippet).toContain(DASH_ULID);
    expect(snippet).toContain('emb-tok-123');
    expect(snippet).toContain('/embed.js');
    expect(snippet).toContain('<mad-dash');
    // …and NEVER the session PAT.
    expect(snippet).not.toContain(PAT);
  });

  it('leaves the embedded assistant off by default and mints ai:true once toggled', async () => {
    let tokenBody: EmbedTokenPayload | null = null;
    server.use(
      http.get('*/api/v1/embed-tokens', () => HttpResponse.json({ data: activeTokens })),
      http.post('*/api/v1/dashboards/:ulid/embed-token', async ({ request }) => {
        tokenBody = (await request.json()) as EmbedTokenPayload;
        return HttpResponse.json({ data: { token: 'emb-tok-ai', expiresIn: 3600 } });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<EmbedModal open onOpenChange={vi.fn()} dashboard={dashboard} />);

    const aiSwitch = await screen.findByRole('switch', { name: 'Assistente de IA no embed' });
    // Off by default: enabling it spends the ORGANIZATION's AI key.
    expect(aiSwitch).toHaveAttribute('aria-checked', 'false');
    // The cost boundary is spelled out next to the switch, not hidden.
    expect(
      screen.getByText(
        'O assistente responde apenas leitura, preso aos filtros travados deste token, e cada resposta é paga com a chave de IA da organização.',
      ),
    ).toBeInTheDocument();

    await user.click(aiSwitch);
    await user.click(screen.getByRole('button', { name: 'Gerar token' }));

    await waitFor(() => expect(tokenBody).toEqual({ ttl: 3600, ai: true, downloads: true }));
  });

  it('revokes an active token', async () => {
    let revokedJti: string | null = null;
    server.use(
      http.get('*/api/v1/embed-tokens', () => HttpResponse.json({ data: activeTokens })),
      http.delete('*/api/v1/embed-tokens/:jti', ({ params }) => {
        revokedJti = params.jti as string;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<EmbedModal open onOpenChange={vi.fn()} dashboard={dashboard} />);

    await user.click(await screen.findByRole('button', { name: 'Revogar token abc123def456ghi' }));
    await waitFor(() => expect(revokedJti).toBe('abc123def456ghi'));
  });
});
