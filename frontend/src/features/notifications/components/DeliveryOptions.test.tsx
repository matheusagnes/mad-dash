import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import {
  DASH_ULID,
  WIDGET_ULID,
  channelsHandler,
  dashboardHandler,
  groupsHandler,
  makeAlert,
  renderWithProviders,
} from '../__tests__/test-utils';
import type { AlertPayload, Said } from '../types';
import { AlertsModal } from './AlertsModal';
import { SubscriptionsModal } from './SubscriptionsModal';

const sales = { ulid: '01jd0000000000000000grup01', name: 'Vendas', people: 3 };
const said: Said = {
  text: 'Hoje: R$ 35 <img src=x onerror=alert(1)>',
  missing: ['Lucro'],
  tokens: [
    { name: 'dashboard', text: 'Comercial' },
    { name: 'Receita', text: 'R$ 35' },
  ],
};
const metrics = {
  metrics: ['revenue'],
  status: 'metrics',
  evaluatedAt: '2026-08-16T10:00:00+00:00',
  generatedAt: null,
  materializedAt: null,
  truncated: false,
};

const server = setupTestServer(channelsHandler(), groupsHandler([sales]), dashboardHandler());

describe('delivery options', () => {
  beforeAll(async () => {
    await i18n.changeLanguage('pt-BR');
  });

  it('saves when an alert is looked at, its groups, files, summary and that it tells once', async () => {
    let created: AlertPayload | undefined;
    let asked: unknown;
    server.use(
      http.get('*/api/v1/widgets/:ulid/alerts', () =>
        HttpResponse.json({
          data: [
            makeAlert({
              once: true,
              groups: [sales.ulid],
              attachments: ['csv'],
              schedule: {
                kind: 'weekly',
                hour: 9,
                weekday: 1,
                monthday: null,
                timezone: 'UTC',
              },
            }),
          ],
        }),
      ),
      http.post('*/api/v1/widgets/:ulid/alerts/preview', async ({ request }) => {
        const body = (await request.json()) as { summary?: string };
        if (body.summary === undefined) return HttpResponse.json({ data: metrics });
        asked = body;
        return HttpResponse.json({
          data: { ...metrics, status: 'ready', value: 35, summary: said },
        });
      }),
      http.post('*/api/v1/widgets/:ulid/alerts', async ({ request }) => {
        created = (await request.json()) as AlertPayload;
        return HttpResponse.json({ data: makeAlert() }, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);

    expect(
      await screen.findByText(/1 grupo · CSV · Toda segunda-feira às 09:00 · avisa uma vez/),
    ).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Novo alerta' }));
    await screen.findByRole('option', { name: 'revenue' });

    const preview = screen.getByRole('button', { name: 'Ver como fica' });
    expect(preview).toBeDisabled();
    await user.type(screen.getByLabelText('Limite'), '30');
    await user.selectOptions(screen.getByLabelText('Frequência'), 'cron');
    await user.type(screen.getByLabelText('Expressão cron'), '0 9 * * 1-5');
    await user.click(await screen.findByRole('checkbox', { name: /Vendas/ }));
    await user.click(screen.getByRole('checkbox', { name: /^CSV/ }));
    expect(screen.queryByRole('checkbox', { name: /^PDF/ })).not.toBeInTheDocument();
    await user.click(screen.getByRole('checkbox', { name: /Avisar uma vez só/ }));

    const summary = screen.getByLabelText<HTMLTextAreaElement>('Texto do resumo');
    await user.type(summary, 'Hoje: ');
    await user.click(preview);
    expect(await screen.findByText(said.text)).toBeInTheDocument();
    expect(document.querySelector('img')).toBeNull();
    expect(screen.getByText(/Lucro/)).toBeInTheDocument();
    expect(asked).toMatchObject({ metricPath: 'revenue', threshold: 30, summary: 'Hoje: ' });
    await user.selectOptions(screen.getByLabelText('Inserir um número'), 'Receita');
    expect(summary).toHaveValue('Hoje: {{Receita}}');
    // What it said was of another text.
    expect(screen.queryByText(said.text)).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Salvar' }));
    await waitFor(() =>
      expect(created).toMatchObject({
        recipients: [],
        groups: [sales.ulid],
        schedule: { kind: 'cron', cron: '0 9 * * 1-5' },
        attachments: ['csv'],
        once: true,
        summary: 'Hoje: {{Receita}}',
      }),
    );
  });

  it('previews the summary of a report with its filters, and says when it cannot', async () => {
    server.use(
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/dashboards/:ulid/subscriptions/summary', () =>
        HttpResponse.json(
          { error: { code: 'server.error', message: 'SELECT failed' } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );
    await user.click(await screen.findByRole('button', { name: 'Nova assinatura' }));
    await user.click(screen.getByRole('button', { name: 'Ver como fica' }));
    expect(await screen.findByRole('alert')).not.toHaveTextContent('SELECT');

    server.use(
      http.post('*/api/v1/dashboards/:ulid/subscriptions/summary', () =>
        HttpResponse.json({ data: { ...said, text: '', missing: [] } }),
      ),
    );
    await user.click(screen.getByRole('button', { name: 'Ver como fica' }));
    const numbers = await screen.findByLabelText('Inserir um número');
    expect(within(numbers).getByRole('option', { name: 'Receita: R$ 35' })).toBeInTheDocument();
  });

  it('does not ask for groups where there is none', async () => {
    server.use(
      groupsHandler([]),
      http.get('*/api/v1/dashboards/:ulid/subscriptions', () => HttpResponse.json({ data: [] })),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <SubscriptionsModal open onOpenChange={vi.fn()} dashboardUlid={DASH_ULID} />,
    );
    await user.click(await screen.findByRole('button', { name: 'Nova assinatura' }));
    await waitFor(() => expect(screen.queryByText('Grupos')).not.toBeInTheDocument());
  });
});
