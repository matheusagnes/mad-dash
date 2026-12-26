/**
 * The X-ray flow, mocked end to end: preview → "Gerar dashboard" → progress →
 * the editor; and, once there, the "generated automatically" banner with its
 * one-action discard.
 *
 * Also covers the two profile states that must never look like a broken page:
 * a profile that never arrives, and a table too wide to profile.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { membership } from '@/test/membership';
import { TableDetail } from '../components/TableDetail';
import { XrayBanner } from '../components/XrayBanner';
import { makePreview, makeProfile, renderWithProviders } from './test-utils';

const server = setupTestServer(
  http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership() })),
);

const PREVIEW = '*/api/v1/browse/tables/preview';
const PROFILE = '*/api/v1/browse/tables/profile';
const XRAY = '*/api/v1/browse/xray';
const RUN = '*/api/v1/browse/xray/:dashboard';
const MODELS = '*/api/v1/browse/models';

const navigate = vi.fn();

vi.mock('react-router', async () => {
  const actual = await vi.importActual<typeof import('react-router')>('react-router');
  return { ...actual, useNavigate: () => navigate };
});

const ADDRESS = { datasource: '01J0000000000000000000DS01', table: 'orders' };

function previewHandlers(profile = makeProfile()) {
  server.use(
    http.get(PREVIEW, () => {
      const { meta, ...data } = makePreview();
      return HttpResponse.json({ data, meta });
    }),
    http.get(PROFILE, () => {
      const { meta, ...data } = profile;
      return HttpResponse.json({ data, meta });
    }),
  );
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('TableDetail', () => {
  it('lets readers inspect actual rows without offering content creation', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: membership('viewer') })),
    );
    previewHandlers();
    renderWithProviders(<TableDetail address={ADDRESS} />);
    expect(await screen.findByText('Primeiras 2 linhas')).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Criar modelo' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Gerar dashboard/ })).not.toBeInTheDocument();
  });
  it('shows the rows, the row estimate and the column profile', async () => {
    previewHandlers();
    renderWithProviders(<TableDetail address={ADDRESS} />);

    expect(await screen.findByText('Primeiras 2 linhas')).toBeInTheDocument();
    expect(screen.getByText('paid')).toBeInTheDocument();
    expect(screen.getByText('~1.204 linhas')).toBeInTheDocument();

    // The profile is a second request and lands after the rows.
    expect(await screen.findByText('Perfil das colunas')).toBeInTheDocument();
    await screen.findByText('10%');
    expect(screen.getByText('3')).toBeInTheDocument();
  });

  it('degrades to "perfil indisponível" without hiding the rows', async () => {
    previewHandlers(makeProfile({ status: 'unavailable', columns: [] }));
    renderWithProviders(<TableDetail address={ADDRESS} />);

    expect(await screen.findByText('Perfil indisponível para esta tabela.')).toBeInTheDocument();
    expect(screen.getByText('paid')).toBeInTheDocument();
  });

  it('explains why a very wide table was skipped', async () => {
    previewHandlers(
      makeProfile({
        status: 'skipped_wide',
        columns: [],
        meta: { sampled: false, columnsCount: 180, skipOverColumns: 60 },
      }),
    );
    renderWithProviders(<TableDetail address={ADDRESS} />);

    expect(
      await screen.findByText('Tabela larga demais para perfilar (180 colunas; o limite é 60).'),
    ).toBeInTheDocument();
  });

  it('generates a dashboard and lands the user in its editor', async () => {
    previewHandlers();

    let sent: Record<string, unknown> = {};
    server.use(
      http.post(XRAY, async ({ request }) => {
        sent = (await request.json()) as Record<string, unknown>;

        return HttpResponse.json(
          {
            data: { ulid: '01J0000000000000000000DSH1' },
            meta: {
              xray: {
                dashboard: '01J0000000000000000000DSH1',
                dataset: '01J000000000000000000MDL1',
                datasetGenerated: true,
                sourceTable: 'orders',
                widgets: ['01J0000000000000000000WID1'],
                createdAt: '2026-08-18T10:00:00Z',
              },
            },
          },
          { status: 201 },
        );
      }),
    );

    renderWithProviders(<TableDetail address={ADDRESS} />);
    await screen.findByText('Primeiras 2 linhas');

    await userEvent.click(screen.getByRole('button', { name: /Gerar dashboard/ }));

    await waitFor(() =>
      expect(navigate).toHaveBeenCalledWith('/dashboards/01J0000000000000000000DSH1/edit'),
    );

    // The studio sends the naming vocabulary in the reader's language — BOTH
    // halves: the widget-title words AND the metric words the titles are
    // composed from ("Soma de total ao longo do tempo", never "Sum of total
    // ao longo do tempo").
    expect(sent.name).toBe('Raio-X: orders');
    expect(sent.labels).toMatchObject({
      kpis: 'Indicadores',
      by: 'por',
      sample: 'Amostra',
      rowCount: 'Registros',
      sum: 'Soma',
      avg: 'Média',
      of: 'de',
    });
  });

  it('creates a model from the table and opens the model builder', async () => {
    previewHandlers();
    let sent: Record<string, unknown> = {};
    server.use(
      http.post(MODELS, async ({ request }) => {
        sent = (await request.json()) as Record<string, unknown>;

        return HttpResponse.json(
          { data: { ulid: '01J000000000000000000MDL1', name: 'orders' } },
          { status: 201 },
        );
      }),
    );

    renderWithProviders(<TableDetail address={ADDRESS} />);
    await screen.findByText('Primeiras 2 linhas');

    await userEvent.click(screen.getByRole('button', { name: /Criar modelo/ }));

    await waitFor(() => expect(navigate).toHaveBeenCalledWith('/models/01J000000000000000000MDL1'));

    // "Criar modelo" needs the metric half of the same vocabulary, or the
    // generated metrics read "Sum of total" in a pt-BR studio.
    expect(sent.labels).toEqual({
      rowCount: 'Registros',
      sum: 'Soma',
      avg: 'Média',
      of: 'de',
    });
  });

  it('surfaces a refusal in the reader language', async () => {
    server.use(
      http.get(PREVIEW, () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation.failed',
              message: 'This table name cannot be queried by the data browser.',
              details: { reason: 'table_not_supported' },
            },
          },
          { status: 422 },
        ),
      ),
      http.get(PROFILE, () => HttpResponse.json({ data: makeProfile(), meta: {} })),
    );

    renderWithProviders(<TableDetail address={ADDRESS} />);

    expect(await screen.findByText('Não foi possível ler esta tabela')).toBeInTheDocument();
    expect(
      screen.getByText(
        'O nome desta tabela não pode ser usado por um modelo (use apenas letras, números e _).',
      ),
    ).toBeInTheDocument();
  });
});

describe('XrayBanner', () => {
  const RUN_BODY = {
    dashboard: '01J0000000000000000000DSH1',
    dataset: '01J000000000000000000MDL1',
    datasetGenerated: true,
    sourceTable: 'orders',
    widgets: ['01J0000000000000000000WID1', '01J0000000000000000000WID2'],
    createdAt: '2026-08-18T10:00:00Z',
  };

  it('renders nothing for a hand-built dashboard', async () => {
    server.use(http.get(RUN, () => HttpResponse.json({ data: null })));

    const { container } = renderWithProviders(
      <XrayBanner dashboardUlid="01J0000000000000000000DSH1" />,
    );

    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });

  it('announces a generated dashboard and discards it in one action', async () => {
    let discarded = false;

    server.use(
      http.get(RUN, () => HttpResponse.json({ data: RUN_BODY })),
      http.delete(RUN, () => {
        discarded = true;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    renderWithProviders(<XrayBanner dashboardUlid="01J0000000000000000000DSH1" />);

    expect(await screen.findByText('Gerado automaticamente — edite à vontade')).toBeInTheDocument();
    expect(screen.getByText('Criado a partir da tabela orders.')).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: /Descartar/ }));

    expect(await screen.findByText('Descartar o que foi gerado?')).toBeInTheDocument();
    expect(
      screen.getByText(
        'Isso move o dashboard e 2 análises para a lixeira, junto com o modelo criado.',
      ),
    ).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Descartar', hidden: false }));

    await waitFor(() => expect(discarded).toBe(true));
    await waitFor(() => expect(navigate).toHaveBeenCalledWith('/browse'));
  });
});
