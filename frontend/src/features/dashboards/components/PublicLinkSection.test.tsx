// The public-link section of the share modal, across its three states:
// nothing yet (and the publish gate), a live link (URL + copy + the warning
// that justifies the whole confirm flow), and revocation.
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { DASH_ULID } from '../__tests__/fixtures';
import { renderWithProviders } from '../__tests__/test-utils';
import { PublicLinkSection } from './PublicLinkSection';

const server = setupTestServer();

const TOKEN = 'f'.repeat(64);
const link = {
  widget: null as string | null,
  hasPassword: false,
  lastDay: null as string | null,
  over: false,
  visits: 0,
  lastVisitedAt: null as string | null,
  downloads: true,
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

const CARD = '01j8cardcardcardcardcardca';
beforeEach(() => {
  server.use(
    http.get('*/api/v1/dashboards/:ulid/versions/2', () =>
      HttpResponse.json({
        data: {
          version: 2,
          snapshot: {
            layout: [{ widget: CARD, x: 0, y: 0, w: 6, h: 4 }],
            widgets: { [CARD]: { name: 'Vendas por mês' } },
          },
        },
      }),
    ),
  );
});

const noLink = () =>
  http.get('*/api/v1/dashboards/:ulid/public-links', () => HttpResponse.json({ data: [] }));
const linked = (...links: object[]) =>
  http.get('*/api/v1/dashboards/:ulid/public-links', () => HttpResponse.json({ data: links }));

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
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={2} />);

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
      linked(link),
      http.post('*/api/v1/dashboards/:ulid/public-link', async ({ request }) => {
        const body = (await request.json()) as { ai?: boolean };
        bodies.push(body);
        // The endpoint keeps the token and only updates the flag.
        return HttpResponse.json({ data: { ...link, ai: body.ai === true } });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={2} />);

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
    server.use(linked({ ...link, ai: true }));

    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={2} />);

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
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={2} />);

    await user.click(
      await screen.findByRole('switch', { name: 'Assistente de IA no link público' }),
    );
    await user.click(screen.getByRole('button', { name: 'Criar link público' }));

    await waitFor(() => expect(created).toEqual({ ai: true, downloads: true, goals: false }));
  });

  it('lets visitors download, and turns it off without another URL', async () => {
    const bodies: unknown[] = [];
    server.use(
      linked({ ...link, downloads: true }),
      http.post('*/api/v1/dashboards/:ulid/public-link', async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ data: { ...link, downloads: false } });
      }),
    );
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={2} />);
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
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={2} />);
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

    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={null} />);

    expect(await screen.findByRole('button', { name: 'Criar link público' })).toBeDisabled();
    expect(screen.getByText('Publique o dashboard primeiro.')).toBeInTheDocument();
  });

  it('copies the URL to the clipboard', async () => {
    server.use(linked(link));

    const user = userEvent.setup();
    // AFTER setup(): user-event installs its own clipboard stub on setup, so
    // an earlier definition would be the one that gets replaced.
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });

    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={2} />);

    await user.click(await screen.findByRole('button', { name: 'Copiar' }));

    await waitFor(() => expect(writeText).toHaveBeenCalledWith(link.url));
    expect(await screen.findByRole('button', { name: 'Copiado' })).toBeInTheDocument();
  });

  it('revokes only after the destructive confirm, and falls back to the create state', async () => {
    let revoked = 0;
    server.use(
      linked(link),
      http.delete('*/api/v1/dashboards/:ulid/public-link', () => {
        revoked += 1;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={2} />);

    await user.click(await screen.findByRole('button', { name: 'Revogar' }));

    // The dialog explains that the address dies and a new one differs.
    expect(await screen.findByText('Revogar o link público?')).toBeInTheDocument();
    expect(revoked).toBe(0); // opening the confirm revokes nothing

    await user.click(screen.getByRole('button', { name: 'Revogar' }));

    await waitFor(() => expect(revoked).toBe(1));
    expect(await screen.findByRole('button', { name: 'Criar link público' })).toBeInTheDocument();
    expect(screen.queryByLabelText('URL pública')).not.toBeInTheDocument();
  });

  it('makes a link of one card, with a password and a last day', async () => {
    const bodies: unknown[] = [];
    server.use(
      linked(link),
      http.post('*/api/v1/dashboards/:ulid/public-link', async ({ request }) => {
        bodies.push(await request.json());
        const made = { ...link, widget: CARD, url: 'https://studio.example/p/card' };
        return HttpResponse.json(
          { data: { ...made, hasPassword: true, lastDay: '2027-01-31' } },
          { status: 201 },
        );
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={2} />);

    const choice = await screen.findByLabelText('O que abre');
    expect(await within(choice).findByText('O dashboard inteiro (tem link)')).toBeInTheDocument();
    await user.selectOptions(choice, 'Vendas por mês');

    const create = screen.getByRole('button', { name: 'Criar link público' });
    await user.type(screen.getByLabelText('Senha'), 'curta');
    expect(create).toBeDisabled();
    expect(screen.getByRole('alert')).toHaveTextContent('Use pelo menos 6 caracteres.');
    await user.type(screen.getByLabelText('Senha'), ' nem tanto');
    fireEvent.change(screen.getByLabelText('Funciona até'), { target: { value: '2027-01-31' } });
    await user.click(create);

    expect(await screen.findByLabelText('URL pública')).toHaveValue(
      'https://studio.example/p/card',
    );
    expect(bodies).toEqual([
      {
        widget: CARD,
        ai: false,
        downloads: true,
        goals: false,
        password: 'curta nem tanto',
        lastDay: '2027-01-31',
      },
    ]);
    expect(screen.getByLabelText('Senha')).toHaveValue('');
    expect(screen.getByText('Quem tiver o link e a senha vê a versão publicada.')).toBeVisible();

    // The one of the whole dashboard is still there.
    await user.selectOptions(choice, 'O dashboard inteiro (tem link)');
    expect(screen.getByLabelText('URL pública')).toHaveValue(link.url);
  });

  it('takes the password away, and tells of visits and of a link that is over', async () => {
    const bodies: unknown[] = [];
    const locked = { ...link, hasPassword: true, visits: 3, lastVisitedAt: '2026-08-10T12:00:00Z' };
    server.use(
      linked({ ...locked, lastDay: '2026-08-11', over: true }),
      http.post('*/api/v1/dashboards/:ulid/public-link', async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ data: { ...locked, hasPassword: false } });
      }),
    );
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={2} />);
    expect(await screen.findByText(/^3 visitas · última em/)).toBeVisible();
    expect(screen.getByText(/O prazo deste link acabou/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Tirar a senha' }));
    expect(await screen.findByText(/Qualquer pessoa com o link/)).toBeVisible();
    expect(bodies).toEqual([{ password: null }]);
  });

  it('only lets a link that opens nothing be ended, without an address', async () => {
    let ended = '';
    server.use(
      linked({ ...link, widget: 'gone', closed: true, url: '', token: '' }),
      http.delete('*/api/v1/dashboards/:ulid/public-link', ({ request }) => {
        ended = new URL(request.url).search;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<PublicLinkSection dashboardUlid={DASH_ULID} version={2} />);
    await user.selectOptions(await screen.findByLabelText('O que abre'), 'gone');
    expect(screen.getByText(/Este link não abre nada agora/)).toBeVisible();
    expect(screen.queryByLabelText('URL pública')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Revogar' }));
    await user.click(await screen.findByRole('button', { name: 'Revogar' }));
    await waitFor(() => expect(ended).toBe('?widget=gone'));
  });
});
