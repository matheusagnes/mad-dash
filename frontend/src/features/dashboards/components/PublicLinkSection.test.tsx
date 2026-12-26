// The public-link section of the share modal, across its three states:
// nothing yet (and the publish gate), a live link (URL + copy + the warning
// that justifies the whole confirm flow), and revocation.
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { DASH_ULID } from '../__tests__/fixtures';
import { renderWithProviders } from '../__tests__/test-utils';
import { PublicLinkSection } from './PublicLinkSection';

const server = setupTestServer();

const TOKEN = 'f'.repeat(64);
const link = {
  token: TOKEN,
  url: `https://studio.example/p/${TOKEN}`,
  enabled: true,
  ai: false,
  createdAt: '2026-08-10T12:00:00Z',
  revokedAt: null,
};

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const noLink = () =>
  http.get('*/api/v1/dashboards/:ulid/public-link', () => HttpResponse.json({ data: null }));

describe('PublicLinkSection', () => {
  it('offers creation for a published dashboard and shows the URL it gets back', async () => {
    let created = 0;
    server.use(
      noLink(),
      http.post('*/api/v1/dashboards/:ulid/public-link', ({ params }) => {
        expect(params.ulid).toBe(DASH_ULID);
        created += 1;
        return HttpResponse.json({ data: link }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} published />);

    const createButton = await screen.findByRole('button', { name: 'Criar link público' });
    expect(createButton).toBeEnabled();
    expect(screen.queryByText('Publique o dashboard primeiro.')).not.toBeInTheDocument();

    await user.click(createButton);

    // The mutation SEEDS the cache, so the URL appears without a refetch.
    const urlField = await screen.findByLabelText('URL pública');
    expect(urlField).toHaveValue(link.url);
    expect(created).toBe(1);

    // The warning is not optional chrome — it is what the user is agreeing to.
    expect(
      screen.getByText('Qualquer pessoa com o link vê a versão publicada.'),
    ).toBeInTheDocument();
  });

  it('keeps the assistant off by default and posts ai when the switch is flipped', async () => {
    const bodies: Array<{ ai?: boolean }> = [];
    server.use(
      http.get('*/api/v1/dashboards/:ulid/public-link', () => HttpResponse.json({ data: link })),
      http.post('*/api/v1/dashboards/:ulid/public-link', async ({ request }) => {
        const body = (await request.json()) as { ai?: boolean };
        bodies.push(body);
        // The endpoint keeps the token and only updates the flag.
        return HttpResponse.json({ data: { ...link, ai: body.ai === true } });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} published />);

    const aiSwitch = await screen.findByRole('switch', {
      name: 'Assistente de IA no link público',
    });
    expect(aiSwitch).toHaveAttribute('aria-checked', 'false');

    await user.click(aiSwitch);

    await waitFor(() => expect(bodies).toEqual([{ ai: true }]));
    // The switch reflects what the server answered, not the optimistic click.
    await waitFor(() => expect(aiSwitch).toHaveAttribute('aria-checked', 'true'));
    // Turning it on is a spend decision on a URL strangers can reach.
    expect(
      screen.getByText(
        'Qualquer pessoa com o link pode perguntar — e cada pergunta é paga com a chave de IA da organização.',
      ),
    ).toBeInTheDocument();
  });

  it('reflects an assistant already enabled on the server', async () => {
    server.use(
      http.get('*/api/v1/dashboards/:ulid/public-link', () =>
        HttpResponse.json({ data: { ...link, ai: true } }),
      ),
    );

    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} published />);

    expect(
      await screen.findByRole('switch', { name: 'Assistente de IA no link público' }),
    ).toHaveAttribute('aria-checked', 'true');
  });

  it('carries the assistant choice into the creation request', async () => {
    let created: { ai?: boolean } | null = null;
    server.use(
      noLink(),
      http.post('*/api/v1/dashboards/:ulid/public-link', async ({ request }) => {
        created = (await request.json()) as { ai?: boolean };
        return HttpResponse.json({ data: { ...link, ai: true } }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} published />);

    await user.click(
      await screen.findByRole('switch', { name: 'Assistente de IA no link público' }),
    );
    await user.click(screen.getByRole('button', { name: 'Criar link público' }));

    await waitFor(() => expect(created).toEqual({ ai: true, downloads: true }));
  });

  it('lets visitors download, and turns it off without another URL', async () => {
    const bodies: unknown[] = [];
    server.use(
      http.get('*/api/v1/dashboards/:ulid/public-link', () =>
        HttpResponse.json({ data: { ...link, downloads: true } }),
      ),
      http.post('*/api/v1/dashboards/:ulid/public-link', async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ data: { ...link, downloads: false } });
      }),
    );
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} published />);
    const downloads = await screen.findByRole('switch', { name: 'Visitantes podem baixar' });
    expect(downloads).toBeChecked();
    await userEvent.click(downloads);
    await waitFor(() => expect(downloads).not.toBeChecked());
    expect(bodies).toEqual([{ downloads: false }]);
  });

  it('does not let somebody share a download that they do not have', async () => {
    server.use(
      noLink(),
      http.get('*/api/v1/auth/me', () =>
        HttpResponse.json({
          data: { user: {}, organizations: [{ role: 'editor', current: true, downloads: false }] },
        }),
      ),
    );
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} published />);
    const downloads = await screen.findByRole('switch', { name: 'Visitantes podem baixar' });
    await waitFor(() => expect(downloads).toBeDisabled());
    expect(downloads).not.toBeChecked();
  });

  it('blocks creation until the dashboard is published', async () => {
    server.use(
      noLink(),
      http.post('*/api/v1/dashboards/:ulid/public-link', () => {
        throw new Error('the section must not call POST for an unpublished dashboard');
      }),
    );

    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} published={false} />);

    expect(await screen.findByRole('button', { name: 'Criar link público' })).toBeDisabled();
    expect(screen.getByText('Publique o dashboard primeiro.')).toBeInTheDocument();
  });

  it('copies the URL to the clipboard', async () => {
    server.use(
      http.get('*/api/v1/dashboards/:ulid/public-link', () => HttpResponse.json({ data: link })),
    );

    const user = userEvent.setup();
    // AFTER setup(): user-event installs its own clipboard stub on setup, so
    // an earlier definition would be the one that gets replaced.
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });

    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} published />);

    await user.click(await screen.findByRole('button', { name: 'Copiar' }));

    await waitFor(() => expect(writeText).toHaveBeenCalledWith(link.url));
    expect(await screen.findByRole('button', { name: 'Copiado' })).toBeInTheDocument();
  });

  it('revokes only after the destructive confirm, and falls back to the create state', async () => {
    let revoked = 0;
    server.use(
      http.get('*/api/v1/dashboards/:ulid/public-link', () => HttpResponse.json({ data: link })),
      http.delete('*/api/v1/dashboards/:ulid/public-link', () => {
        revoked += 1;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} published />);

    await user.click(await screen.findByRole('button', { name: 'Revogar' }));

    // The dialog explains that the address dies and a new one differs.
    expect(await screen.findByText('Revogar o link público?')).toBeInTheDocument();
    expect(revoked).toBe(0); // opening the confirm revokes nothing

    await user.click(screen.getByRole('button', { name: 'Revogar' }));

    await waitFor(() => expect(revoked).toBe(1));
    expect(await screen.findByRole('button', { name: 'Criar link público' })).toBeInTheDocument();
    expect(screen.queryByLabelText('URL pública')).not.toBeInTheDocument();
  });
});
