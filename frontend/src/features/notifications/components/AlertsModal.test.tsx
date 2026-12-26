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
  groupsHandler,
  makeAlert,
  makeChannel,
  renderWithProviders,
} from '../__tests__/test-utils';
import type { AlertPayload } from '../types';
import { AlertsModal } from './AlertsModal';

// The form mounts a ChannelPicker — see the note in SubscriptionsModal.test.
const metricResponse = {
  metrics: ['revenue'],
  status: 'metrics',
  evaluatedAt: '2026-09-09T12:00:00Z',
  generatedAt: '2026-09-09T12:00:00Z',
  materializedAt: null,
  truncated: false,
};
const server = setupTestServer(
  channelsHandler(),
  groupsHandler(),
  http.post('*/api/v1/widgets/:ulid/alerts/preview', () =>
    HttpResponse.json({ data: metricResponse }),
  ),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('AlertsModal', () => {
  it('tests and saves a date column in hours and resets incompatible numeric conditions', async () => {
    let saved: AlertPayload | null = null;
    server.use(
      http.get('*/api/v1/widgets/:ulid/alerts', () =>
        HttpResponse.json({ data: saved ? [makeAlert({ ...saved, lastValue: 30 })] : [] }),
      ),
      http.post('*/api/v1/widgets/:ulid/alerts', async ({ request }) => {
        saved = (await request.json()) as AlertPayload;
        return HttpResponse.json({ data: makeAlert(saved) }, { status: 201 });
      }),
      http.post('*/api/v1/widgets/:ulid/alerts/preview', async ({ request }) => {
        const body = (await request.json()) as Partial<AlertPayload>;
        if (!body.aggregation)
          return HttpResponse.json({ data: { ...metricResponse, dateMetrics: ['updated_at'] } });
        expect(body).toEqual({
          metricPath: 'updated_at',
          aggregation: 'age_hours',
          operator: 'gt',
          threshold: 24,
        });
        return HttpResponse.json({
          data: {
            ...metricResponse,
            dateMetrics: ['updated_at'],
            status: 'ready',
            value: 30,
            conditionMet: true,
            freshness: {
              latestAt: '2026-09-08T06:00:00Z',
              evaluatedAt: metricResponse.evaluatedAt,
              unit: 'hours',
            },
          },
        });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);
    await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));
    await screen.findByRole('option', { name: 'revenue' });
    await user.selectOptions(screen.getByLabelText('Agregação'), 'age_hours');
    expect(screen.getByLabelText('Coluna de data')).toHaveValue('updated_at');
    expect(screen.queryByRole('option', { name: 'revenue' })).not.toBeInTheDocument();
    expect(screen.getByLabelText('Limite de idade (horas)')).toHaveValue(24);
    await user.click(screen.getByRole('button', { name: 'Testar condição' }));
    expect(await screen.findByText('30 h > 24 h')).toBeInTheDocument();
    expect(screen.getByText(/Data mais recente do resultado:/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Mais de 48 horas' }));
    expect(screen.queryByText('30 h > 24 h')).not.toBeInTheDocument();
    await user.type(screen.getByLabelText('Destinatários'), 'ops@example.com{Enter}');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));
    await waitFor(() =>
      expect(saved).toMatchObject({
        metricPath: 'updated_at',
        aggregation: 'age_hours',
        operator: 'gt',
        threshold: 48,
      }),
    );
    expect(await screen.findByText(/Último valor: 30 h/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Editar alerta/ }));
    expect(screen.getByLabelText('Coluna de data')).toHaveValue('updated_at');
    expect(screen.getByLabelText('Limite de idade (horas)')).toHaveValue(48);
    await user.selectOptions(screen.getByLabelText('Agregação'), 'sum');
    expect(screen.getByLabelText('Métrica')).toHaveValue('revenue');
    expect(screen.getByLabelText('Limite')).toHaveValue(null);
  });

  it('keeps missing saved date columns explicit and explains future dates without a fabricated reading', async () => {
    server.use(
      http.get('*/api/v1/widgets/:ulid/alerts', () =>
        HttpResponse.json({
          data: [
            makeAlert({ aggregation: 'age_hours', metricPath: 'removed_date', threshold: 24 }),
          ],
        }),
      ),
      http.post('*/api/v1/widgets/:ulid/alerts/preview', async ({ request }) => {
        const body = (await request.json()) as Partial<AlertPayload>;
        return HttpResponse.json({
          data: {
            ...metricResponse,
            dateMetrics: ['updated_at'],
            ...(body.aggregation ? { status: 'unavailable', reason: 'data_age_future' } : {}),
          },
        });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);
    await user.click(await screen.findByRole('button', { name: /Editar alerta/ }));
    expect(screen.getByLabelText('Coluna de data')).toHaveValue('removed_date');
    await screen.findByRole('option', { name: 'updated_at' });
    await user.selectOptions(screen.getByLabelText('Coluna de data'), 'updated_at');
    await user.click(screen.getByRole('button', { name: 'Testar condição' }));
    expect(await screen.findByText(/A data mais recente está no futuro/)).toBeInTheDocument();
    expect(screen.queryByText(/Data mais recente do resultado:/)).not.toBeInTheDocument();
    const threshold = screen.getByLabelText('Limite de idade (horas)');
    await user.clear(threshold);
    await user.type(threshold, '-1');
    expect(screen.getByRole('button', { name: 'Testar condição' })).toBeDisabled();
  });

  it('lets a legacy alert be reviewed and saved before delivery resumes', async () => {
    let saved = false;
    server.use(
      http.get('*/api/v1/widgets/:ulid/alerts', () =>
        HttpResponse.json({ data: [makeAlert({ needsAccessReview: !saved })] }),
      ),
      http.patch('*/api/v1/widgets/:widget/alerts/:alert', async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        expect(body).not.toHaveProperty('run_as_user_id');
        saved = true;
        return HttpResponse.json({ data: makeAlert({ needsAccessReview: false }) });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);
    expect(await screen.findByText(/Envios aguardando revisão de acesso/)).toBeInTheDocument();
    expect(screen.getByText(/os próximos envios usarão seu acesso atual/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Editar alerta/ }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));
    await waitFor(() => expect(saved).toBe(true));
    await waitFor(() =>
      expect(screen.queryByText(/Envios aguardando revisão de acesso/)).not.toBeInTheDocument(),
    );
  });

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

  it('creates an alert from the saved analysis metrics and invalidates the list', async () => {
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
      <AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} widgetName="Receita" />,
    );

    await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));

    await screen.findByRole('option', { name: 'revenue' });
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
        groups: [],
        schedule: expect.objectContaining({ kind: 'minutes', every: 15 }),
        once: false,
        attachments: [],
        summary: null,
        cooldownMinutes: 30,
        enabled: true,
      }),
    );

    await waitFor(() => expect(listCalls).toBeGreaterThan(1));
  });

  it('falls back to a free-text metric field when no metrics are known', async () => {
    server.use(
      http.post('*/api/v1/widgets/:ulid/alerts/preview', () =>
        HttpResponse.json({ data: { ...metricResponse, metrics: [] } }),
      ),
    );
    server.use(http.get('*/api/v1/widgets/:ulid/alerts', () => HttpResponse.json({ data: [] })));

    const user = userEvent.setup();
    renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);

    await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));

    const metric = screen.getByLabelText('Métrica');
    expect(metric.tagName).toBe('INPUT');
    expect(screen.getByText(/Métricas numéricas da análise salva/)).toBeInTheDocument();
  });

  it('refuses to submit without a metric, a recipient or a numeric threshold', async () => {
    server.use(
      http.post('*/api/v1/widgets/:ulid/alerts/preview', () =>
        HttpResponse.json({ data: { ...metricResponse, metrics: [] } }),
      ),
    );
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
    await screen.findByRole('option', { name: 'revenue' });
    await user.type(screen.getByLabelText('Limite'), '500');
    await user.click(await screen.findByRole('checkbox', { name: /#alertas/ }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    // No mailbox involved at all — the channel is the whole destination.
    await waitFor(() =>
      expect(created).toMatchObject({ recipients: [], channels: [CHANNEL_ULID] }),
    );
  });
});

it('creates a percentage drop with an explicit comparison hint and unambiguous units', async () => {
  let created: AlertPayload | null = null;
  server.use(
    http.get('*/api/v1/widgets/:ulid/alerts', () =>
      HttpResponse.json({ data: created ? [makeAlert({ ...created, lastValue: -25 })] : [] }),
    ),
    http.post('*/api/v1/widgets/:ulid/alerts', async ({ request }) => {
      created = (await request.json()) as AlertPayload;
      return HttpResponse.json({ data: makeAlert(created) }, { status: 201 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);
  await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));
  await user.selectOptions(screen.getByLabelText('Agregação'), 'percent_change');
  expect(screen.getByRole('note')).toHaveTextContent('100 para 75');
  await user.click(screen.getByText('Regras da comparação'));
  expect(screen.getByText(/Base zero/)).toBeVisible();
  expect(screen.getByText(/períodos faltantes/)).toBeVisible();
  await user.click(screen.getByRole('button', { name: 'Queda maior que 10%' }));
  expect(screen.getByLabelText('Condição')).toHaveValue('lt');
  expect(screen.getByLabelText('Limite de variação (%)')).toHaveValue(-10);
  await user.type(screen.getByLabelText('Destinatários'), 'ops@example.com{Enter}');
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  await waitFor(() =>
    expect(created).toMatchObject({
      aggregation: 'percent_change',
      operator: 'lt',
      threshold: -10,
    }),
  );
  expect(await screen.findByText('revenue (Variação percentual) < -10%')).toBeInTheDocument();
  expect(screen.getByText(/Último valor: -25%/)).toBeInTheDocument();
});

it('offers renamed series, tests without recipients and clears the outcome when the condition changes', async () => {
  let tested: unknown;
  server.use(
    http.get('*/api/v1/widgets/:ulid/alerts', () => HttpResponse.json({ data: [] })),
    http.post('*/api/v1/widgets/:ulid/alerts/preview', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      if (body.metricPath) tested = body;
      return HttpResponse.json({
        data: {
          ...metricResponse,
          metrics: ['Receita de vendas'],
          ...(body.metricPath
            ? {
                status: 'ready',
                value: -25,
                conditionMet: true,
                comparison: { from: '2026-07', to: '2026-08', previous: 100, current: 75 },
              }
            : {}),
        },
      });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);
  await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));
  await screen.findByRole('option', { name: 'Receita de vendas' });
  expect(screen.queryByRole('option', { name: 'revenue' })).not.toBeInTheDocument();
  await user.selectOptions(screen.getByLabelText('Agregação'), 'percent_change');
  await user.click(screen.getByRole('button', { name: 'Queda maior que 10%' }));
  await user.click(screen.getByRole('button', { name: 'Testar condição' }));
  expect(await screen.findByText('Condição atingida neste teste')).toBeInTheDocument();
  expect(screen.getByText('-25% < -10%')).toBeInTheDocument();
  expect(screen.getByText('2026-07: 100 → 2026-08: 75')).toBeInTheDocument();
  expect(tested).toEqual({
    metricPath: 'Receita de vendas',
    aggregation: 'percent_change',
    operator: 'lt',
    threshold: -10,
  });
  await user.click(screen.getByRole('button', { name: 'Alta maior que 10%' }));
  expect(screen.queryByText('Condição atingida neste teste')).not.toBeInTheDocument();
  expect(screen.queryByText('-25% < -10%')).not.toBeInTheDocument();
});

it('keeps a saved missing metric until the user explicitly selects its replacement', async () => {
  server.use(
    http.get('*/api/v1/widgets/:ulid/alerts', () =>
      HttpResponse.json({ data: [makeAlert({ metricPath: 'Old revenue' })] }),
    ),
    http.post('*/api/v1/widgets/:ulid/alerts/preview', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      return HttpResponse.json({
        data: {
          ...metricResponse,
          metrics: ['Sales revenue'],
          ...(body.metricPath ? { status: 'unavailable', reason: 'metric_unavailable' } : {}),
        },
      });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);
  await user.click(await screen.findByRole('button', { name: /Editar alerta/ }));
  await screen.findByRole('option', { name: 'Sales revenue' });
  expect(screen.getByLabelText('Métrica')).toHaveValue('Old revenue');
  expect(screen.getByText(/Esta métrica não aparece/)).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Testar condição' }));
  expect(await screen.findByText('Não foi possível avaliar esta condição')).toBeInTheDocument();
  await user.selectOptions(screen.getByLabelText('Métrica'), 'Sales revenue');
  expect(screen.queryByText('Não foi possível avaliar esta condição')).not.toBeInTheDocument();
});

it('discards a late outcome after editing and lets a failed test be retried', async () => {
  let release: (() => void) | undefined;
  let fail = false;
  const delayed = new Promise<void>((resolve) => {
    release = resolve;
  });
  let calls = 0;
  server.use(
    http.get('*/api/v1/widgets/:ulid/alerts', () => HttpResponse.json({ data: [] })),
    http.post('*/api/v1/widgets/:ulid/alerts/preview', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      if (!body.metricPath) return HttpResponse.json({ data: metricResponse });
      calls += 1;
      if (calls === 1) await delayed;
      if (fail)
        return HttpResponse.json(
          { error: { code: 'query.failed', message: 'Failed' } },
          { status: 422 },
        );
      return HttpResponse.json({
        data: {
          ...metricResponse,
          status: 'ready',
          value: 75,
          conditionMet: false,
          truncated: true,
          materializedAt: '2026-09-08T12:00:00Z',
        },
      });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);
  await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));
  await screen.findByRole('option', { name: 'revenue' });
  await user.type(screen.getByLabelText('Limite'), '100');
  await user.click(screen.getByRole('button', { name: 'Testar condição' }));
  await waitFor(() => expect(calls).toBe(1));
  await user.clear(screen.getByLabelText('Limite'));
  await user.type(screen.getByLabelText('Limite'), '200');
  release!();
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Testar condição' })).toBeEnabled(),
  );
  expect(screen.queryByText('Condição não atingida neste teste')).not.toBeInTheDocument();
  fail = true;
  await user.click(screen.getByRole('button', { name: 'Testar condição' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Não foi possível executar');
  fail = false;
  await user.click(screen.getByRole('button', { name: 'Testar condição' }));
  expect(await screen.findByText('Condição não atingida neste teste')).toBeInTheDocument();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(screen.getByText(/atingiu o limite de linhas/)).toBeInTheDocument();
  expect(screen.getByText(/Cópia dos dados atualizada/)).toBeInTheDocument();
});

it('tells when there are results, without choosing a metric', async () => {
  let saved: AlertPayload | null = null;
  server.use(
    http.get('*/api/v1/widgets/:ulid/alerts', () =>
      HttpResponse.json({ data: saved ? [makeAlert(saved)] : [] }),
    ),
    http.post('*/api/v1/widgets/:ulid/alerts', async ({ request }) => {
      saved = (await request.json()) as AlertPayload;
      return HttpResponse.json({ data: makeAlert(saved) }, { status: 201 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);
  await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));
  await user.type(screen.getByLabelText('Destinatários'), 'ops@example.com{Enter}');
  await user.selectOptions(screen.getByLabelText('Agregação'), 'rows');
  expect(screen.queryByLabelText('Métrica')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Salvar' }));

  await waitFor(() =>
    expect(saved).toMatchObject({
      metricPath: 'rows',
      aggregation: 'rows',
      operator: 'gt',
      threshold: 0,
    }),
  );
  expect(await screen.findByText('Quando houver resultado')).toBeInTheDocument();
});

it('tells when a number is below its goal', async () => {
  let saved: AlertPayload | null = null;
  server.use(
    http.get('*/api/v1/widgets/:ulid/alerts', () => HttpResponse.json({ data: [] })),
    http.post('*/api/v1/widgets/:ulid/alerts', async ({ request }) => {
      saved = (await request.json()) as AlertPayload;
      return HttpResponse.json({ data: makeAlert(saved) }, { status: 201 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<AlertsModal open onOpenChange={vi.fn()} widgetUlid={WIDGET_ULID} />);
  await user.click(await screen.findByRole('button', { name: 'Novo alerta' }));
  await user.type(screen.getByLabelText('Destinatários'), 'ops@example.com{Enter}');
  await user.selectOptions(screen.getByLabelText('Agregação'), 'of_goal');
  await screen.findByRole('option', { name: 'revenue' });
  expect(screen.getByLabelText('Limite (% da meta)')).toHaveValue(100);
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  await waitFor(() =>
    expect(saved).toMatchObject({
      metricPath: 'revenue',
      aggregation: 'of_goal',
      operator: 'lt',
      threshold: 100,
    }),
  );
});
