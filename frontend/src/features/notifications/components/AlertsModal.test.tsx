import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import {
  CHANNEL_ULID,
  WIDGET_ULID,
  channelsHandler,
  makeAlert,
  makeChannel,
  renderWithProviders,
} from '../__tests__/test-utils';
import type { AlertPayload } from '../types';
import { AlertsModal } from './AlertsModal';

// The form mounts a ChannelPicker — see the note in SubscriptionsModal.test.
const server = setupTestServer(channelsHandler());

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('AlertsModal', () => {
  it('lists existing alerts with their condition and cooldown', async () => {
    server.use(
      http.get('*/api/v1/widgets/:ulid/alerts', ({ params }) => {
        expect(params.ulid).toBe(WIDGET_ULID);
        return HttpResponse.json({
          data: [makeAlert({ lastValue: 1234.5, lastTriggeredAt: '2026-08-16T09:00:00+00:00' })],
        });
      }),
    );

    renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);

    expect(await screen.findByText('revenue (máximo) > 1000')).toBeInTheDocument();
    expect(screen.getByText(/intervalo 60 min/)).toBeInTheDocument();
    expect(screen.getByText(/Último valor: 1234.5/)).toBeInTheDocument();
  });

  it('creates an alert from the widget columns and invalidates the list', async () => {
    let created: AlertPayload | null = null;
    let listCalls = 0;

    server.use(
      http.get('*/api/v1/widgets/:ulid/alerts', () => {
        listCalls += 1;
        return HttpResponse.json({ data: [] });
      }),
      http.post('*/api/v1/widgets/:ulid/alerts', async ({ request }) => {
        created = (await request.json()) as AlertPayload;
        return HttpResponse.json({ data: makeAlert() }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(
      <AlertsModal
        open
        onOpenChange={vi.fn()}
        widgetUlid={WIDGET_ULID}
        widgetName="Receita"
        columns={['country', 'revenue']}
      />,
    );

    await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));

    // With columns at hand the metric is a picker, not free text.
    await user.selectOptions(screen.getByLabelText('Métrica'), 'revenue');
    await user.selectOptions(screen.getByLabelText('Agregação'), 'sum');
    await user.selectOptions(screen.getByLabelText('Condição'), 'lt');
    await user.type(screen.getByLabelText('Limite'), '500');

    const cooldown = screen.getByLabelText('Intervalo mínimo (minutos)');
    await user.clear(cooldown);
    await user.type(cooldown, '30');

    await user.type(screen.getByLabelText('Destinatários'), 'ops@example.com{Enter}');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() =>
      expect(created).toEqual({
        metricPath: 'revenue',
        operator: 'lt',
        threshold: 500,
        aggregation: 'sum',
        recipients: ['ops@example.com'],
        channels: [],
        cooldownMinutes: 30,
        enabled: true,
      }),
    );

    await waitFor(() => expect(listCalls).toBeGreaterThan(1));
  });

  it('falls back to a free-text metric field when no columns are known', async () => {
    server.use(http.get('*/api/v1/widgets/:ulid/alerts', () => HttpResponse.json({ data: [] })));

    const user = userEvent.setup();
    renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);

    await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));

    const metric = screen.getByLabelText('Métrica');
    expect(metric.tagName).toBe('INPUT');
    expect(screen.getByText(/Coluna do resultado, série do gráfico ou rótulo de KPI/)).toBeInTheDocument();
  });

  it('refuses to submit without a metric, a recipient or a numeric threshold', async () => {
    const posts: unknown[] = [];
    server.use(
      http.get('*/api/v1/widgets/:ulid/alerts', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/widgets/:ulid/alerts', async ({ request }) => {
        posts.push(await request.json());
        return HttpResponse.json({ data: makeAlert() }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);

    await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));

    // no metric, no recipients, no threshold
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    // metric only — still short of a recipient
    await user.type(screen.getByLabelText('Métrica'), 'revenue');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    // metric + recipient, threshold still blank
    await user.type(screen.getByLabelText('Destinatários'), 'ops@example.com{Enter}');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(posts).toHaveLength(0));
  });

  it('toggles an alert without rewriting its condition', async () => {
    let patched: { enabled?: boolean } | null = null;
    server.use(
      http.get('*/api/v1/widgets/:ulid/alerts', () => HttpResponse.json({ data: [makeAlert()] })),
      http.patch('*/api/v1/widgets/:ulid/alerts/:alert', async ({ request }) => {
        patched = (await request.json()) as { enabled?: boolean };
        return HttpResponse.json({ data: makeAlert({ enabled: false }) });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);

    await user.click(await screen.findByRole('switch', { name: /Ativar alerta/ }));

    await waitFor(() => expect(patched).toEqual({ enabled: false }));
  });

  it('fires into a channel with no email recipient at all', async () => {
    let created: AlertPayload | null = null;

    server.use(
      channelsHandler([makeChannel({ name: '#alertas' })]),
      http.get('*/api/v1/widgets/:ulid/alerts', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/widgets/:ulid/alerts', async ({ request }) => {
        created = (await request.json()) as AlertPayload;
        return HttpResponse.json({ data: makeAlert() }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);

    await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));
    await user.type(screen.getByLabelText('Métrica'), 'revenue');
    await user.type(screen.getByLabelText('Limite'), '500');
    await user.click(await screen.findByRole('checkbox', { name: /#alertas/ }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    // No mailbox involved at all — the channel is the whole destination.
    await waitFor(() =>
      expect(created).toMatchObject({ recipients: [], channels: [CHANNEL_ULID] }),
    );
  });
});
