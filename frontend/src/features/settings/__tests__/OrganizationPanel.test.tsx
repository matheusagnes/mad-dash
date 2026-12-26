/**
 * Settings › Organization: the searchable time-zone picker — searching a
 * ~400-entry catalog, picking a zone, clearing it back to "no conversion",
 * and the exact PATCH body each of those sends — plus the PUBLISHING language,
 * which is what a public link and an embedded iframe speak.
 */
import { fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { OrganizationPanel } from '../components/OrganizationPanel';
import { makeMembership, makeOrganization, renderWithProviders } from './test-utils';

const server = setupTestServer();

const ME = '*/api/v1/auth/me';
const CURRENT = '*/api/v1/organizations/current';
const TIMEZONES = '*/api/v1/organizations/timezones';

/** Common zones first, exactly like the server orders them. */
const ZONES = [
  'America/Sao_Paulo',
  'America/Manaus',
  'America/Fortaleza',
  'UTC',
  'America/New_York',
  'Europe/Lisbon',
  'Europe/Paris',
  'Asia/Tokyo',
];

function baseHandlers({
  role = 'admin' as 'admin' | 'viewer',
  timezone = 'America/Sao_Paulo' as string | null,
  locale = null as string | null,
} = {}) {
  server.use(
    http.get(ME, () => HttpResponse.json({ data: makeMembership(role) })),
    http.get('*/api/v1/governance/home', () =>
      HttpResponse.json({ data: { pinned: [], favorites: [], recents: [], dashboard: 'begin' } }),
    ),
    http.get('*/api/v1/dashboards', () =>
      HttpResponse.json({
        data: [
          { ulid: 'begin', name: 'Resumo', publishedAt: '2026-01-01' },
          { ulid: 'draft', name: 'Rascunho', publishedAt: null },
        ],
        meta: { total: 2 },
      }),
    ),
    http.get(TIMEZONES, () => HttpResponse.json({ data: ZONES })),
    http.get(CURRENT, () => HttpResponse.json({ data: makeOrganization({ timezone, locale }) })),
  );
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('OrganizationPanel', () => {
  it('shows the current zone and explains what setting one does', async () => {
    baseHandlers();
    renderWithProviders(<OrganizationPanel />);

    expect(await screen.findByText('America/Sao_Paulo')).toBeInTheDocument();
    expect(
      screen.getByText(
        'Os agrupamentos por data — dia, semana e mês nos gráficos — são calculados neste fuso horário.',
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByText('Isto pressupõe que os bancos conectados guardam as datas em UTC.'),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        'Fontes de dados SQLite não suportam conversão de fuso horário e ignoram esta configuração.',
      ),
    ).toBeInTheDocument();
  });

  it('reports "no conversion" when no zone is set', async () => {
    baseHandlers({ timezone: null });
    renderWithProviders(<OrganizationPanel />);

    expect(await screen.findByText('Não definido — sem conversão.')).toBeInTheDocument();
  });

  it('narrows the catalog as you type and reports a search with no hits', async () => {
    baseHandlers();
    renderWithProviders(<OrganizationPanel />);
    const user = userEvent.setup();

    const search = await screen.findByPlaceholderText('Buscar um fuso horário…');
    expect(screen.getByText('Europe/Paris')).toBeInTheDocument();

    // Underscores and slashes are searchable as spaces: "new york" finds it.
    await user.type(search, 'new york');
    await waitFor(() => expect(screen.queryByText('Europe/Paris')).not.toBeInTheDocument());
    expect(screen.getByText('America/New_York')).toBeInTheDocument();

    await user.clear(search);
    await user.type(search, 'atlantida');
    expect(await screen.findByText('Nenhum fuso horário corresponde à busca.')).toBeInTheDocument();
  });

  it('PATCHes the chosen zone', async () => {
    baseHandlers();
    const body = vi.fn();
    server.use(
      http.patch(CURRENT, async ({ request }) => {
        body(await request.json());
        return HttpResponse.json({ data: makeOrganization({ timezone: 'Europe/Lisbon' }) });
      }),
    );

    renderWithProviders(<OrganizationPanel />);
    const user = userEvent.setup();

    await user.type(await screen.findByPlaceholderText('Buscar um fuso horário…'), 'lisbon');
    await user.click(await screen.findByText('Europe/Lisbon'));

    await waitFor(() => expect(body).toHaveBeenCalledWith({ timezone: 'Europe/Lisbon' }));
    // The mutation writes the response into the cache — the current-value line
    // follows (the picker also lists the zone, hence the role-scoped lookup).
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Europe/Lisbon'));
  });

  it('PATCHes null when the zone is cleared', async () => {
    baseHandlers();
    const body = vi.fn();
    server.use(
      http.patch(CURRENT, async ({ request }) => {
        body(await request.json());
        return HttpResponse.json({ data: makeOrganization({ timezone: null }) });
      }),
    );

    renderWithProviders(<OrganizationPanel />);
    const user = userEvent.setup();

    await user.click(await screen.findByText('Sem fuso horário (sem conversão)'));

    await waitFor(() => expect(body).toHaveBeenCalledWith({ timezone: null }));
    expect(await screen.findByText('Não definido — sem conversão.')).toBeInTheDocument();
  });

  it('hides the picker from a non-admin', async () => {
    baseHandlers({ role: 'viewer' });
    renderWithProviders(<OrganizationPanel />);

    expect(
      await screen.findByText(
        'Apenas administradores podem alterar o fuso horário da organização.',
      ),
    ).toBeInTheDocument();
    expect(screen.queryByPlaceholderText('Buscar um fuso horário…')).not.toBeInTheDocument();
  });

  it('surfaces a refused save', async () => {
    baseHandlers();
    server.use(
      http.patch(CURRENT, () =>
        HttpResponse.json(
          { error: { code: 'auth.forbidden', message: 'Forbidden' } },
          { status: 403 },
        ),
      ),
    );

    renderWithProviders(<OrganizationPanel />);
    const user = userEvent.setup();

    await user.click(await screen.findByText('Sem fuso horário (sem conversão)'));

    expect(await screen.findByRole('alert')).toBeInTheDocument();
  });
});

describe('OrganizationPanel — home page', () => {
  it('offers the published dashboards, and goes back to the usual home', async () => {
    baseHandlers();
    const sent: unknown[] = [];
    server.use(
      http.patch(CURRENT, async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({ data: makeOrganization({}) });
      }),
    );
    renderWithProviders(<OrganizationPanel />);
    const select = await screen.findByLabelText('Página inicial');
    expect(select).toHaveValue('begin');
    expect(screen.queryByRole('option', { name: 'Rascunho' })).not.toBeInTheDocument();
    await userEvent.selectOptions(select, 'A página inicial de sempre');
    await waitFor(() => expect(sent).toEqual([{ homeDashboardUlid: null }]));
  });
});

describe('OrganizationPanel — publishing language', () => {
  it('says a workspace that never chose one leaves it to the visitor', async () => {
    baseHandlers();
    renderWithProviders(<OrganizationPanel />);

    expect(
      await screen.findByText('Não definido — cada visitante lê no idioma do navegador dele.'),
    ).toBeInTheDocument();
    // …and is explicit that this is NOT the studio language.
    expect(
      screen.getByText('Não muda o estúdio: cada membro continua lendo no idioma que escolheu.'),
    ).toBeInTheDocument();
  });

  it('PATCHes the chosen language', async () => {
    baseHandlers();
    const body = vi.fn();
    server.use(
      http.patch(CURRENT, async ({ request }) => {
        body(await request.json());
        return HttpResponse.json({ data: makeOrganization({ locale: 'pt-BR' }) });
      }),
    );

    renderWithProviders(<OrganizationPanel />);
    const user = userEvent.setup();

    await user.click(await screen.findByRole('combobox', { name: 'Idioma de publicação' }));
    expect((await screen.findAllByRole('option')).map((one) => one.textContent)).toEqual([
      expect.any(String),
      'Português (Brasil)',
      'Inglês',
      'Espanhol',
      'Francês',
    ]);
    await user.click(screen.getByRole('option', { name: 'Português (Brasil)' }));

    await waitFor(() => expect(body).toHaveBeenCalledWith({ locale: 'pt-BR' }));
  });

  it("lets an admin clear it back to the visitor's browser", async () => {
    baseHandlers({ locale: 'pt-BR' });
    const body = vi.fn();
    server.use(
      http.patch(CURRENT, async ({ request }) => {
        body(await request.json());
        return HttpResponse.json({ data: makeOrganization({ locale: null }) });
      }),
    );

    renderWithProviders(<OrganizationPanel />);
    const user = userEvent.setup();

    await user.click(await screen.findByRole('combobox', { name: 'Idioma de publicação' }));
    await user.click(
      await screen.findByRole('option', {
        name: 'Sem idioma definido (usar o navegador do visitante)',
      }),
    );

    await waitFor(() => expect(body).toHaveBeenCalledWith({ locale: null }));
  });

  it('hides the picker from a non-admin', async () => {
    baseHandlers({ role: 'viewer' });
    renderWithProviders(<OrganizationPanel />);

    expect(
      await screen.findByText('Apenas administradores podem alterar o idioma de publicação.'),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('combobox', { name: 'Idioma de publicação' }),
    ).not.toBeInTheDocument();
  });
});

describe('the colors of the charts', () => {
  it('saves the brand in its order and says which color is hard to see', async () => {
    baseHandlers();
    const sent = vi.fn();
    server.use(
      http.patch(CURRENT, async ({ request }) => {
        const body = (await request.json()) as { palette: string[] | null };
        sent(body);
        return HttpResponse.json({
          data: { ...makeOrganization(), ...(body.palette ? { palette: body.palette } : {}) },
        });
      }),
    );
    renderWithProviders(<OrganizationPanel />);
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Adicionar cor' }));
    fireEvent.change(screen.getByLabelText('Cor 1'), { target: { value: '#ffff00' } });
    expect(screen.getByLabelText('Cor 1')).toHaveAccessibleDescription(
      'Difícil de ver no modo claro.',
    );
    await user.click(screen.getByRole('button', { name: 'Salvar cores' }));
    await waitFor(() => expect(sent).toHaveBeenLastCalledWith({ palette: ['#ffff00'] }));
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Salvar cores' })).toBeDisabled(),
    );

    await user.click(screen.getByRole('button', { name: 'Remover Cor 1' }));
    await user.click(screen.getByRole('button', { name: 'Salvar cores' }));
    await waitFor(() => expect(sent).toHaveBeenLastCalledWith({ palette: null }));
  });

  it('is only to be read by who may not change it', async () => {
    baseHandlers({ role: 'viewer' });
    renderWithProviders(<OrganizationPanel />);
    expect(
      await screen.findByText('Apenas administradores podem alterar as cores.'),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Adicionar cor' })).not.toBeInTheDocument();
  });

  it('sends the formats together, without the ones left to the language', async () => {
    baseHandlers();
    const body = vi.fn();
    server.use(
      http.get(CURRENT, () =>
        HttpResponse.json({
          data: { ...makeOrganization(), formats: { firstWeekday: 0, dates: 'dmy' } },
        }),
      ),
      http.patch(CURRENT, async ({ request }) => {
        body(await request.json());
        return HttpResponse.json({ data: makeOrganization() });
      }),
    );
    renderWithProviders(<OrganizationPanel />);
    const user = userEvent.setup();

    const week = await screen.findByLabelText('A semana começa em');
    expect(week).toHaveDisplayValue('domingo');
    await user.selectOptions(screen.getByLabelText('Números'), '1.234,56');
    await waitFor(() =>
      expect(body).toHaveBeenLastCalledWith({
        formats: { firstWeekday: 0, dates: 'dmy', numbers: 'point' },
      }),
    );
    await waitFor(() => expect(week).toBeEnabled());
    await user.selectOptions(week, 'segunda-feira');
    await waitFor(() => expect(body.mock.lastCall?.[0].formats).not.toHaveProperty('firstWeekday'));
  });

  it('shows the formats to who may not change them', async () => {
    baseHandlers({ role: 'viewer' });
    renderWithProviders(<OrganizationPanel />);

    expect(await screen.findByLabelText('Datas')).toBeDisabled();
  });
});
